package identity

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

// APIKey represents a scoped API key with expiration.
type APIKey struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	KeyHash    string     `json:"-"` // SHA-256 hash of the key
	KeyPrefix  string     `json:"key_prefix"` // first 8 chars for identification
	UserID     string     `json:"user_id"`
	Scopes     []APIScope `json:"scopes"`
	Namespaces []string   `json:"namespaces,omitempty"` // empty = all namespaces
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	Active     bool       `json:"active"`
	CreatedAt  time.Time  `json:"created_at"`
}

// APIScope defines what an API key can do.
type APIScope struct {
	Resource string   `json:"resource"`
	Actions  []string `json:"actions"`
}

// CreateAPIKey creates a new scoped API key.
func (m *Manager) CreateAPIKey(userID, name string, scopes []APIScope, namespaces []string, ttl time.Duration) (*APIKey, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.users[userID]; !ok {
		return nil, "", fmt.Errorf("user %q not found", userID)
	}

	rawKey := generateAPIKey()
	keyHash := hashKey(rawKey)

	now := time.Now().UTC()
	key := &APIKey{
		ID:         uuid.New().String(),
		Name:       name,
		KeyHash:    keyHash,
		KeyPrefix:  rawKey[:8],
		UserID:     userID,
		Scopes:     scopes,
		Namespaces: namespaces,
		Active:     true,
		CreatedAt:  now,
	}

	if ttl > 0 {
		exp := now.Add(ttl)
		key.ExpiresAt = &exp
	}

	m.apiKeys[key.ID] = key
	m.apiKeysByHash[keyHash] = key.ID

	m.logger.Info("API key created",
		slog.String("key_id", key.ID),
		slog.String("user_id", userID),
		slog.String("prefix", key.KeyPrefix))

	return key, rawKey, nil
}

// ValidateAPIKey validates an API key and returns the associated user.
func (m *Manager) ValidateAPIKey(rawKey string) (*User, *APIKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	keyHash := hashKey(rawKey)
	keyID, ok := m.apiKeysByHash[keyHash]
	if !ok {
		return nil, nil, fmt.Errorf("invalid API key")
	}

	key := m.apiKeys[keyID]
	if !key.Active {
		return nil, nil, fmt.Errorf("API key is disabled")
	}
	if key.ExpiresAt != nil && time.Now().After(*key.ExpiresAt) {
		return nil, nil, fmt.Errorf("API key has expired")
	}

	user, ok := m.users[key.UserID]
	if !ok || !user.Active {
		return nil, nil, fmt.Errorf("associated user not found or inactive")
	}

	now := time.Now().UTC()
	key.LastUsedAt = &now
	return user, key, nil
}

// RotateAPIKey rotates an API key, disabling the old one and creating a new one.
func (m *Manager) RotateAPIKey(keyID string) (*APIKey, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	oldKey, ok := m.apiKeys[keyID]
	if !ok {
		return nil, "", fmt.Errorf("API key %q not found", keyID)
	}

	// Disable old key
	oldKey.Active = false
	delete(m.apiKeysByHash, oldKey.KeyHash)

	// Create new key with same scopes
	rawKey := generateAPIKey()
	keyHash := hashKey(rawKey)
	now := time.Now().UTC()

	newKey := &APIKey{
		ID:         uuid.New().String(),
		Name:       oldKey.Name,
		KeyHash:    keyHash,
		KeyPrefix:  rawKey[:8],
		UserID:     oldKey.UserID,
		Scopes:     oldKey.Scopes,
		Namespaces: oldKey.Namespaces,
		Active:     true,
		CreatedAt:  now,
		ExpiresAt:  oldKey.ExpiresAt,
	}

	m.apiKeys[newKey.ID] = newKey
	m.apiKeysByHash[keyHash] = newKey.ID

	m.logger.Info("API key rotated",
		slog.String("old_key_id", keyID),
		slog.String("new_key_id", newKey.ID))

	return newKey, rawKey, nil
}

// RevokeAPIKey disables an API key.
func (m *Manager) RevokeAPIKey(keyID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	key, ok := m.apiKeys[keyID]
	if !ok {
		return fmt.Errorf("API key %q not found", keyID)
	}
	key.Active = false
	delete(m.apiKeysByHash, key.KeyHash)
	return nil
}

// ListAPIKeys returns all API keys for a user (without exposing the key value).
func (m *Manager) ListAPIKeys(userID string) []*APIKey {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var result []*APIKey
	for _, key := range m.apiKeys {
		if key.UserID == userID {
			result = append(result, key)
		}
	}
	return result
}

// AuthorizeAPIKey checks if an API key has permission for a specific action.
func AuthorizeAPIKey(key *APIKey, resource, action, namespace string) bool {
	if !key.Active {
		return false
	}
	if key.ExpiresAt != nil && time.Now().After(*key.ExpiresAt) {
		return false
	}

	// Check namespace restriction
	if len(key.Namespaces) > 0 {
		found := false
		for _, ns := range key.Namespaces {
			if ns == namespace || ns == "*" {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}

	// Check scopes
	for _, scope := range key.Scopes {
		if scope.Resource == resource || scope.Resource == "*" {
			for _, a := range scope.Actions {
				if a == action || a == "*" {
					return true
				}
			}
		}
	}

	return false
}

func hashKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}
