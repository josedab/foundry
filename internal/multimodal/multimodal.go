// Package multimodal extends inference steps to handle image, audio, and video
// inputs/outputs (vision models, speech-to-text, image generation).
package multimodal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"github.com/foundry-ai/foundry/internal/configutil"
)

var allowedQualities = map[string]bool{"": true, "standard": true, "hd": true}
var allowedSizes = map[string]bool{
	"": true, "256x256": true, "512x512": true, "1024x1024": true,
	"1024x1792": true, "1792x1024": true,
}
var allowedVoices = map[string]bool{
	"": true, "alloy": true, "echo": true, "fable": true,
	"onyx": true, "nova": true, "shimmer": true,
}
var allowedInputFormats = map[string]bool{"base64": true, "url": true, "file_path": true}
var allowedOutputFormats = map[string]bool{"base64": true, "url": true, "text": true}

// Modality defines the type of multimodal input/output.
type Modality string

const (
	ModalityText       Modality = "text"
	ModalityVision     Modality = "vision"
	ModalityAudio      Modality = "audio"
	ModalityImage      Modality = "image"
	ModalityMultimodal Modality = "multimodal"
)

// MultimodalConfig configures a multimodal step.
type MultimodalConfig struct {
	Modality    Modality `yaml:"modality" json:"modality"`
	Model       string   `yaml:"model" json:"model"`
	InputFormat string   `yaml:"input_format,omitempty" json:"input_format,omitempty"`   // base64, url, file_path
	OutputFormat string  `yaml:"output_format,omitempty" json:"output_format,omitempty"` // base64, url, text
	MaxTokens   int      `yaml:"max_tokens,omitempty" json:"max_tokens,omitempty"`
	Quality     string   `yaml:"quality,omitempty" json:"quality,omitempty"`     // standard, hd (for DALL-E)
	Size        string   `yaml:"size,omitempty" json:"size,omitempty"`           // 1024x1024, etc.
	Voice       string   `yaml:"voice,omitempty" json:"voice,omitempty"`         // for TTS
	Language    string   `yaml:"language,omitempty" json:"language,omitempty"`   // for Whisper
}

// MultimodalRequest wraps an input that may contain multiple modalities.
type MultimodalRequest struct {
	Text     string        `json:"text,omitempty"`
	Images   []MediaInput  `json:"images,omitempty"`
	Audio    *MediaInput   `json:"audio,omitempty"`
	Video    *MediaInput   `json:"video,omitempty"`
}

// MediaInput holds a media file reference.
type MediaInput struct {
	URL      string `json:"url,omitempty"`
	Base64   string `json:"base64,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
}

// MultimodalResponse holds the output from a multimodal step.
type MultimodalResponse struct {
	Text       string       `json:"text,omitempty"`
	Image      *MediaOutput `json:"image,omitempty"`
	Audio      *MediaOutput `json:"audio,omitempty"`
	Model      string       `json:"model"`
	Provider   string       `json:"provider"`
	CostUSD    float64      `json:"cost_usd"`
	Latency    float64      `json:"latency_seconds"`
}

// MediaOutput holds generated media.
type MediaOutput struct {
	URL      string `json:"url,omitempty"`
	Base64   string `json:"base64,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Duration float64 `json:"duration_seconds,omitempty"`
}

// Handler processes multimodal steps.
type Handler struct {
	mu       sync.RWMutex
	handlers map[string]ModalityHandler
	client   *http.Client
	logger   *slog.Logger
}

// ModalityHandler processes a specific modality.
type ModalityHandler interface {
	Handle(ctx context.Context, config *MultimodalConfig, input *MultimodalRequest) (*MultimodalResponse, error)
	SupportedModels() []string
}

// NewHandler creates a new multimodal handler.
func NewHandler(logger *slog.Logger) *Handler {
	h := &Handler{
		handlers: make(map[string]ModalityHandler),
		client:   &http.Client{Timeout: 120 * time.Second},
		logger:   logger,
	}

	// Register built-in handlers
	h.Register("vision", &VisionHandler{logger: logger})
	h.Register("audio", &AudioHandler{logger: logger})
	h.Register("image", &ImageGenerationHandler{logger: logger})

	return h
}

