// Package template provides variable resolution for step configs and
// secrets management for sensitive configuration values.
package template

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync"
)

// variablePattern matches {input.field} and {step_id.output.field} expressions.
var variablePattern = regexp.MustCompile(`\{([a-zA-Z0-9_]+(?:\.[a-zA-Z0-9_]+)*)\}`)

// Resolver resolves template variables in step configurations.
type Resolver struct {
	secrets SecretsManager
	logger  *slog.Logger
}

// NewResolver creates a new template resolver.
func NewResolver(secrets SecretsManager, logger *slog.Logger) *Resolver {
	return &Resolver{
		secrets: secrets,
		logger:  logger,
	}
}

// Context holds the data available for variable resolution.
type Context struct {
	Input       map[string]interface{}            // execution input
	StepOutputs map[string]map[string]interface{} // stepID → output fields
}

// Resolve processes a step config map and resolves all template variables.
func (r *Resolver) Resolve(config map[string]interface{}, ctx *Context) (map[string]interface{}, error) {
	result := make(map[string]interface{}, len(config))
	for k, v := range config {
		resolved, err := r.resolveValue(v, ctx)
		if err != nil {
			return nil, fmt.Errorf("resolving %s: %w", k, err)
		}
		result[k] = resolved
	}
	return result, nil
}

func (r *Resolver) resolveValue(v interface{}, ctx *Context) (interface{}, error) {
	switch val := v.(type) {
	case string:
		return r.resolveString(val, ctx)
	case map[string]interface{}:
		result := make(map[string]interface{}, len(val))
		for k, vv := range val {
			resolved, err := r.resolveValue(vv, ctx)
			if err != nil {
				return nil, err
			}
			result[k] = resolved
		}
		return result, nil
	case []interface{}:
		result := make([]interface{}, len(val))
		for i, vv := range val {
			resolved, err := r.resolveValue(vv, ctx)
			if err != nil {
				return nil, err
			}
			result[i] = resolved
		}
		return result, nil
	default:
		return v, nil
	}
}

func (r *Resolver) resolveString(s string, ctx *Context) (interface{}, error) {
	// Check for secret references: {secret.NAME}
	if strings.HasPrefix(s, "{secret.") && strings.HasSuffix(s, "}") {
		secretName := strings.TrimPrefix(strings.TrimSuffix(s, "}"), "{secret.")
		val, err := r.secrets.Get(secretName)
		if err != nil {
			return nil, fmt.Errorf("secret %s: %w", secretName, err)
		}
		return val, nil
	}

	// If the entire string is a single variable reference, return the typed value
	if variablePattern.MatchString(s) && variablePattern.FindString(s) == s {
		path := strings.TrimPrefix(strings.TrimSuffix(s, "}"), "{")
		val, err := r.lookupPath(path, ctx)
		if err != nil {
			return s, nil // Return unresolved if not found
		}
		return val, nil
	}

	// String interpolation: replace all occurrences
	result := variablePattern.ReplaceAllStringFunc(s, func(match string) string {
		path := strings.TrimPrefix(strings.TrimSuffix(match, "}"), "{")
		val, err := r.lookupPath(path, ctx)
		if err != nil {
			return match // Keep unresolved
		}
		return fmt.Sprintf("%v", val)
	})
	return result, nil
}

func (r *Resolver) lookupPath(path string, ctx *Context) (interface{}, error) {
	parts := strings.Split(path, ".")

	// {input.field} or {input.field.subfield}
	if parts[0] == "input" && ctx.Input != nil {
		return r.walkMap(ctx.Input, parts[1:])
	}

	// {step_id.output.field}
	if len(parts) >= 3 && parts[1] == "output" {
		stepID := parts[0]
		if outputs, ok := ctx.StepOutputs[stepID]; ok {
			return r.walkMap(outputs, parts[2:])
		}
		return nil, fmt.Errorf("step %s output not found", stepID)
	}

	return nil, fmt.Errorf("unresolvable path: %s", path)
}

func (r *Resolver) walkMap(m map[string]interface{}, keys []string) (interface{}, error) {
	if len(keys) == 0 {
		return m, nil
	}
	val, ok := m[keys[0]]
	if !ok {
		return nil, fmt.Errorf("key %s not found", keys[0])
	}
	if len(keys) == 1 {
		return val, nil
	}
	nested, ok := val.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("key %s is not an object", keys[0])
	}
	return r.walkMap(nested, keys[1:])
}

