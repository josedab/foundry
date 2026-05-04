package multimodal

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"
)

// MediaType classifies the kind of media content.
type MediaType string

const (
	MediaTypeImage     MediaType = "image"
	MediaTypeAudio     MediaType = "audio"
	MediaTypeVideo     MediaType = "video"
	MediaTypeDocument  MediaType = "document"
	MediaTypeEmbedding MediaType = "embedding"
)

// AllMediaTypes returns all supported media types.
func AllMediaTypes() []MediaType {
	return []MediaType{MediaTypeImage, MediaTypeAudio, MediaTypeVideo, MediaTypeDocument, MediaTypeEmbedding}
}

// Valid reports whether the media type is a recognized value.
func (mt MediaType) Valid() bool {
	switch mt {
	case MediaTypeImage, MediaTypeAudio, MediaTypeVideo, MediaTypeDocument, MediaTypeEmbedding:
		return true
	}
	return false
}

// ToModality maps a MediaType to the corresponding Modality.
func (mt MediaType) ToModality() Modality {
	switch mt {
	case MediaTypeImage:
		return ModalityVision
	case MediaTypeAudio:
		return ModalityAudio
	case MediaTypeVideo:
		return ModalityVideo
	case MediaTypeDocument:
		return ModalityText
	case MediaTypeEmbedding:
		return ModalityText
	default:
		return ModalityText
	}
}

// FormatSpec describes a supported media format with its constraints.
type FormatSpec struct {
	MimeType      string `json:"mime_type"`
	Extension     string `json:"extension"`
	MaxFileSizeBytes int64  `json:"max_file_size_bytes"`
	MaxWidth      int    `json:"max_width,omitempty"`
	MaxHeight     int    `json:"max_height,omitempty"`
	MaxDurationS  float64 `json:"max_duration_seconds,omitempty"`
}

