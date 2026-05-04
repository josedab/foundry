package multimodal

import (
	"context"
	"io"
	"log/slog"
	"testing"
)

func pipelineLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// --- Pipeline Tests ---

func TestPipeline_AddNode(t *testing.T) {
	p := NewPipeline(pipelineLogger())
	err := p.AddNode(&PipelineNode{ID: "step1", Type: NodeTypeStep})
	if err != nil {
		t.Fatal(err)
	}
	nodes := p.Nodes()
	if len(nodes) != 1 || nodes[0] != "step1" {
		t.Errorf("expected [step1], got %v", nodes)
	}
}

func TestPipeline_AddNode_EmptyID(t *testing.T) {
	p := NewPipeline(pipelineLogger())
	err := p.AddNode(&PipelineNode{Type: NodeTypeStep})
	if err == nil {
		t.Error("expected error for empty ID")
	}
}

func TestPipeline_AddNode_DuplicateID(t *testing.T) {
	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{ID: "step1", Type: NodeTypeStep})
	err := p.AddNode(&PipelineNode{ID: "step1", Type: NodeTypeStep})
	if err == nil {
		t.Error("expected error for duplicate ID")
	}
}

func TestPipeline_GetNode(t *testing.T) {
	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{ID: "s1", Type: NodeTypeStep})
	node, ok := p.GetNode("s1")
	if !ok || node.ID != "s1" {
		t.Error("expected to find node s1")
	}
	_, ok = p.GetNode("missing")
	if ok {
		t.Error("expected missing node")
	}
}

func TestPipeline_Validate_Empty(t *testing.T) {
	p := NewPipeline(pipelineLogger())
	if err := p.Validate(); err == nil {
		t.Error("expected error for empty pipeline")
	}
}

func TestPipeline_Validate_Compatible(t *testing.T) {
	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:          "vision",
		Type:        NodeTypeStep,
		OutputTypes: []MediaType{MediaTypeImage},
	})
	_ = p.AddNode(&PipelineNode{
		ID:         "analyze",
		Type:       NodeTypeStep,
		InputTypes: []MediaType{MediaTypeImage},
	})
	if err := p.Validate(); err != nil {
		t.Errorf("expected valid pipeline, got: %v", err)
	}
}

func TestPipeline_Validate_Incompatible(t *testing.T) {
	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:          "audio",
		Type:        NodeTypeStep,
		OutputTypes: []MediaType{MediaTypeAudio},
	})
	_ = p.AddNode(&PipelineNode{
		ID:         "vision",
		Type:       NodeTypeStep,
		InputTypes: []MediaType{MediaTypeImage},
	})
	if err := p.Validate(); err == nil {
		t.Error("expected type mismatch error")
	}
}

func TestPipeline_Validate_NoConstraints(t *testing.T) {
	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{ID: "s1", Type: NodeTypeStep})
	_ = p.AddNode(&PipelineNode{ID: "s2", Type: NodeTypeStep})
	if err := p.Validate(); err != nil {
		t.Errorf("expected valid with no type constraints, got: %v", err)
	}
}

// --- PipelineBuilder Tests ---

func TestPipelineBuilder_Step(t *testing.T) {
	p, err := NewPipelineBuilder(pipelineLogger()).
		Step("transcribe", &MultimodalConfig{Modality: ModalityAudio, Model: "whisper-1"}, nil, []MediaType{MediaTypeDocument}).
		Step("generate", &MultimodalConfig{Modality: ModalityImage, Model: "dall-e-3"}, []MediaType{MediaTypeDocument}, []MediaType{MediaTypeImage}).
		Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Nodes()) != 2 {
		t.Errorf("expected 2 nodes, got %d", len(p.Nodes()))
	}
}

func TestPipelineBuilder_DuplicateID(t *testing.T) {
	_, err := NewPipelineBuilder(pipelineLogger()).
		Step("s1", &MultimodalConfig{Modality: ModalityText, Model: "m"}, nil, nil).
		Step("s1", &MultimodalConfig{Modality: ModalityText, Model: "m"}, nil, nil).
		Build()
	if err == nil {
		t.Error("expected error for duplicate step ID")
	}
}

