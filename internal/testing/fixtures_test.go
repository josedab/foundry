package testing

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFixture(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "test.json"), []byte(`{"key":"value"}`), 0o644)

	data, err := LoadFixture(dir, "test")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(data) != `{"key":"value"}` {
		t.Fatalf("unexpected data: %s", string(data))
	}
}

func TestLoadFixture_NotFound(t *testing.T) {
	_, err := LoadFixture(t.TempDir(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for missing fixture")
	}
}

func TestLoadFixture_InvalidJSON(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bad.json"), []byte(`not json`), 0o644)

	_, err := LoadFixture(dir, "bad")
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestLoadFixture_PathTraversal(t *testing.T) {
	_, err := LoadFixture(t.TempDir(), "../../../etc/passwd")
	if err == nil {
		t.Fatal("expected error for path traversal")
	}
}

func TestLoadFixture_PathSeparator(t *testing.T) {
	_, err := LoadFixture(t.TempDir(), "sub/dir/file")
	if err == nil {
		t.Fatal("expected error for path with separators")
	}
}

func TestSaveFixture(t *testing.T) {
	dir := t.TempDir()
	err := SaveFixture(dir, "output", []byte(`{"result":42}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "output.json"))
	if err != nil {
		t.Fatalf("file not created: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("empty file")
	}
}

func TestSaveFixture_PathTraversal(t *testing.T) {
	err := SaveFixture(t.TempDir(), "../../escape", []byte(`{}`))
	if err == nil {
		t.Fatal("expected error for path traversal")
	}
}

func TestSaveFixture_InvalidJSON(t *testing.T) {
	err := SaveFixture(t.TempDir(), "bad", []byte(`not json`))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestLoadMocksFromDir(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "handler1.json"), []byte(`{"output":{"msg":"hello"},"cost":0.01}`), 0o644)
	os.WriteFile(filepath.Join(dir, "handler2.json"), []byte(`{"error":"simulated failure"}`), 0o644)

	registry, err := LoadMocksFromDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	h1 := registry.Get("handler1")
	if h1 == nil {
		t.Fatal("handler1 not registered")
	}
	if h1.CostUSD != 0.01 {
		t.Fatalf("expected cost 0.01, got %f", h1.CostUSD)
	}

	h2 := registry.Get("handler2")
	if h2 == nil {
		t.Fatal("handler2 not registered")
	}
	if h2.Error == nil {
		t.Fatal("expected error to be set")
	}
}

func TestLoadMocksFromDir_EmptyDir(t *testing.T) {
	registry, err := LoadMocksFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if registry == nil {
		t.Fatal("expected non-nil registry")
	}
}