// MediaObject is a rich media container with metadata, format, and validation state.
type MediaObject struct {
	Type      MediaType         `json:"type"`
	MimeType  string            `json:"mime_type"`
	Data      []byte            `json:"-"`
	URL       string            `json:"url,omitempty"`
	SizeBytes int64             `json:"size_bytes"`
	Width     int               `json:"width,omitempty"`
	Height    int               `json:"height,omitempty"`
	DurationS float64           `json:"duration_seconds,omitempty"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

// DetectMediaType infers the MediaType from a MIME type string.
func DetectMediaType(mimeType string) MediaType {
	lower := strings.ToLower(mimeType)
	switch {
	case strings.HasPrefix(lower, "image/"):
		return MediaTypeImage
	case strings.HasPrefix(lower, "audio/"):
		return MediaTypeAudio
	case strings.HasPrefix(lower, "video/"):
		return MediaTypeVideo
	case strings.HasPrefix(lower, "application/pdf"),
		strings.HasPrefix(lower, "text/"),
		strings.HasPrefix(lower, "application/msword"),
		strings.HasPrefix(lower, "application/vnd.openxmlformats"):
		return MediaTypeDocument
	default:
		return MediaTypeDocument
	}
}

// ToMediaInput converts a MediaObject to the existing MediaInput type.
func (mo *MediaObject) ToMediaInput() MediaInput {
	return MediaInput{
		URL:      mo.URL,
		MimeType: mo.MimeType,
	}
}

// ValidationError describes a media validation failure.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

// MediaValidator validates MediaObject instances against format specifications.
type MediaValidator struct {
	mu     sync.RWMutex
	specs  map[string]FormatSpec // keyed by mime type
	logger *slog.Logger
}

// NewMediaValidator creates a MediaValidator with built-in format specs.
func NewMediaValidator(logger *slog.Logger) *MediaValidator {
	v := &MediaValidator{
		specs:  make(map[string]FormatSpec),
		logger: logger,
	}

	// Register common defaults
	defaults := []FormatSpec{
		{MimeType: "image/png", Extension: ".png", MaxFileSizeBytes: 20 * 1024 * 1024, MaxWidth: 8192, MaxHeight: 8192},
		{MimeType: "image/jpeg", Extension: ".jpg", MaxFileSizeBytes: 20 * 1024 * 1024, MaxWidth: 8192, MaxHeight: 8192},
		{MimeType: "image/gif", Extension: ".gif", MaxFileSizeBytes: 20 * 1024 * 1024, MaxWidth: 4096, MaxHeight: 4096},
		{MimeType: "image/webp", Extension: ".webp", MaxFileSizeBytes: 20 * 1024 * 1024, MaxWidth: 8192, MaxHeight: 8192},
		{MimeType: "audio/mp3", Extension: ".mp3", MaxFileSizeBytes: 25 * 1024 * 1024, MaxDurationS: 7200},
		{MimeType: "audio/mpeg", Extension: ".mp3", MaxFileSizeBytes: 25 * 1024 * 1024, MaxDurationS: 7200},
		{MimeType: "audio/wav", Extension: ".wav", MaxFileSizeBytes: 25 * 1024 * 1024, MaxDurationS: 7200},
		{MimeType: "video/mp4", Extension: ".mp4", MaxFileSizeBytes: 100 * 1024 * 1024, MaxDurationS: 3600},
		{MimeType: "video/webm", Extension: ".webm", MaxFileSizeBytes: 100 * 1024 * 1024, MaxDurationS: 3600},
		{MimeType: "application/pdf", Extension: ".pdf", MaxFileSizeBytes: 50 * 1024 * 1024},
	}
	for _, spec := range defaults {
		v.specs[spec.MimeType] = spec
	}
	return v
}

// RegisterFormat adds or replaces a format specification.
func (v *MediaValidator) RegisterFormat(spec FormatSpec) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.specs[spec.MimeType] = spec
}

// Validate checks a MediaObject against registered format specs.
func (v *MediaValidator) Validate(obj *MediaObject) error {
	if obj == nil {
		return &ValidationError{Field: "object", Message: "media object is nil"}
	}
	if !obj.Type.Valid() {
		return &ValidationError{Field: "type", Message: fmt.Sprintf("unknown media type: %s", obj.Type)}
	}
	if obj.MimeType == "" {
		return &ValidationError{Field: "mime_type", Message: "mime type is required"}
	}

	v.mu.RLock()
	spec, ok := v.specs[obj.MimeType]
	v.mu.RUnlock()

	if !ok {
		return &ValidationError{Field: "mime_type", Message: fmt.Sprintf("unsupported format: %s", obj.MimeType)}
	}

	if spec.MaxFileSizeBytes > 0 && obj.SizeBytes > spec.MaxFileSizeBytes {
		return &ValidationError{
			Field:   "size",
			Message: fmt.Sprintf("file size %d exceeds maximum %d bytes", obj.SizeBytes, spec.MaxFileSizeBytes),
		}
	}

	if spec.MaxWidth > 0 && obj.Width > spec.MaxWidth {
		return &ValidationError{
			Field:   "width",
			Message: fmt.Sprintf("width %d exceeds maximum %d", obj.Width, spec.MaxWidth),
		}
	}
	if spec.MaxHeight > 0 && obj.Height > spec.MaxHeight {
		return &ValidationError{
			Field:   "height",
			Message: fmt.Sprintf("height %d exceeds maximum %d", obj.Height, spec.MaxHeight),
		}
	}
	if spec.MaxDurationS > 0 && obj.DurationS > spec.MaxDurationS {
		return &ValidationError{
			Field:   "duration",
			Message: fmt.Sprintf("duration %.1fs exceeds maximum %.1fs", obj.DurationS, spec.MaxDurationS),
		}
	}

	v.logger.Debug("media validated",
		slog.String("type", string(obj.Type)),
		slog.String("mime", obj.MimeType))
	return nil
}

// SupportedFormats returns all registered format MIME types.
func (v *MediaValidator) SupportedFormats() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	formats := make([]string, 0, len(v.specs))
	for mime := range v.specs {
		formats = append(formats, mime)
	}
	return formats
}

// TransformOp describes a media transformation operation.
type TransformOp string

const (
	TransformResize    TransformOp = "resize"
	TransformTranscode TransformOp = "transcode"
	TransformConvert   TransformOp = "convert"
)

// TransformRequest specifies a transformation to apply.
type TransformRequest struct {
	Op         TransformOp `json:"op"`
	TargetMime string      `json:"target_mime,omitempty"`
	Width      int         `json:"width,omitempty"`
	Height     int         `json:"height,omitempty"`
}

// MediaTransformer transforms media objects between formats.
type MediaTransformer struct {
	mu     sync.RWMutex
	rules  map[string][]string // source mime -> allowed target mimes
	logger *slog.Logger
}

// NewMediaTransformer creates a MediaTransformer with common conversion rules.
func NewMediaTransformer(logger *slog.Logger) *MediaTransformer {
	t := &MediaTransformer{
		rules:  make(map[string][]string),
		logger: logger,
	}

	// Register default conversion rules
	t.rules["image/png"] = []string{"image/jpeg", "image/webp"}
	t.rules["image/jpeg"] = []string{"image/png", "image/webp"}
	t.rules["image/webp"] = []string{"image/png", "image/jpeg"}
	t.rules["audio/wav"] = []string{"audio/mp3", "audio/mpeg"}
	t.rules["audio/mp3"] = []string{"audio/wav"}
	t.rules["video/mp4"] = []string{"video/webm"}
	t.rules["video/webm"] = []string{"video/mp4"}
	return t
}

// RegisterRule adds a conversion path from source to target MIME type.
func (t *MediaTransformer) RegisterRule(sourceMime, targetMime string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rules[sourceMime] = append(t.rules[sourceMime], targetMime)
}

// CanTransform reports whether a conversion from source to target is registered.
func (t *MediaTransformer) CanTransform(sourceMime, targetMime string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	targets, ok := t.rules[sourceMime]
	if !ok {
		return false
	}
	for _, m := range targets {
		if m == targetMime {
			return true
		}
	}
	return false
}

// Transform applies a transformation to a MediaObject, returning a new object.
// Actual transcoding is out-of-scope; this validates the conversion path and
// returns a transformed descriptor with updated metadata.
func (t *MediaTransformer) Transform(obj *MediaObject, req TransformRequest) (*MediaObject, error) {
	if obj == nil {
		return nil, fmt.Errorf("transform: source object is nil")
	}

	switch req.Op {
	case TransformResize:
		if obj.Type != MediaTypeImage && obj.Type != MediaTypeVideo {
			return nil, fmt.Errorf("transform: resize not supported for %s", obj.Type)
		}
		if req.Width <= 0 || req.Height <= 0 {
			return nil, fmt.Errorf("transform: resize requires positive width and height")
		}
		result := *obj
		result.Width = req.Width
		result.Height = req.Height
		t.logger.Info("media resized",
			slog.String("type", string(obj.Type)),
			slog.Int("width", req.Width),
			slog.Int("height", req.Height))
		return &result, nil

	case TransformTranscode, TransformConvert:
		if req.TargetMime == "" {
			return nil, fmt.Errorf("transform: target MIME type is required")
		}
		if !t.CanTransform(obj.MimeType, req.TargetMime) {
			return nil, fmt.Errorf("transform: cannot convert %s to %s", obj.MimeType, req.TargetMime)
		}
		result := *obj
		result.MimeType = req.TargetMime
		result.Type = DetectMediaType(req.TargetMime)
		t.logger.Info("media transcoded",
			slog.String("from", obj.MimeType),
			slog.String("to", req.TargetMime))
		return &result, nil

	default:
		return nil, fmt.Errorf("transform: unknown operation: %s", req.Op)
	}
}

// ProviderCapabilities describes what a provider supports for a given media type.
type ProviderCapabilities struct {
	Provider       string      `json:"provider"`
	SupportedTypes []MediaType `json:"supported_types"`
	MaxFileSize    int64       `json:"max_file_size_bytes"`
	Formats        []string    `json:"formats"`
	Models         []string    `json:"models"`
}

// SupportsType reports whether the provider supports the given media type.
func (pc *ProviderCapabilities) SupportsType(mt MediaType) bool {
	for _, t := range pc.SupportedTypes {
		if t == mt {
			return true
		}
	}
	return false
}

// SupportsFormat reports whether the provider supports the given MIME type.
func (pc *ProviderCapabilities) SupportsFormat(mimeType string) bool {
	for _, f := range pc.Formats {
		if f == mimeType {
			return true
		}
	}
	return false
}

// MediaRegistry tracks supported formats and provider capabilities.
type MediaRegistry struct {
	mu        sync.RWMutex
	providers map[string]*ProviderCapabilities
	logger    *slog.Logger
}

// NewMediaRegistry creates a MediaRegistry with built-in provider configurations.
func NewMediaRegistry(logger *slog.Logger) *MediaRegistry {
	r := &MediaRegistry{
		providers: make(map[string]*ProviderCapabilities),
		logger:    logger,
	}

	r.providers["openai"] = &ProviderCapabilities{
		Provider:       "openai",
		SupportedTypes: []MediaType{MediaTypeImage, MediaTypeAudio},
		MaxFileSize:    20 * 1024 * 1024,
		Formats:        []string{"image/png", "image/jpeg", "image/gif", "image/webp", "audio/mp3", "audio/mpeg", "audio/wav"},
		Models:         []string{"gpt-4o", "gpt-4-turbo", "dall-e-3", "dall-e-2", "whisper-1", "tts-1", "tts-1-hd"},
	}
	r.providers["google"] = &ProviderCapabilities{
		Provider:       "google",
		SupportedTypes: []MediaType{MediaTypeImage, MediaTypeAudio, MediaTypeVideo},
		MaxFileSize:    100 * 1024 * 1024,
		Formats:        []string{"image/png", "image/jpeg", "image/webp", "audio/mp3", "audio/wav", "video/mp4", "video/webm"},
		Models:         []string{"gemini-1.5-pro", "gemini-2.0-flash"},
	}
	r.providers["anthropic"] = &ProviderCapabilities{
		Provider:       "anthropic",
		SupportedTypes: []MediaType{MediaTypeImage, MediaTypeDocument},
		MaxFileSize:    20 * 1024 * 1024,
		Formats:        []string{"image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf"},
		Models:         []string{"claude-sonnet-4-20250514", "claude-opus-4-20250514"},
	}

	return r
}

// RegisterProvider adds or replaces a provider's capabilities.
func (r *MediaRegistry) RegisterProvider(caps *ProviderCapabilities) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[caps.Provider] = caps
}

// GetProvider returns the capabilities for a given provider name.
func (r *MediaRegistry) GetProvider(name string) (*ProviderCapabilities, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	caps, ok := r.providers[name]
	return caps, ok
}

// FindProviders returns all providers that support the given media type and format.
func (r *MediaRegistry) FindProviders(mt MediaType, mimeType string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var result []string
	for name, caps := range r.providers {
		if caps.SupportsType(mt) && (mimeType == "" || caps.SupportsFormat(mimeType)) {
			result = append(result, name)
		}
	}
	return result
}

// Providers returns the names of all registered providers.
func (r *MediaRegistry) Providers() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.providers))
	for name := range r.providers {
		names = append(names, name)
	}
	return names
}

// ValidateForProvider checks whether a MediaObject is compatible with a provider.
func (r *MediaRegistry) ValidateForProvider(provider string, obj *MediaObject) error {
	r.mu.RLock()
	caps, ok := r.providers[provider]
	r.mu.RUnlock()

	if !ok {
		return fmt.Errorf("validate: unknown provider %q", provider)
	}
	if !caps.SupportsType(obj.Type) {
		return fmt.Errorf("validate: provider %q does not support media type %s", provider, obj.Type)
	}
	if obj.MimeType != "" && !caps.SupportsFormat(obj.MimeType) {
		return fmt.Errorf("validate: provider %q does not support format %s", provider, obj.MimeType)
	}
	if caps.MaxFileSize > 0 && obj.SizeBytes > caps.MaxFileSize {
		return fmt.Errorf("validate: file size %d exceeds provider %q limit of %d bytes", obj.SizeBytes, provider, caps.MaxFileSize)
	}
	return nil
}
