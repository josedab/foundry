package testing

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FixtureManager loads and saves test fixture data from files.
type FixtureManager struct {
	dir string
}

// NewFixtureManager creates a fixture manager rooted at the given directory.
func NewFixtureManager(dir string) *FixtureManager {
	return &FixtureManager{dir: dir}
}

// LoadFixture reads a JSON fixture file by name from the given directory.
// The name should not include the .json extension.
func LoadFixture(dir, name string) ([]byte, error) {
	safeName := filepath.Base(name)
	if safeName != name || strings.Contains(name, "..") {
		return nil, fmt.Errorf("fixture name %q contains path separators or traversal", name)
	}
	path := filepath.Join(dir, safeName+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("loading fixture %q: %w", name, err)
	}

	// Validate JSON
	if !json.Valid(data) {
		return nil, fmt.Errorf("fixture %q is not valid JSON", name)
	}
	return data, nil
}

// SaveFixture writes fixture data to a JSON file.
func SaveFixture(dir, name string, data []byte) error {
	safeName := filepath.Base(name)
	if safeName != name || strings.Contains(name, "..") {
		return fmt.Errorf("fixture name %q contains path separators or traversal", name)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating fixture directory: %w", err)
	}

	// Pretty-print JSON
	var obj interface{}
	if err := json.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("fixture data is not valid JSON: %w", err)
	}
	formatted, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return fmt.Errorf("formatting fixture: %w", err)
	}

	path := filepath.Join(dir, safeName+".json")
	if err := os.WriteFile(path, formatted, 0o644); err != nil {
		return fmt.Errorf("writing fixture %q: %w", name, err)
	}
	return nil
}

// LoadMocksFromDir loads mock handler definitions from a directory of JSON files.
// Each file should contain a JSON object with fields: output, cost, error.
func LoadMocksFromDir(dir string) (*MockRegistry, error) {
	registry := NewMockRegistry()

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading mock directory %q: %w", dir, err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		name := strings.TrimSuffix(entry.Name(), ".json")
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("reading mock file %q: %w", entry.Name(), err)
		}

		var mockDef struct {
			Output interface{} `json:"output"`
			Cost   float64     `json:"cost"`
			Error  string      `json:"error"`
		}
		if err := json.Unmarshal(data, &mockDef); err != nil {
			return nil, fmt.Errorf("parsing mock file %q: %w", entry.Name(), err)
		}

		handler := &MockHandler{
			CostUSD: mockDef.Cost,
		}
		if mockDef.Output != nil {
			outputBytes, err := json.Marshal(mockDef.Output)
			if err != nil {
				return nil, fmt.Errorf("marshaling mock output for %q: %w", name, err)
			}
			handler.Output = outputBytes
		}
		if mockDef.Error != "" {
			handler.Error = fmt.Errorf("%s", mockDef.Error)
		}

		registry.Register(name, handler)
	}

	return registry, nil
}