func TestPipelineBuilder_TypeMismatch(t *testing.T) {
	_, err := NewPipelineBuilder(pipelineLogger()).
		Step("audio", &MultimodalConfig{Modality: ModalityAudio, Model: "whisper-1"}, nil, []MediaType{MediaTypeAudio}).
		Step("vision", &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4o"}, []MediaType{MediaTypeImage}, nil).
		Build()
	if err == nil {
		t.Error("expected type mismatch error")
	}
}

func TestPipelineBuilder_Conditional(t *testing.T) {
	_, err := NewPipelineBuilder(pipelineLogger()).
		Step("input", &MultimodalConfig{Modality: ModalityText, Model: "gpt-4o"}, nil, nil).
		Conditional("route", map[Modality]string{
			ModalityVision: "vision-step",
			ModalityAudio:  "audio-step",
		}, "input").
		Build()
	if err != nil {
		t.Fatal(err)
	}
}

func TestPipelineBuilder_Parallel(t *testing.T) {
	_, err := NewPipelineBuilder(pipelineLogger()).
		Step("input", &MultimodalConfig{Modality: ModalityText, Model: "gpt-4o"}, nil, nil).
		Parallel("fan", []string{"a", "b"}, MergeAll).
		Build()
	if err != nil {
		t.Fatal(err)
	}
}

// --- PipelineExecutor Tests ---

func TestPipelineExecutor_Execute_SingleStep(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p, err := NewPipelineBuilder(pipelineLogger()).
		Step("vision", &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4o"}, nil, nil).
		Build()
	if err != nil {
		t.Fatal(err)
	}

	input := &MultimodalRequest{
		Text:   "describe this image",
		Images: []MediaInput{{URL: "https://example.com/cat.jpg"}},
	}

	result, err := executor.Execute(context.Background(), p, input)
	if err != nil {
		t.Fatal(err)
	}
	if result.Final == nil {
		t.Fatal("expected final output")
	}
	if result.Final.Provider != "openai" {
		t.Errorf("expected openai, got %s", result.Final.Provider)
	}
	if len(result.Steps) != 1 {
		t.Errorf("expected 1 step, got %d", len(result.Steps))
	}
	if result.TotalCost <= 0 {
		t.Error("expected non-zero cost")
	}
	if result.Duration <= 0 {
		t.Error("expected non-zero duration")
	}
}

func TestPipelineExecutor_Execute_MultiStep(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p, err := NewPipelineBuilder(pipelineLogger()).
		Step("transcribe", &MultimodalConfig{Modality: ModalityAudio, Model: "whisper-1"}, nil, nil).
		Step("generate", &MultimodalConfig{Modality: ModalityImage, Model: "dall-e-3"}, nil, nil).
		Build()
	if err != nil {
		t.Fatal(err)
	}

	input := &MultimodalRequest{
		Audio: &MediaInput{Base64: "audio-data", MimeType: "audio/mp3"},
	}

	result, err := executor.Execute(context.Background(), p, input)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Steps) != 2 {
		t.Errorf("expected 2 steps, got %d", len(result.Steps))
	}
	if result.Final == nil {
		t.Fatal("expected final output")
	}
	if result.Final.Image == nil {
		t.Error("expected image in final output")
	}
}

func TestPipelineExecutor_Execute_StepNoConfig(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{ID: "bad", Type: NodeTypeStep})

	_, err := executor.Execute(context.Background(), p, &MultimodalRequest{Text: "hi"})
	if err == nil {
		t.Error("expected error for step with no config")
	}
}