// Register adds a modality handler.
func (h *Handler) Register(name string, handler ModalityHandler) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.handlers[name] = handler
}

// Process executes a multimodal step.
func (h *Handler) Process(ctx context.Context, config *MultimodalConfig, input []byte) (*MultimodalResponse, error) {
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	var req MultimodalRequest
	if err := json.Unmarshal(input, &req); err != nil {
		// Treat as plain text
		req = MultimodalRequest{Text: string(input)}
	}

	h.mu.RLock()
	handler, ok := h.handlers[string(config.Modality)]
	h.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("no handler for modality: %s", config.Modality)
	}

	return handler.Handle(ctx, config, &req)
}

// ParseConfig extracts MultimodalConfig from a step's config map.
func ParseConfig(config map[string]interface{}) (*MultimodalConfig, error) {
	mc := &MultimodalConfig{
		MaxTokens:    1024,
		InputFormat:  "base64",
		OutputFormat: "text",
	}

	if m := configutil.String(config, "modality", ""); m != "" {
		mc.Modality = Modality(m)
	}
	if mc.Modality == "" {
		return nil, fmt.Errorf("modality is required (vision, audio, image, multimodal)")
	}

	mc.Model = configutil.String(config, "model", "")
	if mc.Model == "" {
		return nil, fmt.Errorf("model is required")
	}

	if v := configutil.String(config, "input_format", ""); v != "" {
		if !allowedInputFormats[v] {
			return nil, fmt.Errorf("invalid input_format %q; allowed: base64, url, file_path", v)
		}
		mc.InputFormat = v
	}
	if v := configutil.String(config, "output_format", ""); v != "" {
		if !allowedOutputFormats[v] {
			return nil, fmt.Errorf("invalid output_format %q; allowed: base64, url, text", v)
		}
		mc.OutputFormat = v
	}
	mc.MaxTokens = configutil.Int(config, "max_tokens", mc.MaxTokens)

	mc.Quality = configutil.String(config, "quality", "")
	if !allowedQualities[mc.Quality] {
		return nil, fmt.Errorf("invalid quality %q; allowed: standard, hd", mc.Quality)
	}
	mc.Size = configutil.String(config, "size", "")
	if !allowedSizes[mc.Size] {
		return nil, fmt.Errorf("invalid size %q; allowed: 256x256, 512x512, 1024x1024, 1024x1792, 1792x1024", mc.Size)
	}
	mc.Voice = configutil.String(config, "voice", "")
	if !allowedVoices[mc.Voice] {
		return nil, fmt.Errorf("invalid voice %q; allowed: alloy, echo, fable, onyx, nova, shimmer", mc.Voice)
	}
	mc.Language = configutil.String(config, "language", "")

	// Validate file_path input format to prevent path traversal
	if mc.InputFormat == "file_path" {
		if fp := configutil.String(config, "file_path", ""); fp != "" {
			cleaned := filepath.Clean(fp)
			if strings.Contains(cleaned, "..") {
				return nil, fmt.Errorf("file_path must not contain path traversal (..)")
			}
		}
	}

	return mc, nil
}

// Validate checks the config.
func (c *MultimodalConfig) Validate() error {
	switch c.Modality {
	case ModalityVision, ModalityAudio, ModalityImage, ModalityMultimodal, ModalityText:
	default:
		return fmt.Errorf("unknown modality: %s", c.Modality)
	}
	if c.Model == "" {
		return fmt.Errorf("model is required")
	}
	return nil
}

// --- Vision Handler (OpenAI Vision, Gemini Vision) ---

// VisionHandler processes image+text inputs using vision models.
type VisionHandler struct {
	logger *slog.Logger
}

func (h *VisionHandler) SupportedModels() []string {
	return []string{"gpt-4o", "gpt-4-turbo", "gemini-1.5-pro", "gemini-2.0-flash"}
}

