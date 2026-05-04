package multimodal

import (
	"io"
	"log/slog"
	"testing"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// --- MediaType Tests ---

func TestMediaType_Valid(t *testing.T) {
	tests := []struct {
		mt   MediaType
		want bool
	}{
		{MediaTypeImage, true},
		{MediaTypeAudio, true},
		{MediaTypeVideo, true},
		{MediaTypeDocument, true},
		{MediaTypeEmbedding, true},
		{MediaType("unknown"), false},
		{MediaType(""), false},
	}
	for _, tt := range tests {
		if got := tt.mt.Valid(); got != tt.want {
			t.Errorf("MediaType(%q).Valid() = %v, want %v", tt.mt, got, tt.want)
		}
	}
}

func TestMediaType_ToModality(t *testing.T) {
	tests := []struct {
		mt   MediaType
		want Modality
	}{
		{MediaTypeImage, ModalityVision},
		{MediaTypeAudio, ModalityAudio},
		{MediaTypeVideo, ModalityVideo},
		{MediaTypeDocument, ModalityText},
		{MediaTypeEmbedding, ModalityText},
		{MediaType("other"), ModalityText},
	}
	for _, tt := range tests {
		if got := tt.mt.ToModality(); got != tt.want {
			t.Errorf("MediaType(%q).ToModality() = %v, want %v", tt.mt, got, tt.want)
		}
	}
}

func TestAllMediaTypes(t *testing.T) {
	types := AllMediaTypes()
	if len(types) != 5 {
		t.Errorf("expected 5 media types, got %d", len(types))
	}
}

// --- DetectMediaType Tests ---

func TestDetectMediaType(t *testing.T) {
	tests := []struct {
		mime string
		want MediaType
	}{
		{"image/png", MediaTypeImage},
		{"image/jpeg", MediaTypeImage},
		{"Image/GIF", MediaTypeImage},
		{"audio/mp3", MediaTypeAudio},
		{"audio/wav", MediaTypeAudio},
		{"video/mp4", MediaTypeVideo},
		{"video/webm", MediaTypeVideo},
		{"application/pdf", MediaTypeDocument},
		{"text/plain", MediaTypeDocument},
		{"application/msword", MediaTypeDocument},
		{"application/vnd.openxmlformats-officedocument", MediaTypeDocument},
		{"application/octet-stream", MediaTypeDocument},
	}
	for _, tt := range tests {
		if got := DetectMediaType(tt.mime); got != tt.want {
			t.Errorf("DetectMediaType(%q) = %v, want %v", tt.mime, got, tt.want)
		}
	}
}

// --- MediaObject Tests ---

func TestMediaObject_ToMediaInput(t *testing.T) {
	obj := &MediaObject{
		Type:     MediaTypeImage,
		MimeType: "image/png",
		URL:      "https://example.com/img.png",
	}
	mi := obj.ToMediaInput()
	if mi.URL != obj.URL {
		t.Errorf("expected URL %q, got %q", obj.URL, mi.URL)
	}
	if mi.MimeType != obj.MimeType {
		t.Errorf("expected MimeType %q, got %q", obj.MimeType, mi.MimeType)
	}
}

// --- MediaValidator Tests ---

func TestMediaValidator_Validate_Valid(t *testing.T) {
	v := NewMediaValidator(discardLogger())
	obj := &MediaObject{
		Type:      MediaTypeImage,
		MimeType:  "image/png",
		SizeBytes: 1024,
		Width:     800,
		Height:    600,
	}
	if err := v.Validate(obj); err != nil {
		t.Errorf("expected valid, got error: %v", err)
	}
}

func TestMediaValidator_Validate_NilObject(t *testing.T) {
	v := NewMediaValidator(discardLogger())
	if err := v.Validate(nil); err == nil {
		t.Error("expected error for nil object")
	}
}

func TestMediaValidator_Validate_InvalidType(t *testing.T) {
	v := NewMediaValidator(discardLogger())
	obj := &MediaObject{
		Type:     MediaType("invalid"),
		MimeType: "image/png",
	}
	if err := v.Validate(obj); err == nil {
		t.Error("expected error for invalid type")
	}
}

func TestMediaValidator_Validate_MissingMime(t *testing.T) {
	v := NewMediaValidator(discardLogger())
	obj := &MediaObject{
		Type: MediaTypeImage,
	}
	if err := v.Validate(obj); err == nil {
		t.Error("expected error for missing mime type")
	}
}

func TestMediaValidator_Validate_UnsupportedFormat(t *testing.T) {
	v := NewMediaValidator(discardLogger())
	obj := &MediaObject{
		Type:     MediaTypeImage,
		MimeType: "image/bmp",
	}
	if err := v.Validate(obj); err == nil {
		t.Error("expected error for unsupported format")
	}
}

func TestMediaValidator_Validate_FileTooLarge(t *testing.T) {
	v := NewMediaValidator(discardLogger())
	obj := &MediaObject{
		Type:      MediaTypeImage,
		MimeType:  "image/png",
		SizeBytes: 100 * 1024 * 1024, // 100 MB
	}
	if err := v.Validate(obj); err == nil {
		t.Error("expected error for oversized file")
	}
}

func TestMediaValidator_Validate_DimensionsTooLarge(t *testing.T) {
	v := NewMediaValidator(discardLogger())
	obj := &MediaObject{
		Type:     MediaTypeImage,
		MimeType: "image/png",
		Width:    20000,
		Height:   100,
	}
	if err := v.Validate(obj); err == nil {
		t.Error("expected error for width exceeding max")
	}

	obj2 := &MediaObject{
		Type:     MediaTypeImage,
		MimeType: "image/png",
		Width:    100,
		Height:   20000,
	}
	if err := v.Validate(obj2); err == nil {
		t.Error("expected error for height exceeding max")
	}
}

func TestMediaValidator_Validate_DurationTooLong(t *testing.T) {
	v := NewMediaValidator(discardLogger())
	obj := &MediaObject{
		Type:      MediaTypeAudio,
		MimeType:  "audio/mp3",
		DurationS: 100000,
	}
	if err := v.Validate(obj); err == nil {
		t.Error("expected error for duration exceeding max")
	}
}

func TestMediaValidator_RegisterFormat(t *testing.T) {
	v := NewMediaValidator(discardLogger())
	v.RegisterFormat(FormatSpec{
		MimeType:         "image/tiff",
		Extension:        ".tiff",
		MaxFileSizeBytes: 50 * 1024 * 1024,
	})
	obj := &MediaObject{
		Type:      MediaTypeImage,
		MimeType:  "image/tiff",
		SizeBytes: 1024,
	}
	if err := v.Validate(obj); err != nil {
		t.Errorf("expected valid after registering tiff, got: %v", err)
	}
}

func TestMediaValidator_SupportedFormats(t *testing.T) {
	v := NewMediaValidator(discardLogger())
	formats := v.SupportedFormats()
	if len(formats) == 0 {
		t.Error("expected non-empty supported formats")
	}
}

// --- ValidationError Tests ---

func TestValidationError_Error(t *testing.T) {
	err := &ValidationError{Field: "size", Message: "too big"}
	if err.Error() != "size: too big" {
		t.Errorf("unexpected error string: %s", err.Error())
	}
}

// --- MediaTransformer Tests ---

func TestMediaTransformer_CanTransform(t *testing.T) {
	tr := NewMediaTransformer(discardLogger())

	if !tr.CanTransform("image/png", "image/jpeg") {
		t.Error("expected png->jpeg conversion to be supported")
	}
	if tr.CanTransform("image/png", "video/mp4") {
		t.Error("expected png->mp4 conversion to not be supported")
	}
	if tr.CanTransform("application/pdf", "image/png") {
		t.Error("expected pdf->png conversion to not be supported")
	}
}

func TestMediaTransformer_RegisterRule(t *testing.T) {
	tr := NewMediaTransformer(discardLogger())
	tr.RegisterRule("application/pdf", "image/png")
	if !tr.CanTransform("application/pdf", "image/png") {
		t.Error("expected registered rule to work")
	}
}

func TestMediaTransformer_Transform_Resize(t *testing.T) {
	tr := NewMediaTransformer(discardLogger())
	obj := &MediaObject{
		Type:     MediaTypeImage,
		MimeType: "image/png",
		Width:    2000,
		Height:   1500,
	}
	result, err := tr.Transform(obj, TransformRequest{
		Op:     TransformResize,
		Width:  1024,
		Height: 768,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Width != 1024 || result.Height != 768 {
		t.Errorf("expected 1024x768, got %dx%d", result.Width, result.Height)
	}
}

func TestMediaTransformer_Transform_Resize_InvalidType(t *testing.T) {
	tr := NewMediaTransformer(discardLogger())
	obj := &MediaObject{Type: MediaTypeAudio, MimeType: "audio/mp3"}
	_, err := tr.Transform(obj, TransformRequest{Op: TransformResize, Width: 100, Height: 100})
	if err == nil {
		t.Error("expected error for resizing audio")
	}
}

func TestMediaTransformer_Transform_Resize_InvalidDims(t *testing.T) {
	tr := NewMediaTransformer(discardLogger())
	obj := &MediaObject{Type: MediaTypeImage, MimeType: "image/png"}
	_, err := tr.Transform(obj, TransformRequest{Op: TransformResize, Width: 0, Height: 100})
	if err == nil {
		t.Error("expected error for zero width")
	}
}

func TestMediaTransformer_Transform_Transcode(t *testing.T) {
	tr := NewMediaTransformer(discardLogger())
	obj := &MediaObject{
		Type:     MediaTypeImage,
		MimeType: "image/png",
	}
	result, err := tr.Transform(obj, TransformRequest{
		Op:         TransformTranscode,
		TargetMime: "image/jpeg",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.MimeType != "image/jpeg" {
		t.Errorf("expected image/jpeg, got %s", result.MimeType)
	}
}

func TestMediaTransformer_Transform_Convert(t *testing.T) {
	tr := NewMediaTransformer(discardLogger())
	obj := &MediaObject{
		Type:     MediaTypeAudio,
		MimeType: "audio/wav",
	}
	result, err := tr.Transform(obj, TransformRequest{
		Op:         TransformConvert,
		TargetMime: "audio/mp3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.MimeType != "audio/mp3" {
		t.Errorf("expected audio/mp3, got %s", result.MimeType)
	}
}

func TestMediaTransformer_Transform_UnsupportedConversion(t *testing.T) {
	tr := NewMediaTransformer(discardLogger())
	obj := &MediaObject{Type: MediaTypeImage, MimeType: "image/png"}
	_, err := tr.Transform(obj, TransformRequest{Op: TransformTranscode, TargetMime: "video/mp4"})
	if err == nil {
		t.Error("expected error for unsupported conversion")
	}
}

func TestMediaTransformer_Transform_MissingTargetMime(t *testing.T) {
	tr := NewMediaTransformer(discardLogger())
	obj := &MediaObject{Type: MediaTypeImage, MimeType: "image/png"}
	_, err := tr.Transform(obj, TransformRequest{Op: TransformTranscode})
	if err == nil {
		t.Error("expected error for missing target mime")
	}
}

func TestMediaTransformer_Transform_NilObject(t *testing.T) {
	tr := NewMediaTransformer(discardLogger())
	_, err := tr.Transform(nil, TransformRequest{Op: TransformResize})
	if err == nil {
		t.Error("expected error for nil object")
	}
}

func TestMediaTransformer_Transform_UnknownOp(t *testing.T) {
	tr := NewMediaTransformer(discardLogger())
	obj := &MediaObject{Type: MediaTypeImage, MimeType: "image/png"}
	_, err := tr.Transform(obj, TransformRequest{Op: TransformOp("blur")})
	if err == nil {
		t.Error("expected error for unknown operation")
	}
}

// --- ProviderCapabilities Tests ---

func TestProviderCapabilities_SupportsType(t *testing.T) {
	caps := &ProviderCapabilities{
		SupportedTypes: []MediaType{MediaTypeImage, MediaTypeAudio},
	}
	if !caps.SupportsType(MediaTypeImage) {
		t.Error("expected image support")
	}
	if caps.SupportsType(MediaTypeVideo) {
		t.Error("expected no video support")
	}
}

func TestProviderCapabilities_SupportsFormat(t *testing.T) {
	caps := &ProviderCapabilities{
		Formats: []string{"image/png", "image/jpeg"},
	}
	if !caps.SupportsFormat("image/png") {
		t.Error("expected png support")
	}
	if caps.SupportsFormat("video/mp4") {
		t.Error("expected no mp4 support")
	}
}

// --- MediaRegistry Tests ---

func TestMediaRegistry_GetProvider(t *testing.T) {
	r := NewMediaRegistry(discardLogger())
	caps, ok := r.GetProvider("openai")
	if !ok {
		t.Fatal("expected openai provider")
	}
	if caps.Provider != "openai" {
		t.Errorf("expected openai, got %s", caps.Provider)
	}
}

func TestMediaRegistry_GetProvider_NotFound(t *testing.T) {
	r := NewMediaRegistry(discardLogger())
	_, ok := r.GetProvider("nonexistent")
	if ok {
		t.Error("expected provider not found")
	}
}

func TestMediaRegistry_RegisterProvider(t *testing.T) {
	r := NewMediaRegistry(discardLogger())
	r.RegisterProvider(&ProviderCapabilities{
		Provider:       "custom",
		SupportedTypes: []MediaType{MediaTypeImage},
		Formats:        []string{"image/png"},
	})
	caps, ok := r.GetProvider("custom")
	if !ok {
		t.Fatal("expected custom provider")
	}
	if !caps.SupportsType(MediaTypeImage) {
		t.Error("expected image support for custom provider")
	}
}

func TestMediaRegistry_FindProviders(t *testing.T) {
	r := NewMediaRegistry(discardLogger())
	providers := r.FindProviders(MediaTypeImage, "image/png")
	if len(providers) == 0 {
		t.Error("expected at least one provider for image/png")
	}

	providers = r.FindProviders(MediaTypeVideo, "video/mp4")
	found := false
	for _, p := range providers {
		if p == "google" {
			found = true
		}
	}
	if !found {
		t.Error("expected google for video/mp4")
	}
}

func TestMediaRegistry_FindProviders_EmptyMime(t *testing.T) {
	r := NewMediaRegistry(discardLogger())
	providers := r.FindProviders(MediaTypeImage, "")
	if len(providers) == 0 {
		t.Error("expected providers for image type with empty mime filter")
	}
}

func TestMediaRegistry_Providers(t *testing.T) {
	r := NewMediaRegistry(discardLogger())
	names := r.Providers()
	if len(names) != 3 {
		t.Errorf("expected 3 built-in providers, got %d", len(names))
	}
}

func TestMediaRegistry_ValidateForProvider_Valid(t *testing.T) {
	r := NewMediaRegistry(discardLogger())
	obj := &MediaObject{
		Type:      MediaTypeImage,
		MimeType:  "image/png",
		SizeBytes: 1024,
	}
	if err := r.ValidateForProvider("openai", obj); err != nil {
		t.Errorf("expected valid, got: %v", err)
	}
}

func TestMediaRegistry_ValidateForProvider_UnknownProvider(t *testing.T) {
	r := NewMediaRegistry(discardLogger())
	obj := &MediaObject{Type: MediaTypeImage, MimeType: "image/png"}
	if err := r.ValidateForProvider("nonexistent", obj); err == nil {
		t.Error("expected error for unknown provider")
	}
}

func TestMediaRegistry_ValidateForProvider_UnsupportedType(t *testing.T) {
	r := NewMediaRegistry(discardLogger())
	obj := &MediaObject{Type: MediaTypeVideo, MimeType: "video/mp4"}
	if err := r.ValidateForProvider("openai", obj); err == nil {
		t.Error("expected error for unsupported type")
	}
}

func TestMediaRegistry_ValidateForProvider_UnsupportedFormat(t *testing.T) {
	r := NewMediaRegistry(discardLogger())
	obj := &MediaObject{Type: MediaTypeImage, MimeType: "image/tiff"}
	if err := r.ValidateForProvider("openai", obj); err == nil {
		t.Error("expected error for unsupported format")
	}
}

func TestMediaRegistry_ValidateForProvider_FileTooLarge(t *testing.T) {
	r := NewMediaRegistry(discardLogger())
	obj := &MediaObject{
		Type:      MediaTypeImage,
		MimeType:  "image/png",
		SizeBytes: 500 * 1024 * 1024,
	}
	if err := r.ValidateForProvider("openai", obj); err == nil {
		t.Error("expected error for file too large")
	}
}
