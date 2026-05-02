// Package secrets provides a credentials vault for securely storing and
// retrieving secrets (API keys, tokens, passwords) used by workflow steps.
//
// Secrets are encrypted at rest using AES-256-GCM and scoped by namespace
// to support multi-tenant isolation.
package secrets

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Secret represents a stored secret with metadata (value is always encrypted).
type Secret struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Namespace   string    `json:"namespace"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	ExpiresAt   time.Time `json:"expires_at,omitempty"`
	Version     int       `json:"version"`

	encryptedValue []byte // never serialized to JSON
}

// SecretMetadata is Secret without the encrypted value, safe for listing.
type SecretMetadata struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Namespace   string    `json:"namespace"`
	Description string    `json:"description,omitempty"`
	Version     int       `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	ExpiresAt   time.Time `json:"expires_at,omitempty"`
}

// Vault provides encrypted secret storage with namespace-scoped access control.
type Vault struct {
	mu       sync.RWMutex
	secrets  map[string]*Secret            // id → secret
	byKey    map[string]string             // namespace/name → id
	gcm      cipher.AEAD
	logger   *slog.Logger
	auditLog []AuditEntry
}

// AuditEntry records access to the vault.
type AuditEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Action    string    `json:"action"` // get, set, delete, list
	SecretID  string    `json:"secret_id,omitempty"`
	Namespace string    `json:"namespace"`
	Actor     string    `json:"actor,omitempty"`
}

// contextKey is an unexported type for context keys in this package.
type contextKey struct{}

// actorKey is the context key for the actor identity.
var actorKey = contextKey{}

// ContextWithActor returns a new context with the given actor identity.
func ContextWithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorKey, actor)
}

// actorFromContext extracts the actor identity from the context.
func actorFromContext(ctx context.Context) string {
	if actor, ok := ctx.Value(actorKey).(string); ok {
		return actor
	}
	return ""
}

// NewVault creates a vault encrypted with the given master key.
// The master key is hashed to derive a 256-bit AES key.
func NewVault(masterKey string, logger *slog.Logger) (*Vault, error) {
	if len(masterKey) < 32 {
		return nil, fmt.Errorf("master key must be at least 32 characters (use crypto/rand for generation)")
	}

	hash := sha256.Sum256([]byte(masterKey))
	block, err := aes.NewCipher(hash[:])
	if err != nil {
		return nil, fmt.Errorf("creating cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("creating GCM: %w", err)
	}

	return &Vault{
		secrets: make(map[string]*Secret),
		byKey:   make(map[string]string),
		gcm:     gcm,
		logger:  logger,
	}, nil
}

func (v *Vault) key(namespace, name string) string {
	return namespace + "/" + name
}

func (v *Vault) encrypt(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, v.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generating nonce: %w", err)
	}
	return v.gcm.Seal(nonce, nonce, plaintext, nil), nil
}

func (v *Vault) decrypt(ciphertext []byte) ([]byte, error) {
	nonceSize := v.gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, fmt.Errorf("ciphertext too short")
	}
	nonce, ct := ciphertext[:nonceSize], ciphertext[nonceSize:]
	return v.gcm.Open(nil, nonce, ct, nil)
}

