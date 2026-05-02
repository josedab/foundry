package template

import (
	"log/slog"
	"os"
	"testing"
)

func newTestResolver(sm SecretsManager) *Resolver {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	return NewResolver(sm, logger)
}

func TestResolve_InputField(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{
		Input: map[string]interface{}{"name": "Alice", "age": 30},
	}

	config := map[string]interface{}{
		"greeting": "{input.name}",
	}
	result, err := r.Resolve(config, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["greeting"] != "Alice" {
		t.Errorf("expected Alice, got %v", result["greeting"])
	}
}

func TestResolve_StepOutputField(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{
		StepOutputs: map[string]map[string]interface{}{
			"classify": {"label": "positive", "score": 0.95},
		},
	}

	config := map[string]interface{}{
		"label": "{classify.output.label}",
	}
	result, err := r.Resolve(config, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["label"] != "positive" {
		t.Errorf("expected positive, got %v", result["label"])
	}
}

func TestResolve_SecretPattern(t *testing.T) {
	t.Setenv("FOUNDRY_SECRET_API_KEY", "secret-123")
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{}

	config := map[string]interface{}{
		"token": "{secret.API_KEY}",
	}
	result, err := r.Resolve(config, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["token"] != "secret-123" {
		t.Errorf("expected secret-123, got %v", result["token"])
	}
}

func TestResolve_TypePreservation(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{
		Input: map[string]interface{}{
			"count":  42,
			"active": true,
			"meta":   map[string]interface{}{"key": "val"},
		},
	}

	config := map[string]interface{}{
		"count":  "{input.count}",
		"active": "{input.active}",
		"meta":   "{input.meta}",
	}
	result, err := r.Resolve(config, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["count"] != 42 {
		t.Errorf("expected int 42, got %v (%T)", result["count"], result["count"])
	}
	if result["active"] != true {
		t.Errorf("expected bool true, got %v (%T)", result["active"], result["active"])
	}
	m, ok := result["meta"].(map[string]interface{})
	if !ok || m["key"] != "val" {
		t.Errorf("expected map with key=val, got %v", result["meta"])
	}
}

func TestResolve_StringInterpolation(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{
		Input: map[string]interface{}{"name": "Bob", "age": 25},
	}

	config := map[string]interface{}{
		"msg": "Hello {input.name}, you are {input.age} years old",
	}
	result, err := r.Resolve(config, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "Hello Bob, you are 25 years old"
	if result["msg"] != expected {
		t.Errorf("expected %q, got %q", expected, result["msg"])
	}
}

func TestResolve_NestedMapTraversal(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{
		Input: map[string]interface{}{
			"config": map[string]interface{}{
				"db": map[string]interface{}{
					"host": "localhost",
				},
			},
		},
	}

	config := map[string]interface{}{
		"host": "{input.config.db.host}",
	}
	result, err := r.Resolve(config, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["host"] != "localhost" {
		t.Errorf("expected localhost, got %v", result["host"])
	}
}

func TestResolve_UnresolvedVariableFallback(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{Input: map[string]interface{}{}}

	config := map[string]interface{}{
		"val": "{input.nonexistent}",
	}
	result, err := r.Resolve(config, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should return the original unresolved string
	if result["val"] != "{input.nonexistent}" {
		t.Errorf("expected unresolved string, got %v", result["val"])
	}
}

func TestResolve_ArrayValues(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{
		Input: map[string]interface{}{"item": "hello"},
	}

	config := map[string]interface{}{
		"list": []interface{}{"{input.item}", "static"},
	}
	result, err := r.Resolve(config, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	list, ok := result["list"].([]interface{})
	if !ok || len(list) != 2 {
		t.Fatalf("expected list of 2, got %v", result["list"])
	}
	if list[0] != "hello" {
		t.Errorf("expected hello, got %v", list[0])
	}
}

func TestResolve_NestedConfig(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{
		Input: map[string]interface{}{"host": "db.example.com"},
	}

	config := map[string]interface{}{
		"database": map[string]interface{}{
			"url": "{input.host}",
		},
	}
	result, err := r.Resolve(config, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	db, ok := result["database"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected map, got %T", result["database"])
	}
	if db["url"] != "db.example.com" {
		t.Errorf("expected db.example.com, got %v", db["url"])
	}
}

func TestResolve_NonStringPassthrough(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{}

	config := map[string]interface{}{
		"count": 99,
		"ratio": 3.14,
		"flag":  false,
	}
	result, err := r.Resolve(config, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result["count"] != 99 {
		t.Errorf("expected 99, got %v", result["count"])
	}
}

func TestResolveInput_ValidJSON(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{
		Input: map[string]interface{}{"name": "test"},
	}

	input := []byte(`{"greeting": "{input.name}"}`)
	result, err := r.ResolveInput(input, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(result) == "" {
		t.Error("expected non-empty result")
	}
}

func TestResolveInput_NonJSON(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{}

	input := []byte("not json at all")
	result, err := r.ResolveInput(input, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(result) != "not json at all" {
		t.Errorf("expected original input, got %s", result)
	}
}

func TestResolveInput_Empty(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{}

	result, err := r.ResolveInput(nil, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != nil {
		t.Errorf("expected nil for empty input, got %s", result)
	}
}

func TestEnvSecretsManager_GetWithCaching(t *testing.T) {
	t.Setenv("FOUNDRY_SECRET_DB_PASS", "mypassword")
	sm := NewEnvSecretsManager()

	// First call reads from env
	val, err := sm.Get("DB_PASS")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != "mypassword" {
		t.Errorf("expected mypassword, got %s", val)
	}

	// Second call should use cache
	val2, err := sm.Get("DB_PASS")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val2 != "mypassword" {
		t.Errorf("expected cached mypassword, got %s", val2)
	}
}

func TestEnvSecretsManager_GetNotFound(t *testing.T) {
	sm := NewEnvSecretsManager()
	_, err := sm.Get("NONEXISTENT_SECRET_XYZ")
	if err == nil {
		t.Error("expected error for missing secret")
	}
}

func TestEnvSecretsManager_SetAndGet(t *testing.T) {
	sm := NewEnvSecretsManager()
	if err := sm.Set("custom", "value123"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	val, err := sm.Get("custom")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != "value123" {
		t.Errorf("expected value123, got %s", val)
	}
}

func TestEnvSecretsManager_List(t *testing.T) {
	sm := NewEnvSecretsManager()
	_ = sm.Set("test_key", "val")
	names := sm.List()
	found := false
	for _, n := range names {
		if n == "test_key" {
			found = true
		}
	}
	if !found {
		t.Error("expected test_key in list")
	}
}

func TestVaultSecretsManager_GetPlaceholderError(t *testing.T) {
	vm := NewVaultSecretsManager("http://vault:8200", "token", "secret/data/app")
	_, err := vm.Get("NONEXISTENT_XYZ_ABC")
	if err == nil {
		t.Error("expected error from vault placeholder")
	}
}

func TestVaultSecretsManager_SetAndGet(t *testing.T) {
	vm := NewVaultSecretsManager("http://vault:8200", "token", "secret/data/app")
	if err := vm.Set("cached_key", "cached_val"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	val, err := vm.Get("cached_key")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != "cached_val" {
		t.Errorf("expected cached_val, got %s", val)
	}
}

func TestVaultSecretsManager_List(t *testing.T) {
	vm := NewVaultSecretsManager("http://vault:8200", "token", "secret/data/app")
	_ = vm.Set("k1", "v1")
	_ = vm.Set("k2", "v2")
	names := vm.List()
	if len(names) != 2 {
		t.Errorf("expected 2 names, got %d", len(names))
	}
}

func TestNewSecretsManagerFromConfig_Env(t *testing.T) {
	t.Setenv("VAULT_ADDR", "")
	t.Setenv("VAULT_TOKEN", "")
	sm := NewSecretsManagerFromConfig()
	if _, ok := sm.(*EnvSecretsManager); !ok {
		t.Errorf("expected EnvSecretsManager, got %T", sm)
	}
}

func TestNewSecretsManagerFromConfig_Vault(t *testing.T) {
	t.Setenv("VAULT_ADDR", "http://vault:8200")
	t.Setenv("VAULT_TOKEN", "mytoken")
	t.Setenv("VAULT_SECRET_PATH", "")
	sm := NewSecretsManagerFromConfig()
	if _, ok := sm.(*VaultSecretsManager); !ok {
		t.Errorf("expected VaultSecretsManager, got %T", sm)
	}
}

func TestNewSecretsManagerFromConfig_VaultCustomPath(t *testing.T) {
	t.Setenv("VAULT_ADDR", "http://vault:8200")
	t.Setenv("VAULT_TOKEN", "mytoken")
	t.Setenv("VAULT_SECRET_PATH", "secret/data/custom")
	sm := NewSecretsManagerFromConfig()
	vsm, ok := sm.(*VaultSecretsManager)
	if !ok {
		t.Fatalf("expected VaultSecretsManager, got %T", sm)
	}
	if vsm.path != "secret/data/custom" {
		t.Errorf("expected custom path, got %s", vsm.path)
	}
}

func TestResolve_SecretNotFound(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{}

	config := map[string]interface{}{
		"token": "{secret.MISSING_SECRET_XYZ}",
	}
	_, err := r.Resolve(config, ctx)
	if err == nil {
		t.Error("expected error for missing secret")
	}
}

func TestResolve_StepOutputNotFound(t *testing.T) {
	sm := NewEnvSecretsManager()
	r := newTestResolver(sm)
	ctx := &Context{
		StepOutputs: map[string]map[string]interface{}{},
	}

	config := map[string]interface{}{
		"val": "{missing_step.output.field}",
	}
	result, err := r.Resolve(config, ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should keep the unresolved string as fallback
	if result["val"] != "{missing_step.output.field}" {
		t.Errorf("expected unresolved string, got %v", result["val"])
	}
}
