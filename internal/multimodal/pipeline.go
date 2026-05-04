package multimodal

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// PipelineNodeType classifies pipeline node behavior.
type PipelineNodeType string

const (
	NodeTypeStep        PipelineNodeType = "step"
	NodeTypeConditional PipelineNodeType = "conditional"
	NodeTypeParallel    PipelineNodeType = "parallel"
)

// PipelineNode represents a single node in a pipeline graph.
type PipelineNode struct {
	ID          string           `json:"id"`
	Type        PipelineNodeType `json:"type"`
	InputTypes  []MediaType      `json:"input_types,omitempty"`
	OutputTypes []MediaType      `json:"output_types,omitempty"`
	Config      *MultimodalConfig `json:"config,omitempty"`

	// For conditional nodes
	Condition *ConditionalBranch `json:"condition,omitempty"`

	// For parallel nodes
	Parallel *ParallelFan `json:"parallel,omitempty"`
}

// ConditionalBranch routes execution based on modality detection.
type ConditionalBranch struct {
	Branches map[Modality]string `json:"branches"` // modality -> node ID
	Default  string              `json:"default"`
}

// ParallelFan fans out to multiple handlers and merges results.
type ParallelFan struct {
	NodeIDs  []string       `json:"node_ids"`
	Merge    MergeStrategy  `json:"merge"`
}

// MergeStrategy defines how parallel results are combined.
type MergeStrategy string

const (
	MergeAll       MergeStrategy = "all"
	MergeFirst     MergeStrategy = "first"
	MergeCheapest  MergeStrategy = "cheapest"
)

// PipelineStepResult holds the result of a single pipeline node execution.
type PipelineStepResult struct {
	NodeID   string              `json:"node_id"`
	Output   *MultimodalResponse `json:"output,omitempty"`
	Duration time.Duration       `json:"duration"`
	Error    string              `json:"error,omitempty"`
}

// PipelineResult holds the complete output and audit trail of a pipeline execution.
type PipelineResult struct {
	Steps     []PipelineStepResult `json:"steps"`
	Final     *MultimodalResponse  `json:"final,omitempty"`
	TotalCost float64              `json:"total_cost"`
	Duration  time.Duration        `json:"total_duration"`
}

// Pipeline is a declarative multi-step multimodal pipeline.
type Pipeline struct {
	mu     sync.RWMutex
	nodes  map[string]*PipelineNode
	order  []string // execution order for simple linear pipelines
	logger *slog.Logger
}

// NewPipeline creates an empty pipeline.
func NewPipeline(logger *slog.Logger) *Pipeline {
	return &Pipeline{
		nodes:  make(map[string]*PipelineNode),
		logger: logger,
	}
}

// AddNode adds a node to the pipeline.
func (p *Pipeline) AddNode(node *PipelineNode) error {
	if node.ID == "" {
		return fmt.Errorf("pipeline: node ID is required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.nodes[node.ID]; exists {
		return fmt.Errorf("pipeline: duplicate node ID %q", node.ID)
	}
	p.nodes[node.ID] = node
	p.order = append(p.order, node.ID)
	return nil
}

// GetNode returns a node by ID.
func (p *Pipeline) GetNode(id string) (*PipelineNode, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	n, ok := p.nodes[id]
	return n, ok
}

// Nodes returns node IDs in execution order.
func (p *Pipeline) Nodes() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]string, len(p.order))
	copy(out, p.order)
	return out
}

// Validate checks type compatibility between connected pipeline nodes.
func (p *Pipeline) Validate() error {
	p.mu.RLock()
	defer p.mu.RUnlock()

	if len(p.order) == 0 {
		return fmt.Errorf("pipeline: no nodes defined")
	}

	for i := 1; i < len(p.order); i++ {
		prev := p.nodes[p.order[i-1]]
		curr := p.nodes[p.order[i]]

		if len(prev.OutputTypes) == 0 || len(curr.InputTypes) == 0 {
			continue // no type constraints; skip
		}

		if !typesOverlap(prev.OutputTypes, curr.InputTypes) {
			return fmt.Errorf("pipeline: type mismatch between %q (outputs %v) and %q (inputs %v)",
				prev.ID, prev.OutputTypes, curr.ID, curr.InputTypes)
		}
	}
	return nil
}

