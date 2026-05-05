package multimodal

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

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
