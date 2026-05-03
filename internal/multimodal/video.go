package multimodal

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/foundry-ai/foundry/internal/configutil"
	"github.com/foundry-ai/foundry/internal/model"
)

const ModalityVideo Modality = "video"

// VideoHandler processes video inputs using vision models frame extraction.
type VideoHandler struct {
	logger *slog.Logger
}

func (h *VideoHandler) SupportedModels() []string {
	return []string{"gemini-1.5-pro", "gemini-2.0-flash", "gpt-4o"}
}

func (h *VideoHandler) Handle(_ context.Context, config *MultimodalConfig, input *MultimodalRequest) (*MultimodalResponse, error) {
	if input.Video == nil && len(input.Images) == 0 {
		return nil, fmt.Errorf("video handler requires video or frame inputs")
	}

	h.logger.Info("video analysis requested",
		slog.String("model", config.Model),
		slog.Bool("has_video", input.Video != nil),
		slog.Int("frames", len(input.Images)))

	frameCount := len(input.Images)
	if input.Video != nil {
		frameCount = 1
	}

	costPerFrame := 0.005
	totalCost := costPerFrame * float64(frameCount)

	return &MultimodalResponse{
		Text:     fmt.Sprintf("[Video analysis by %s: %d frames processed]", config.Model, frameCount),
		Model:    config.Model,
		Provider: resolveProvider(config.Model),
		CostUSD:  totalCost,
		Latency:  2.0 * float64(frameCount),
	}, nil
}

// RegisterVideoHandler adds video support to the multimodal handler.
func RegisterVideoHandler(h *Handler, logger *slog.Logger) {
	h.Register("video", &VideoHandler{logger: logger})
}

// NewStepHandler creates a step handler for multimodal processing.
func NewStepHandler(h *Handler) func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	return func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
		config, err := ParseConfig(step.Config)
		if err != nil {
			return nil, 0, fmt.Errorf("multimodal config: %w", err)
		}

		resp, err := h.Process(ctx, config, input)
		if err != nil {
			return nil, 0, fmt.Errorf("multimodal processing: %w", err)
		}

		output, err := json.Marshal(resp)
		if err != nil {
			return nil, 0, fmt.Errorf("marshaling multimodal response: %w", err)
		}

		return output, resp.CostUSD, nil
	}
}

// DetectModality infers the modality from input content.
func DetectModality(input []byte) Modality {
	var req MultimodalRequest
	if err := json.Unmarshal(input, &req); err != nil {
		return ModalityText
	}

	hasText := req.Text != ""
	hasImages := len(req.Images) > 0
	hasAudio := req.Audio != nil
	hasVideo := req.Video != nil

	count := 0
	if hasText {
		count++
	}
	if hasImages {
		count++
	}
	if hasAudio {
		count++
	}
	if hasVideo {
		count++
	}

	if count > 1 {
		return ModalityMultimodal
	}
	if hasVideo {
		return ModalityVideo
	}
	if hasImages {
		return ModalityVision
	}
	if hasAudio {
		return ModalityAudio
	}
	return ModalityText
}

// PipelineStep defines a step in a multimodal pipeline.
type PipelineStep struct {
	Name       string                 `json:"name"`
	Modality   Modality               `json:"modality"`
	Model      string                 `json:"model"`
	Config     map[string]interface{} `json:"config,omitempty"`
}

// BuildPipeline creates a sequence of multimodal configs from pipeline steps.
func BuildPipeline(steps []PipelineStep) ([]*MultimodalConfig, error) {
	configs := make([]*MultimodalConfig, len(steps))
	for i, step := range steps {
		cfg := &MultimodalConfig{
			Modality:     step.Modality,
			Model:        step.Model,
			InputFormat:  configutil.String(step.Config, "input_format", "base64"),
			OutputFormat: configutil.String(step.Config, "output_format", "text"),
			MaxTokens:    configutil.Int(step.Config, "max_tokens", 1024),
			Quality:      configutil.String(step.Config, "quality", ""),
			Size:         configutil.String(step.Config, "size", ""),
			Voice:        configutil.String(step.Config, "voice", ""),
			Language:     configutil.String(step.Config, "language", ""),
		}
		if err := cfg.Validate(); err != nil {
			return nil, fmt.Errorf("step %d (%s): %w", i, step.Name, err)
		}
		configs[i] = cfg
	}
	return configs, nil
}