func TestPipelineExecutor_Execute_Conditional(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:   "route",
		Type: NodeTypeConditional,
		Condition: &ConditionalBranch{
			Branches: map[Modality]string{
				ModalityVision: "vision-step",
			},
			Default: "text-step",
		},
	})
	_ = p.AddNode(&PipelineNode{
		ID:     "vision-step",
		Type:   NodeTypeStep,
		Config: &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4o"},
	})
	_ = p.AddNode(&PipelineNode{
		ID:     "text-step",
		Type:   NodeTypeStep,
		Config: &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4o"},
	})

	// Input with images → should route to vision-step
	input := &MultimodalRequest{
		Images: []MediaInput{{URL: "https://example.com/img.jpg"}},
	}
	result, err := executor.Execute(context.Background(), p, input)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Steps) == 0 {
		t.Fatal("expected at least one step result")
	}
	if result.Steps[0].NodeID != "vision-step" {
		t.Errorf("expected vision-step, got %s", result.Steps[0].NodeID)
	}
}

func TestPipelineExecutor_Execute_Conditional_Default(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:   "route",
		Type: NodeTypeConditional,
		Condition: &ConditionalBranch{
			Branches: map[Modality]string{
				ModalityVision: "vision-step",
			},
			Default: "default-step",
		},
	})
	_ = p.AddNode(&PipelineNode{
		ID:     "vision-step",
		Type:   NodeTypeStep,
		Config: &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4o"},
	})
	_ = p.AddNode(&PipelineNode{
		ID:     "default-step",
		Type:   NodeTypeStep,
		Config: &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4o"},
	})

	// Text input → should route to default
	result, err := executor.Execute(context.Background(), p, &MultimodalRequest{Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Steps[0].NodeID != "default-step" {
		t.Errorf("expected default-step, got %s", result.Steps[0].NodeID)
	}
}

func TestPipelineExecutor_Execute_Conditional_NoBranch(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:   "route",
		Type: NodeTypeConditional,
		Condition: &ConditionalBranch{
			Branches: map[Modality]string{
				ModalityVision: "vision-step",
			},
		},
	})

	_, err := executor.Execute(context.Background(), p, &MultimodalRequest{Text: "hello"})
	if err == nil {
		t.Error("expected error when no branch matches and no default")
	}
}

func TestPipelineExecutor_Execute_Conditional_MissingTarget(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:   "route",
		Type: NodeTypeConditional,
		Condition: &ConditionalBranch{
			Branches: map[Modality]string{
				ModalityText: "nonexistent",
			},
		},
	})

	_, err := executor.Execute(context.Background(), p, &MultimodalRequest{Text: "hi"})
	if err == nil {
		t.Error("expected error for missing branch target")
	}
}

func TestPipelineExecutor_Execute_Parallel_MergeAll(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:     "v1",
		Type:   NodeTypeStep,
		Config: &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4o"},
	})
	_ = p.AddNode(&PipelineNode{
		ID:     "v2",
		Type:   NodeTypeStep,
		Config: &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4-turbo"},
	})
	_ = p.AddNode(&PipelineNode{
		ID:   "fan",
		Type: NodeTypeParallel,
		Parallel: &ParallelFan{
			NodeIDs: []string{"v1", "v2"},
			Merge:   MergeAll,
		},
	})

	input := &MultimodalRequest{
		Text:   "describe",
		Images: []MediaInput{{URL: "https://example.com/img.jpg"}},
	}
	result, err := executor.Execute(context.Background(), p, input)
	if err != nil {
		t.Fatal(err)
	}
	if result.Final == nil {
		t.Fatal("expected final output")
	}
	if result.TotalCost <= 0 {
		t.Error("expected non-zero total cost")
	}
}

func TestPipelineExecutor_Execute_Parallel_MergeFirst(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:     "v1",
		Type:   NodeTypeStep,
		Config: &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4o"},
	})
	_ = p.AddNode(&PipelineNode{
		ID:     "v2",
		Type:   NodeTypeStep,
		Config: &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4-turbo"},
	})
	_ = p.AddNode(&PipelineNode{
		ID:   "fan",
		Type: NodeTypeParallel,
		Parallel: &ParallelFan{
			NodeIDs: []string{"v1", "v2"},
			Merge:   MergeFirst,
		},
	})

	input := &MultimodalRequest{
		Text:   "describe",
		Images: []MediaInput{{URL: "https://example.com/img.jpg"}},
	}
	result, err := executor.Execute(context.Background(), p, input)
	if err != nil {
		t.Fatal(err)
	}
	if result.Final == nil {
		t.Fatal("expected final output")
	}
}