// ResolveInput resolves template variables in a JSON input payload.
func (r *Resolver) ResolveInput(input []byte, ctx *Context) ([]byte, error) {
	if len(input) == 0 {
		return input, nil
	}
	var data map[string]interface{}
	if err := json.Unmarshal(input, &data); err != nil {
		return input, nil // Not JSON, return as-is
	}
	resolved, err := r.Resolve(data, ctx)
	if err != nil {
		return nil, err
	}
	return json.Marshal(resolved)
}

// --- Secrets Management ---

// SecretsManager defines the interface for secrets retrieval.
type SecretsManager interface {
	Get(name string) (string, error)
	Set(name, value string) error
	List() []string
}

// EnvSecretsManager reads secrets from FOUNDRY_SECRET_* environment variables.
type EnvSecretsManager struct {
	prefix string
	mu     sync.RWMutex
	cache  map[string]string
}

// NewEnvSecretsManager creates a secrets manager that reads from env vars.
func NewEnvSecretsManager() *EnvSecretsManager {
	return &EnvSecretsManager{
		prefix: "FOUNDRY_SECRET_",
		cache:  make(map[string]string),
	}
}

func (m *EnvSecretsManager) Get(name string) (string, error) {
	m.mu.RLock()
	if v, ok := m.cache[name]; ok {
		m.mu.RUnlock()
		return v, nil
	}
	m.mu.RUnlock()

	envKey := m.prefix + strings.ToUpper(name)
	val := os.Getenv(envKey)
	if val == "" {
		return "", fmt.Errorf("secret %s not found (env: %s)", name, envKey)
	}

	m.mu.Lock()
	m.cache[name] = val
	m.mu.Unlock()
	return val, nil
}

func (m *EnvSecretsManager) Set(name, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cache[name] = value
	return nil
}

func (m *EnvSecretsManager) List() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var names []string
	for _, env := range os.Environ() {
		if strings.HasPrefix(env, m.prefix) {
			parts := strings.SplitN(env, "=", 2)
			name := strings.TrimPrefix(parts[0], m.prefix)
			names = append(names, strings.ToLower(name))
		}
	}
	for name := range m.cache {
		found := false
		for _, n := range names {
			if n == name {
				found = true
				break
			}
		}
		if !found {
			names = append(names, name)
		}
	}
	return names
}

// VaultSecretsManager provides optional HashiCorp Vault integration.
type VaultSecretsManager struct {
	address string
	token   string
	path    string
	client  *vaultHTTPClient
	mu      sync.RWMutex
	cache   map[string]string
}

type vaultHTTPClient struct {
	address string
	token   string
}

// NewVaultSecretsManager creates a Vault-backed secrets manager.
func NewVaultSecretsManager(address, token, path string) *VaultSecretsManager {
	return &VaultSecretsManager{
		address: address,
		token:   token,
		path:    path,
		client:  &vaultHTTPClient{address: address, token: token},
		cache:   make(map[string]string),
	}
}

func (m *VaultSecretsManager) Get(name string) (string, error) {
	m.mu.RLock()
	if v, ok := m.cache[name]; ok {
		m.mu.RUnlock()
		return v, nil
	}
	m.mu.RUnlock()

	// In a full implementation, this would make an HTTP call to Vault.
	// For now, fall back to environment variables as a placeholder.
	envKey := "FOUNDRY_SECRET_" + strings.ToUpper(name)
	val := os.Getenv(envKey)
	if val == "" {
		return "", fmt.Errorf("secret %s not found in Vault at %s/%s", name, m.path, name)
	}

	m.mu.Lock()
	m.cache[name] = val
	m.mu.Unlock()
	return val, nil
}

func (m *VaultSecretsManager) Set(name, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cache[name] = value
	return nil
}

func (m *VaultSecretsManager) List() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	names := make([]string, 0, len(m.cache))
	for name := range m.cache {
		names = append(names, name)
	}
	return names
}

// NewSecretsManagerFromConfig creates the appropriate secrets manager based on configuration.
func NewSecretsManagerFromConfig() SecretsManager {
	vaultAddr := os.Getenv("VAULT_ADDR")
	vaultToken := os.Getenv("VAULT_TOKEN")
	if vaultAddr != "" && vaultToken != "" {
		path := os.Getenv("VAULT_SECRET_PATH")
		if path == "" {
			path = "secret/data/foundry"
		}
		return NewVaultSecretsManager(vaultAddr, vaultToken, path)
	}
	return NewEnvSecretsManager()
}
