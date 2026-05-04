package cloud

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// APIKeyManager manages API key issuance and rotation.
type APIKeyManager struct {
	mu     sync.RWMutex
	keys   map[string]*APIKeyEntry // key hash → entry
	logger *slog.Logger
}

// APIKeyEntry tracks an issued API key.
type APIKeyEntry struct {
	ID        string     `json:"id"`
	TenantID  string     `json:"tenant_id"`
	Name      string     `json:"name"`
	KeyHash   string     `json:"key_hash"`
	Prefix    string     `json:"prefix"` // first 8 chars for identification
	Scopes    []string   `json:"scopes"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	LastUsed  time.Time  `json:"last_used"`
	Active    bool       `json:"active"`
}

// NewAPIKeyManager creates a new API key manager.
func NewAPIKeyManager(logger *slog.Logger) *APIKeyManager {
	return &APIKeyManager{
		keys:   make(map[string]*APIKeyEntry),
		logger: logger,
	}
}

// IssueKey creates a new API key for a tenant.
func (km *APIKeyManager) IssueKey(_ context.Context, tenantID, name string, scopes []string, expiresAt *time.Time) (string, *APIKeyEntry, error) {
	if tenantID == "" {
		return "", nil, fmt.Errorf("tenant_id is required")
	}
	if name == "" {
		return "", nil, fmt.Errorf("key name is required")
	}

	token, err := generateSecureToken()
	if err != nil {
		return "", nil, fmt.Errorf("issuing API key: %w", err)
	}
	rawKey := "fnd_" + token
	hash := sha256.Sum256([]byte(rawKey))
	keyHash := hex.EncodeToString(hash[:])

	entry := &APIKeyEntry{
		ID:        uuid.New().String(),
		TenantID:  tenantID,
		Name:      name,
		KeyHash:   keyHash,
		Prefix:    rawKey[:12],
		Scopes:    scopes,
		ExpiresAt: expiresAt,
		CreatedAt: time.Now().UTC(),
		Active:    true,
	}

	km.mu.Lock()
	km.keys[keyHash] = entry
	km.mu.Unlock()

	return rawKey, entry, nil
}

// ValidateKey validates an API key and returns its entry.
func (km *APIKeyManager) ValidateKey(_ context.Context, rawKey string) (*APIKeyEntry, error) {
	hash := sha256.Sum256([]byte(rawKey))
	keyHash := hex.EncodeToString(hash[:])

	km.mu.Lock()
	defer km.mu.Unlock()

	entry, ok := km.keys[keyHash]
	if !ok {
		return nil, fmt.Errorf("invalid API key")
	}
	if !entry.Active {
		return nil, fmt.Errorf("API key is revoked")
	}
	if entry.ExpiresAt != nil && time.Now().After(*entry.ExpiresAt) {
		return nil, fmt.Errorf("API key has expired")
	}

	entry.LastUsed = time.Now().UTC()
	return entry, nil
}

// RevokeKey deactivates an API key.
func (km *APIKeyManager) RevokeKey(_ context.Context, keyID string) error {
	km.mu.Lock()
	defer km.mu.Unlock()

	for _, entry := range km.keys {
		if entry.ID == keyID {
			entry.Active = false
			return nil
		}
	}
	return fmt.Errorf("key %s not found", keyID)
}

// ListKeys returns all keys for a tenant (without sensitive data).
func (km *APIKeyManager) ListKeys(_ context.Context, tenantID string) []*APIKeyEntry {
	km.mu.RLock()
	defer km.mu.RUnlock()

	var result []*APIKeyEntry
	for _, entry := range km.keys {
		if entry.TenantID == tenantID {
			result = append(result, entry)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result
}
