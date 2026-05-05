package multimodal

import (
	"fmt"
	"log/slog"
)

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