func TestPipelineExecutor_Execute_Parallel_MergeCheapest(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:     "v1",
		Type:   NodeTypeStep,
		Config: &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4o"},
	})
	_ = p.AddNode(&PipelineNode{
		ID:     "v2",
		Type:   NodeTypeStep,
		Config: &MultimodalConfig{Modality: ModalityVision, Model: "gpt-4-turbo"},
	})
	_ = p.AddNode(&PipelineNode{
		ID:   "fan",
		Type: NodeTypeParallel,
		Parallel: &ParallelFan{
			NodeIDs: []string{"v1", "v2"},
			Merge:   MergeCheapest,
		},
	})

	input := &MultimodalRequest{
		Text:   "describe",
		Images: []MediaInput{{URL: "https://example.com/img.jpg"}},
	}
	result, err := executor.Execute(context.Background(), p, input)
	if err != nil {
		t.Fatal(err)
	}
	if result.Final == nil {
		t.Fatal("expected final output")
	}
}

func TestPipelineExecutor_Execute_Parallel_MissingTarget(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:   "fan",
		Type: NodeTypeParallel,
		Parallel: &ParallelFan{
			NodeIDs: []string{"nonexistent"},
			Merge:   MergeAll,
		},
	})

	_, err := executor.Execute(context.Background(), p, &MultimodalRequest{Text: "hi"})
	if err == nil {
		t.Error("expected error for missing parallel target")
	}
}

func TestPipelineExecutor_Execute_Parallel_NoTargets(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:       "fan",
		Type:     NodeTypeParallel,
		Parallel: &ParallelFan{},
	})

	_, err := executor.Execute(context.Background(), p, &MultimodalRequest{Text: "hi"})
	if err == nil {
		t.Error("expected error for empty parallel targets")
	}
}

func TestPipelineExecutor_Execute_Conditional_NilCondition(t *testing.T) {
	handler := NewHandler(pipelineLogger())
	executor := NewPipelineExecutor(handler, pipelineLogger())

	p := NewPipeline(pipelineLogger())
	_ = p.AddNode(&PipelineNode{
		ID:   "route",
		Type: NodeTypeConditional,
	})

	_, err := executor.Execute(context.Background(), p, &MultimodalRequest{Text: "hi"})
	if err == nil {
		t.Error("expected error for nil condition")
	}
}

// --- responseToRequest Tests ---

func TestResponseToRequest(t *testing.T) {
	resp := &MultimodalResponse{
		Text: "hello",
		Image: &MediaOutput{
			URL:      "https://example.com/img.png",
			Base64:   "abc123",
			MimeType: "image/png",
		},
		Audio: &MediaOutput{
			Base64:   "audio123",
			MimeType: "audio/mp3",
		},
	}
	req := responseToRequest(resp)
	if req.Text != "hello" {
		t.Errorf("expected text 'hello', got %q", req.Text)
	}
	if len(req.Images) != 1 {
		t.Fatalf("expected 1 image, got %d", len(req.Images))
	}
	if req.Images[0].URL != "https://example.com/img.png" {
		t.Errorf("expected image URL, got %q", req.Images[0].URL)
	}
	if req.Audio == nil || req.Audio.MimeType != "audio/mp3" {
		t.Error("expected audio in request")
	}
}

func TestResponseToRequest_TextOnly(t *testing.T) {
	resp := &MultimodalResponse{Text: "just text"}
	req := responseToRequest(resp)
	if req.Text != "just text" {
		t.Errorf("expected 'just text', got %q", req.Text)
	}
	if len(req.Images) != 0 {
		t.Error("expected no images")
	}
	if req.Audio != nil {
		t.Error("expected no audio")
	}
}