func typesOverlap(a, b []MediaType) bool {
	set := make(map[MediaType]bool, len(a))
	for _, t := range a {
		set[t] = true
	}
	for _, t := range b {
		if set[t] {
			return true
		}
	}
	return false
}

// PipelineBuilder provides a fluent API for constructing pipelines.
type PipelineBuilder struct {
	pipeline *Pipeline
	err      error
}

// NewPipelineBuilder creates a new builder.
func NewPipelineBuilder(logger *slog.Logger) *PipelineBuilder {
	return &PipelineBuilder{
		pipeline: NewPipeline(logger),
	}
}

// Step adds a processing step node.
func (b *PipelineBuilder) Step(id string, config *MultimodalConfig, inputTypes, outputTypes []MediaType) *PipelineBuilder {
	if b.err != nil {
		return b
	}
	b.err = b.pipeline.AddNode(&PipelineNode{
		ID:          id,
		Type:        NodeTypeStep,
		Config:      config,
		InputTypes:  inputTypes,
		OutputTypes: outputTypes,
	})
	return b
}

// Conditional adds a conditional branch node.
func (b *PipelineBuilder) Conditional(id string, branches map[Modality]string, defaultNode string) *PipelineBuilder {
	if b.err != nil {
		return b
	}
	b.err = b.pipeline.AddNode(&PipelineNode{
		ID:   id,
		Type: NodeTypeConditional,
		Condition: &ConditionalBranch{
			Branches: branches,
			Default:  defaultNode,
		},
	})
	return b
}

// Parallel adds a fan-out node that runs multiple steps concurrently.
func (b *PipelineBuilder) Parallel(id string, nodeIDs []string, merge MergeStrategy) *PipelineBuilder {
	if b.err != nil {
		return b
	}
	b.err = b.pipeline.AddNode(&PipelineNode{
		ID:   id,
		Type: NodeTypeParallel,
		Parallel: &ParallelFan{
			NodeIDs: nodeIDs,
			Merge:   merge,
		},
	})
	return b
}

// Build validates and returns the constructed pipeline.
func (b *PipelineBuilder) Build() (*Pipeline, error) {
	if b.err != nil {
		return nil, fmt.Errorf("pipeline build: %w", b.err)
	}
	if err := b.pipeline.Validate(); err != nil {
		return nil, err
	}
	return b.pipeline, nil
}

// PipelineExecutor runs a pipeline using a multimodal Handler.
type PipelineExecutor struct {
	handler   *Handler
	validator *MediaValidator
	logger    *slog.Logger
}

// NewPipelineExecutor creates an executor backed by the given handler.
func NewPipelineExecutor(handler *Handler, logger *slog.Logger) *PipelineExecutor {
	return &PipelineExecutor{
		handler:   handler,
		validator: NewMediaValidator(logger),
		logger:    logger,
	}
}

