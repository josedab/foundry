package multimodal

import (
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