// SetSecret stores or updates a secret.
func (v *Vault) SetSecret(ctx context.Context, namespace, name, value, description string, expiresAt time.Time) (*SecretMetadata, error) {
	if namespace == "" {
		return nil, fmt.Errorf("namespace is required")
	}
	if name == "" {
		return nil, fmt.Errorf("secret name is required")
	}
	if value == "" {
		return nil, fmt.Errorf("secret value is required")
	}

	encrypted, err := v.encrypt([]byte(value))
	if err != nil {
		return nil, fmt.Errorf("encrypting secret: %w", err)
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	k := v.key(namespace, name)
	now := time.Now().UTC()

	var s *Secret
	if existingID, ok := v.byKey[k]; ok {
		s = v.secrets[existingID]
		s.encryptedValue = encrypted
		s.Description = description
		s.ExpiresAt = expiresAt
		s.UpdatedAt = now
		s.Version++
	} else {
		s = &Secret{
			ID:             uuid.New().String(),
			Name:           name,
			Namespace:      namespace,
			Description:    description,
			encryptedValue: encrypted,
			CreatedAt:      now,
			UpdatedAt:      now,
			ExpiresAt:      expiresAt,
			Version:        1,
		}
		v.secrets[s.ID] = s
		v.byKey[k] = s.ID
	}

	v.audit("set", s.ID, namespace, actorFromContext(ctx))
	v.logger.Info("secret stored",
		slog.String("name", name),
		slog.String("namespace", namespace),
		slog.Int("version", s.Version))

	return v.toMetadata(s), nil
}

// GetSecret retrieves and decrypts a secret by namespace and name.
func (v *Vault) GetSecret(ctx context.Context, namespace, name string) (string, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	k := v.key(namespace, name)
	id, ok := v.byKey[k]
	if !ok {
		return "", fmt.Errorf("secret %q not found in namespace %q", name, namespace)
	}
	s := v.secrets[id]

	if !s.ExpiresAt.IsZero() && time.Now().After(s.ExpiresAt) {
		return "", fmt.Errorf("secret %q has expired", name)
	}

	plaintext, err := v.decrypt(s.encryptedValue)
	if err != nil {
		return "", fmt.Errorf("decrypting secret: %w", err)
	}

	v.audit("get", s.ID, namespace, actorFromContext(ctx))
	return string(plaintext), nil
}

// GetSecretBase64 retrieves a secret and returns it base64-encoded.
func (v *Vault) GetSecretBase64(ctx context.Context, namespace, name string) (string, error) {
	val, err := v.GetSecret(ctx, namespace, name)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString([]byte(val)), nil
}

// DeleteSecret removes a secret from the vault.
func (v *Vault) DeleteSecret(ctx context.Context, namespace, name string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	k := v.key(namespace, name)
	id, ok := v.byKey[k]
	if !ok {
		return fmt.Errorf("secret %q not found in namespace %q", name, namespace)
	}

	delete(v.secrets, id)
	delete(v.byKey, k)
	v.audit("delete", id, namespace, actorFromContext(ctx))
	return nil
}

// ListSecrets returns metadata for all secrets in a namespace.
func (v *Vault) ListSecrets(ctx context.Context, namespace string) []SecretMetadata {
	v.mu.RLock()
	defer v.mu.RUnlock()

	var result []SecretMetadata
	for _, s := range v.secrets {
		if s.Namespace == namespace {
			result = append(result, *v.toMetadata(s))
		}
	}
	v.audit("list", "", namespace, actorFromContext(ctx))
	return result
}

// RotateSecret replaces the secret value, incrementing the version.
func (v *Vault) RotateSecret(ctx context.Context, namespace, name, newValue string) (*SecretMetadata, error) {
	return v.SetSecret(ctx, namespace, name, newValue, "", time.Time{})
}

func (v *Vault) toMetadata(s *Secret) *SecretMetadata {
	return &SecretMetadata{
		ID:          s.ID,
		Name:        s.Name,
		Namespace:   s.Namespace,
		Description: s.Description,
		Version:     s.Version,
		CreatedAt:   s.CreatedAt,
		UpdatedAt:   s.UpdatedAt,
		ExpiresAt:   s.ExpiresAt,
	}
}

// maxAuditEntries limits the in-memory audit log to prevent unbounded growth.
const maxAuditEntries = 10000

func (v *Vault) audit(action, secretID, namespace, actor string) {
	if len(v.auditLog) >= maxAuditEntries {
		v.auditLog = v.auditLog[1:]
	}
	v.auditLog = append(v.auditLog, AuditEntry{
		Timestamp: time.Now().UTC(),
		Action:    action,
		SecretID:  secretID,
		Namespace: namespace,
		Actor:     actor,
	})
}

// AuditLog returns the vault access audit log.
func (v *Vault) AuditLog() []AuditEntry {
	v.mu.RLock()
	defer v.mu.RUnlock()
	result := make([]AuditEntry, len(v.auditLog))
	copy(result, v.auditLog)
	return result
}