// Execute runs the pipeline with the given initial input.
func (e *PipelineExecutor) Execute(ctx context.Context, p *Pipeline, input *MultimodalRequest) (*PipelineResult, error) {
	if err := e.validateInput(input); err != nil {
		return nil, fmt.Errorf("pipeline execute: input validation: %w", err)
	}

	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("pipeline execute: %w", err)
	}

	start := time.Now()
	result := &PipelineResult{}
	var lastOutput *MultimodalResponse

	nodeIDs := p.Nodes()
	for _, nodeID := range nodeIDs {
		node, _ := p.GetNode(nodeID)
		stepStart := time.Now()

		switch node.Type {
		case NodeTypeStep:
			out, err := e.executeStep(ctx, node, input, lastOutput)
			stepResult := PipelineStepResult{
				NodeID:   nodeID,
				Duration: time.Since(stepStart),
			}
			if err != nil {
				stepResult.Error = err.Error()
				result.Steps = append(result.Steps, stepResult)
				return result, fmt.Errorf("pipeline step %q: %w", nodeID, err)
			}
			stepResult.Output = out
			result.Steps = append(result.Steps, stepResult)
			result.TotalCost += out.CostUSD
			lastOutput = out

		case NodeTypeConditional:
			targetID, err := e.resolveConditional(node, input, lastOutput)
			if err != nil {
				return result, fmt.Errorf("pipeline conditional %q: %w", nodeID, err)
			}
			targetNode, ok := p.GetNode(targetID)
			if !ok {
				return result, fmt.Errorf("pipeline conditional %q: branch target %q not found", nodeID, targetID)
			}
			out, err := e.executeStep(ctx, targetNode, input, lastOutput)
			stepResult := PipelineStepResult{
				NodeID:   targetID,
				Duration: time.Since(stepStart),
			}
			if err != nil {
				stepResult.Error = err.Error()
				result.Steps = append(result.Steps, stepResult)
				return result, fmt.Errorf("pipeline conditional branch %q: %w", targetID, err)
			}
			stepResult.Output = out
			result.Steps = append(result.Steps, stepResult)
			result.TotalCost += out.CostUSD
			lastOutput = out

		case NodeTypeParallel:
			out, stepResults, err := e.executeParallel(ctx, p, node, input, lastOutput)
			result.Steps = append(result.Steps, stepResults...)
			if err != nil {
				return result, fmt.Errorf("pipeline parallel %q: %w", nodeID, err)
			}
			for _, sr := range stepResults {
				if sr.Output != nil {
					result.TotalCost += sr.Output.CostUSD
				}
			}
			lastOutput = out
		}
	}

	result.Final = lastOutput
	result.Duration = time.Since(start)
	return result, nil
}

func (e *PipelineExecutor) executeStep(ctx context.Context, node *PipelineNode, initial *MultimodalRequest, prev *MultimodalResponse) (*MultimodalResponse, error) {
	if node.Config == nil {
		return nil, fmt.Errorf("node %q has no config", node.ID)
	}

	req := initial
	if prev != nil {
		req = responseToRequest(prev)
	}

	inputBytes, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshaling input: %w", err)
	}

	e.logger.Info("executing pipeline step",
		slog.String("node", node.ID),
		slog.String("modality", string(node.Config.Modality)))

	return e.handler.Process(ctx, node.Config, inputBytes)
}

func (e *PipelineExecutor) resolveConditional(node *PipelineNode, initial *MultimodalRequest, prev *MultimodalResponse) (string, error) {
	if node.Condition == nil {
		return "", fmt.Errorf("conditional node has no branch config")
	}

	req := initial
	if prev != nil {
		req = responseToRequest(prev)
	}

	data, _ := json.Marshal(req)
	modality := DetectModality(data)

	if target, ok := node.Condition.Branches[modality]; ok {
		return target, nil
	}
	if node.Condition.Default != "" {
		return node.Condition.Default, nil
	}
	return "", fmt.Errorf("no branch for modality %s and no default", modality)
}

