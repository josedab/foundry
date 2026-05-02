package multimodal

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestVisionHandler(t *testing.T) {
	h := NewHandler(slog.Default())
	config := &MultimodalConfig{
		Modality: ModalityVision,
		Model:    "gpt-4o",
	}

	input := &MultimodalRequest{
		Text:   "What is in this image?",
		Images: []MediaInput{{URL: "https://example.com/cat.jpg"}},
	}
	inputBytes, _ := json.Marshal(input)

	resp, err := h.Process(context.Background(), config, inputBytes)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text == "" {
		t.Error("expected non-empty text response")
	}
	if resp.Provider != "openai" {
		t.Errorf("expected openai provider, got %s", resp.Provider)
	}
}

func TestAudioTranscription(t *testing.T) {
	h := NewHandler(slog.Default())
	config := &MultimodalConfig{
		Modality: ModalityAudio,
		Model:    "whisper-1",
		Language: "en",
	}

	input := &MultimodalRequest{
		Audio: &MediaInput{Base64: "audio-data", MimeType: "audio/mp3"},
	}
	inputBytes, _ := json.Marshal(input)

	resp, err := h.Process(context.Background(), config, inputBytes)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text == "" {
		t.Error("expected transcription text")
	}
}

func TestTTS(t *testing.T) {
	h := NewHandler(slog.Default())
	config := &MultimodalConfig{
		Modality: ModalityAudio,
		Model:    "tts-1",
		Voice:    "nova",
	}

	input := &MultimodalRequest{Text: "Hello, world!"}
	inputBytes, _ := json.Marshal(input)

	resp, err := h.Process(context.Background(), config, inputBytes)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Audio == nil {
		t.Fatal("expected audio output")
	}
	if resp.Audio.MimeType != "audio/mp3" {
		t.Errorf("expected audio/mp3, got %s", resp.Audio.MimeType)
	}
}

func TestImageGeneration(t *testing.T) {
	h := NewHandler(slog.Default())
	config := &MultimodalConfig{
		Modality: ModalityImage,
		Model:    "dall-e-3",
		Size:     "1024x1024",
		Quality:  "hd",
	}

	input := &MultimodalRequest{Text: "A sunset over mountains"}
	inputBytes, _ := json.Marshal(input)

	resp, err := h.Process(context.Background(), config, inputBytes)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Image == nil {
		t.Fatal("expected image output")
	}
	if resp.CostUSD != 0.12 {
		t.Errorf("expected cost 0.12 for HD DALL-E 3, got %f", resp.CostUSD)
	}
}

func TestParseConfig(t *testing.T) {
	config := map[string]interface{}{
		"modality":      "vision",
		"model":         "gpt-4o",
		"input_format":  "url",
		"output_format": "text",
		"max_tokens":    float64(2048),
	}

	mc, err := ParseConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	if mc.Modality != ModalityVision {
		t.Errorf("expected vision, got %s", mc.Modality)
	}
	if mc.MaxTokens != 2048 {
		t.Errorf("expected 2048, got %d", mc.MaxTokens)
	}
}

func TestParseConfigErrors(t *testing.T) {
	_, err := ParseConfig(map[string]interface{}{})
	if err == nil {
		t.Error("expected error for missing modality")
	}

	_, err = ParseConfig(map[string]interface{}{
		"modality": "vision",
	})
	if err == nil {
		t.Error("expected error for missing model")
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		config  MultimodalConfig
		wantErr bool
	}{
		{name: "valid vision", config: MultimodalConfig{Modality: ModalityVision, Model: "gpt-4o"}, wantErr: false},
		{name: "unknown modality", config: MultimodalConfig{Modality: "smell", Model: "m1"}, wantErr: true},
		{name: "no model", config: MultimodalConfig{Modality: ModalityVision}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestChain(t *testing.T) {
	h := NewHandler(slog.Default())

	steps := []struct {
		Name   string
		Config *MultimodalConfig
		Input  *MultimodalRequest
	}{
		{
			Name:   "transcribe",
			Config: &MultimodalConfig{Modality: ModalityAudio, Model: "whisper-1"},
			Input:  &MultimodalRequest{Audio: &MediaInput{Base64: "audio", MimeType: "audio/mp3"}},
		},
		{
			Name:   "analyze",
			Config: &MultimodalConfig{Modality: ModalityImage, Model: "dall-e-3"},
			// Input will be piped from transcription output
		},
	}

	result, err := h.Chain(context.Background(), steps)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Steps) != 2 {
		t.Errorf("expected 2 steps, got %d", len(result.Steps))
	}
	if result.TotalCost == 0 {
		t.Error("expected non-zero total cost")
	}
}

func TestEncodeDecodeImage(t *testing.T) {
	data := []byte("fake-image-data")
	encoded := EncodeImage(data, "image/png")
	if encoded.MimeType != "image/png" {
		t.Errorf("expected image/png, got %s", encoded.MimeType)
	}

	decoded, err := DecodeBase64(encoded.Base64)
	if err != nil {
		t.Fatal(err)
	}
	if string(decoded) != string(data) {
		t.Error("decoded data doesn't match original")
	}
}

func TestSupportedModalities(t *testing.T) {
	mods := SupportedModalities()
	if len(mods) != 5 {
		t.Errorf("expected 5 modalities, got %d", len(mods))
	}
}