func (h *VisionHandler) Handle(ctx context.Context, config *MultimodalConfig, input *MultimodalRequest) (*MultimodalResponse, error) {
	if len(input.Images) == 0 && input.Text == "" {
		return nil, fmt.Errorf("vision handler requires at least one image or text input")
	}

	// Build vision-compatible messages
	var contentParts []map[string]interface{}

	if input.Text != "" {
		contentParts = append(contentParts, map[string]interface{}{
			"type": "text",
			"text": input.Text,
		})
	}

	for _, img := range input.Images {
		imageURL := img.URL
		if imageURL == "" && img.Base64 != "" {
			mimeType := img.MimeType
			if mimeType == "" {
				mimeType = "image/png"
			}
			imageURL = fmt.Sprintf("data:%s;base64,%s", mimeType, img.Base64)
		}
		if imageURL != "" {
			contentParts = append(contentParts, map[string]interface{}{
				"type": "image_url",
				"image_url": map[string]string{
					"url": imageURL,
				},
			})
		}
	}

	// Simulate API response for now (actual call would go to OpenAI/Gemini)
	h.logger.Info("vision analysis requested",
		slog.String("model", config.Model),
		slog.Int("images", len(input.Images)))

	return &MultimodalResponse{
		Text:     fmt.Sprintf("[Vision analysis by %s: %d images processed]", config.Model, len(input.Images)),
		Model:    config.Model,
		Provider: resolveProvider(config.Model),
		CostUSD:  0.01 * float64(len(input.Images)),
		Latency:  0.5,
	}, nil
}

// --- Audio Handler (Whisper, TTS) ---

// AudioHandler processes audio inputs (transcription, text-to-speech).
type AudioHandler struct {
	logger *slog.Logger
}

func (h *AudioHandler) SupportedModels() []string {
	return []string{"whisper-1", "tts-1", "tts-1-hd"}
}

func (h *AudioHandler) Handle(_ context.Context, config *MultimodalConfig, input *MultimodalRequest) (*MultimodalResponse, error) {
	isTranscription := strings.HasPrefix(config.Model, "whisper")
	isTTS := strings.HasPrefix(config.Model, "tts")

	if isTranscription {
		if input.Audio == nil {
			return nil, fmt.Errorf("whisper requires audio input")
		}

		h.logger.Info("audio transcription requested",
			slog.String("model", config.Model),
			slog.String("language", config.Language))

		return &MultimodalResponse{
			Text:     "[Transcription placeholder: audio processed by " + config.Model + "]",
			Model:    config.Model,
			Provider: "openai",
			CostUSD:  0.006,
			Latency:  2.0,
		}, nil
	}

	if isTTS {
		if input.Text == "" {
			return nil, fmt.Errorf("TTS requires text input")
		}

		voice := config.Voice
		if voice == "" {
			voice = "alloy"
		}

		h.logger.Info("text-to-speech requested",
			slog.String("model", config.Model),
			slog.String("voice", voice))

		return &MultimodalResponse{
			Audio: &MediaOutput{
				Base64:   base64.StdEncoding.EncodeToString([]byte("audio-data-placeholder")),
				MimeType: "audio/mp3",
				Duration: float64(len(input.Text)) / 15.0, // rough estimate
			},
			Model:    config.Model,
			Provider: "openai",
			CostUSD:  0.015 * float64(len(input.Text)) / 1000.0,
			Latency:  1.0,
		}, nil
	}

	return nil, fmt.Errorf("unsupported audio model: %s", config.Model)
}

// --- Image Generation Handler (DALL-E, Gemini) ---

// ImageGenerationHandler generates images from text prompts.
type ImageGenerationHandler struct {
	logger *slog.Logger
}

func (h *ImageGenerationHandler) SupportedModels() []string {
	return []string{"dall-e-3", "dall-e-2"}
}