func (e *PipelineExecutor) executeParallel(ctx context.Context, p *Pipeline, node *PipelineNode, initial *MultimodalRequest, prev *MultimodalResponse) (*MultimodalResponse, []PipelineStepResult, error) {
	if node.Parallel == nil || len(node.Parallel.NodeIDs) == 0 {
		return nil, nil, fmt.Errorf("parallel node has no targets")
	}

	type result struct {
		idx    int
		step   PipelineStepResult
		output *MultimodalResponse
		err    error
	}

	fanIDs := node.Parallel.NodeIDs
	results := make(chan result, len(fanIDs))

	var wg sync.WaitGroup
	for i, id := range fanIDs {
		targetNode, ok := p.GetNode(id)
		if !ok {
			return nil, nil, fmt.Errorf("parallel target %q not found", id)
		}
		wg.Add(1)
		go func(idx int, n *PipelineNode) {
			defer wg.Done()
			start := time.Now()
			out, err := e.executeStep(ctx, n, initial, prev)
			r := result{
				idx: idx,
				step: PipelineStepResult{
					NodeID:   n.ID,
					Duration: time.Since(start),
				},
			}
			if err != nil {
				r.step.Error = err.Error()
				r.err = err
			} else {
				r.step.Output = out
				r.output = out
			}
			results <- r
		}(i, targetNode)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	var allResults []result
	for r := range results {
		allResults = append(allResults, r)
	}

	stepResults := make([]PipelineStepResult, len(allResults))
	for _, r := range allResults {
		stepResults[r.idx] = r.step
	}

	merge := node.Parallel.Merge
	if merge == "" {
		merge = MergeAll
	}

	switch merge {
	case MergeFirst:
		for _, r := range allResults {
			if r.err == nil && r.output != nil {
				return r.output, stepResults, nil
			}
		}
		return nil, stepResults, fmt.Errorf("all parallel branches failed")

	case MergeCheapest:
		var best *MultimodalResponse
		bestCost := float64(-1)
		for _, r := range allResults {
			if r.err == nil && r.output != nil {
				if bestCost < 0 || r.output.CostUSD < bestCost {
					best = r.output
					bestCost = r.output.CostUSD
				}
			}
		}
		if best == nil {
			return nil, stepResults, fmt.Errorf("all parallel branches failed")
		}
		return best, stepResults, nil

	default: // MergeAll
		var combined MultimodalResponse
		for _, r := range allResults {
			if r.err == nil && r.output != nil {
				if combined.Text != "" && r.output.Text != "" {
					combined.Text += "\n"
				}
				combined.Text += r.output.Text
				if r.output.Image != nil {
					combined.Image = r.output.Image
				}
				if r.output.Audio != nil {
					combined.Audio = r.output.Audio
				}
				combined.CostUSD += r.output.CostUSD
				combined.Latency += r.output.Latency
				combined.Model = r.output.Model
				combined.Provider = r.output.Provider
			}
		}
		return &combined, stepResults, nil
	}
}

// validateInput checks all media inputs in the request against the validator.
func (e *PipelineExecutor) validateInput(req *MultimodalRequest) error {
	if req == nil {
		return nil
	}
	for i, img := range req.Images {
		if img.MimeType == "" {
			continue
		}
		obj := &MediaObject{
			Type:     DetectMediaType(img.MimeType),
			MimeType: img.MimeType,
			URL:      img.URL,
		}
		if err := e.validator.Validate(obj); err != nil {
			return fmt.Errorf("image[%d]: %w", i, err)
		}
	}
	if req.Audio != nil && req.Audio.MimeType != "" {
		obj := &MediaObject{
			Type:     DetectMediaType(req.Audio.MimeType),
			MimeType: req.Audio.MimeType,
			URL:      req.Audio.URL,
		}
		if err := e.validator.Validate(obj); err != nil {
			return fmt.Errorf("audio: %w", err)
		}
	}
	if req.Video != nil && req.Video.MimeType != "" {
		obj := &MediaObject{
			Type:     DetectMediaType(req.Video.MimeType),
			MimeType: req.Video.MimeType,
			URL:      req.Video.URL,
		}
		if err := e.validator.Validate(obj); err != nil {
			return fmt.Errorf("video: %w", err)
		}
	}
	return nil
}

// responseToRequest converts a response into a request for pipeline chaining.
func responseToRequest(resp *MultimodalResponse) *MultimodalRequest {
	req := &MultimodalRequest{Text: resp.Text}
	if resp.Image != nil {
		req.Images = []MediaInput{{
			URL:      resp.Image.URL,
			Base64:   resp.Image.Base64,
			MimeType: resp.Image.MimeType,
		}}
	}
	if resp.Audio != nil {
		req.Audio = &MediaInput{
			Base64:   resp.Audio.Base64,
			MimeType: resp.Audio.MimeType,
		}
	}
	return req
}
