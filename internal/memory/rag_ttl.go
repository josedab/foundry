package memory

import (
	"context"
	"log/slog"
	"time"
)

// TTLConfig configures document time-to-live policies.
type TTLConfig struct {
	DefaultTTL time.Duration `yaml:"default_ttl" json:"default_ttl"`
	MaxTTL     time.Duration `yaml:"max_ttl" json:"max_ttl"`
}

// SetTTLConfig updates the TTL configuration.
func (r *RAGPipeline) SetTTLConfig(cfg TTLConfig) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ttlCfg = cfg
}

// CleanupExpired removes documents whose TTL has elapsed. Returns the count
// of successfully deleted documents. Failed deletions are logged and skipped.
func (r *RAGPipeline) CleanupExpired(ctx context.Context, providerName string) int {
	r.mu.Lock()
	now := time.Now()
	var expired []string
	for docID, expiry := range r.ttlExpiry {
		if now.After(expiry) {
			expired = append(expired, docID)
		}
	}
	r.mu.Unlock()

	count := 0
	for _, docID := range expired {
		if err := r.DeleteDocument(ctx, providerName, docID); err != nil {
			r.logger.Warn("failed to cleanup expired document",
				slog.String("doc_id", docID),
				slog.String("error", err.Error()))
			continue
		}
		count++
	}

	if count > 0 {
		r.logger.Info("cleaned up expired documents", slog.Int("count", count))
	}
	return count
}

// StartTTLEviction launches a background goroutine that periodically calls
// CleanupExpired at the given interval. The goroutine exits when ctx is cancelled.
// Default interval is 5 minutes if interval <= 0.
func (r *RAGPipeline) StartTTLEviction(ctx context.Context, providerName string, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.CleanupExpired(ctx, providerName)
			}
		}
	}()
}