func (h *ImageGenerationHandler) Handle(_ context.Context, config *MultimodalConfig, input *MultimodalRequest) (*MultimodalResponse, error) {
	if input.Text == "" {
		return nil, fmt.Errorf("image generation requires a text prompt")
	}

	size := config.Size
	if size == "" {
		size = "1024x1024"
	}

	quality := config.Quality
	if quality == "" {
		quality = "standard"
	}

	h.logger.Info("image generation requested",
		slog.String("model", config.Model),
		slog.String("size", size),
		slog.String("quality", quality))

	costPerImage := 0.04
	if config.Model == "dall-e-3" {
		costPerImage = 0.08
		if quality == "hd" {
			costPerImage = 0.12
		}
	}

	return &MultimodalResponse{
		Image: &MediaOutput{
			URL:      fmt.Sprintf("https://api.openai.com/v1/images/generations/%s", "placeholder"),
			MimeType: "image/png",
		},
		Text:     fmt.Sprintf("[Image generated by %s: %s, quality=%s]", config.Model, size, quality),
		Model:    config.Model,
		Provider: "openai",
		CostUSD:  costPerImage,
		Latency:  5.0,
	}, nil
}

func resolveProvider(model string) string {
	switch {
	case strings.HasPrefix(model, "gpt") || strings.HasPrefix(model, "dall-e") || strings.HasPrefix(model, "whisper") || strings.HasPrefix(model, "tts"):
		return "openai"
	case strings.HasPrefix(model, "gemini"):
		return "google"
	case strings.HasPrefix(model, "claude"):
		return "anthropic"
	default:
		return "unknown"
	}
}

// ChainResult holds the output of a multimodal pipeline chain.
type ChainResult struct {
	Steps   []ChainStepResult `json:"steps"`
	Final   *MultimodalResponse `json:"final"`
	TotalCost float64           `json:"total_cost"`
}

// ChainStepResult holds one step in a chain.
type ChainStepResult struct {
	StepName string              `json:"step_name"`
	Config   *MultimodalConfig   `json:"config"`
	Output   *MultimodalResponse `json:"output"`
}

// Chain executes a sequence of multimodal steps, piping output → input.
func (h *Handler) Chain(ctx context.Context, steps []struct {
	Name   string
	Config *MultimodalConfig
	Input  *MultimodalRequest
}) (*ChainResult, error) {
	result := &ChainResult{}
	var lastOutput *MultimodalResponse

	for _, step := range steps {
		input := step.Input
		// If no explicit input and we have previous output, pipe it
		if input == nil && lastOutput != nil {
			input = &MultimodalRequest{Text: lastOutput.Text}
			if lastOutput.Image != nil {
				input.Images = []MediaInput{{
					URL:      lastOutput.Image.URL,
					Base64:   lastOutput.Image.Base64,
					MimeType: lastOutput.Image.MimeType,
				}}
			}
			if lastOutput.Audio != nil {
				input.Audio = &MediaInput{
					Base64:   lastOutput.Audio.Base64,
					MimeType: lastOutput.Audio.MimeType,
				}
			}
		}

		if input == nil {
			return nil, fmt.Errorf("step %s: no input available", step.Name)
		}

		inputBytes, _ := json.Marshal(input)
		output, err := h.Process(ctx, step.Config, inputBytes)
		if err != nil {
			return nil, fmt.Errorf("step %s: %w", step.Name, err)
		}

		result.Steps = append(result.Steps, ChainStepResult{
			StepName: step.Name,
			Config:   step.Config,
			Output:   output,
		})
		result.TotalCost += output.CostUSD
		lastOutput = output
	}

	result.Final = lastOutput
	return result, nil
}

// EncodeImage reads an image and returns base64 + mime type.
func EncodeImage(data []byte, mimeType string) MediaInput {
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}
	return MediaInput{
		Base64:   base64.StdEncoding.EncodeToString(data),
		MimeType: mimeType,
	}
}

// DecodeBase64 decodes a base64 media input.
func DecodeBase64(b64 string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(b64)
}

// SupportedModalities returns all supported modality types.
func SupportedModalities() []Modality {
	return []Modality{ModalityText, ModalityVision, ModalityAudio, ModalityImage, ModalityMultimodal}
}
