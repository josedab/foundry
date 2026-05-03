package multimodal

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// --- resolveProvider Tests ---

func TestResolveProvider(t *testing.T) {
	tests := []struct {
		model, want string
	}{
		{"gpt-4o", "openai"},
		{"gpt-4-turbo", "openai"},
		{"dall-e-3", "openai"},
		{"dall-e-2", "openai"},
		{"whisper-1", "openai"},
		{"tts-1", "openai"},
		{"tts-1-hd", "openai"},
		{"gemini-1.5-pro", "google"},
		{"gemini-2.0-flash", "google"},
		{"claude-sonnet-4-20250514", "anthropic"},
		{"unknown-model", "unknown"},
		{"", "unknown"},
	}
	for _, tt := range tests {
		got := resolveProvider(tt.model)
		if got != tt.want {
			t.Errorf("resolveProvider(%q) = %q, want %q", tt.model, got, tt.want)
		}
	}
}

// --- SupportedModels Tests ---

func TestVisionHandler_SupportedModels(t *testing.T) {
	h := &VisionHandler{logger: testLogger()}
	models := h.SupportedModels()
	if len(models) == 0 {
		t.Error("expected supported models")
	}
	found := false
	for _, m := range models {
		if m == "gpt-4o" {
			found = true
		}
	}
	if !found {
		t.Error("expected gpt-4o in supported models")
	}
}

func TestAudioHandler_SupportedModels(t *testing.T) {
	h := &AudioHandler{logger: testLogger()}
	models := h.SupportedModels()
	if len(models) == 0 {
		t.Error("expected supported models")
	}
	found := false
	for _, m := range models {
		if m == "whisper-1" {
			found = true
		}
	}
	if !found {
		t.Error("expected whisper-1 in supported models")
	}
}

func TestImageGenerationHandler_SupportedModels(t *testing.T) {
	h := &ImageGenerationHandler{logger: testLogger()}
	models := h.SupportedModels()
	if len(models) == 0 {
		t.Error("expected supported models")
	}
	found := false
	for _, m := range models {
		if m == "dall-e-3" {
			found = true
		}
	}
	if !found {
		t.Error("expected dall-e-3 in supported models")
	}
}

// --- VideoHandler Tests ---

func TestVideoHandler_SupportedModels(t *testing.T) {
	h := &VideoHandler{logger: testLogger()}
	models := h.SupportedModels()
	if len(models) == 0 {
		t.Error("expected supported models")
	}
}

func TestVideoHandler_Handle_WithVideo(t *testing.T) {
	h := &VideoHandler{logger: testLogger()}
	config := &MultimodalConfig{Model: "gemini-1.5-pro"}

	req := &MultimodalRequest{
		Video: &MediaInput{URL: "https://example.com/video.mp4"},
	}

	resp, err := h.Handle(context.Background(), config, req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.CostUSD <= 0 {
		t.Error("expected positive cost")
	}
	if resp.Provider != "google" {
		t.Errorf("expected google provider, got %s", resp.Provider)
	}
}

func TestVideoHandler_Handle_WithFrames(t *testing.T) {
	h := &VideoHandler{logger: testLogger()}
	config := &MultimodalConfig{Model: "gpt-4o"}

	req := &MultimodalRequest{
		Images: []MediaInput{
			{URL: "frame1.jpg"},
			{URL: "frame2.jpg"},
			{URL: "frame3.jpg"},
		},
	}

	resp, err := h.Handle(context.Background(), config, req)
	if err != nil {
		t.Fatal(err)
	}
	// 3 frames × 0.005 per frame
	if resp.CostUSD != 0.015 {
		t.Errorf("expected cost 0.015, got %f", resp.CostUSD)
	}
}

func TestVideoHandler_Handle_NoInput(t *testing.T) {
	h := &VideoHandler{logger: testLogger()}
	config := &MultimodalConfig{Model: "gpt-4o"}

	_, err := h.Handle(context.Background(), config, &MultimodalRequest{})
	if err == nil {
		t.Error("expected error for no video/frame input")
	}
}

// --- DetectModality Tests ---

func TestDetectModality(t *testing.T) {
	tests := []struct {
		name  string
		input MultimodalRequest
		want  Modality
	}{
		{"text only", MultimodalRequest{Text: "hello"}, ModalityText},
		{"images", MultimodalRequest{Images: []MediaInput{{URL: "img.jpg"}}}, ModalityVision},
		{"audio", MultimodalRequest{Audio: &MediaInput{URL: "audio.mp3"}}, ModalityAudio},
		{"video", MultimodalRequest{Video: &MediaInput{URL: "video.mp4"}}, ModalityVideo},
		{"multimodal", MultimodalRequest{Text: "desc", Images: []MediaInput{{URL: "img.jpg"}}}, ModalityMultimodal},
		{"empty", MultimodalRequest{}, ModalityText},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, _ := json.Marshal(tt.input)
			got := DetectModality(data)
			if got != tt.want {
				t.Errorf("expected %s, got %s", tt.want, got)
			}
		})
	}
}

func TestDetectModality_InvalidJSON(t *testing.T) {
	got := DetectModality([]byte("not json"))
	if got != ModalityText {
		t.Errorf("expected text for invalid JSON, got %s", got)
	}
}

// --- BuildPipeline Tests ---

func TestBuildPipeline_Valid(t *testing.T) {
	steps := []PipelineStep{
		{Name: "vision", Modality: ModalityVision, Model: "gpt-4o"},
		{Name: "audio", Modality: ModalityAudio, Model: "tts-1"},
	}

	configs, err := BuildPipeline(steps)
	if err != nil {
		t.Fatal(err)
	}
	if len(configs) != 2 {
		t.Errorf("expected 2 configs, got %d", len(configs))
	}
}

func TestBuildPipeline_InvalidStep(t *testing.T) {
	steps := []PipelineStep{
		{Name: "bad", Modality: "invalid_modality", Model: "gpt-4o"},
	}

	_, err := BuildPipeline(steps)
	if err == nil {
		t.Error("expected error for invalid modality")
	}
}

// --- RegisterVideoHandler ---

func TestRegisterVideoHandler(t *testing.T) {
	h := NewHandler(testLogger())
	RegisterVideoHandler(h, testLogger())

	// Video handler should now be registered
	h.mu.RLock()
	_, ok := h.handlers["video"]
	h.mu.RUnlock()
	if !ok {
		t.Error("expected video handler to be registered")
	}
}
