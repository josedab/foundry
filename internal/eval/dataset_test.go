package eval

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInMemoryDatasetStoreSaveAndGet(t *testing.T) {
	t.Parallel()

	store := NewInMemoryDatasetStore()
	ds := &Dataset{
		Name:    "test-dataset",
		Entries: []DatasetEntry{{ID: "1", Input: "hello", ExpectedOutput: "world"}},
	}

	if err := store.Save(ds); err != nil {
		t.Fatal(err)
	}
	if ds.ID == "" {
		t.Error("expected ID to be generated")
	}

	got, err := store.Get(ds.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "test-dataset" {
		t.Errorf("expected name 'test-dataset', got '%s'", got.Name)
	}
	if len(got.Entries) != 1 {
		t.Errorf("expected 1 entry, got %d", len(got.Entries))
	}
}

func TestInMemoryDatasetStoreGetNotFound(t *testing.T) {
	t.Parallel()

	store := NewInMemoryDatasetStore()
	_, err := store.Get("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent dataset")
	}
}

func TestInMemoryDatasetStoreList(t *testing.T) {
	t.Parallel()

	store := NewInMemoryDatasetStore()
	_ = store.Save(&Dataset{Name: "ds1", Entries: []DatasetEntry{{ID: "1", Input: "a", ExpectedOutput: "b"}}})
	_ = store.Save(&Dataset{Name: "ds2", Entries: []DatasetEntry{{ID: "2", Input: "c", ExpectedOutput: "d"}}})

	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Errorf("expected 2 datasets, got %d", len(list))
	}
}

func TestInMemoryDatasetStoreDelete(t *testing.T) {
	t.Parallel()

	store := NewInMemoryDatasetStore()
	ds := &Dataset{Name: "to-delete", Entries: []DatasetEntry{{ID: "1", Input: "a", ExpectedOutput: "b"}}}
	_ = store.Save(ds)

	if err := store.Delete(ds.ID); err != nil {
		t.Fatal(err)
	}
	_, err := store.Get(ds.ID)
	if err == nil {
		t.Error("expected error after deletion")
	}
}

func TestInMemoryDatasetStoreDeleteNotFound(t *testing.T) {
	t.Parallel()

	store := NewInMemoryDatasetStore()
	if err := store.Delete("nonexistent"); err == nil {
		t.Error("expected error for nonexistent delete")
	}
}

func TestInMemoryDatasetStoreSaveNil(t *testing.T) {
	t.Parallel()

	store := NewInMemoryDatasetStore()
	if err := store.Save(nil); err == nil {
		t.Error("expected error for nil dataset")
	}
}

func TestDatasetLoaderFromBytes(t *testing.T) {
	t.Parallel()

	loader := NewDatasetLoader()
	yamlData := []byte(`
name: test-suite
entries:
  - id: "1"
    input: "What is 2+2?"
    expected_output: "4"
    tags: [math]
  - id: "2"
    input: "Capital of France?"
    expected_output: "Paris"
    tags: [geography]
tags: [general]
`)

	ds, err := loader.LoadFromBytes(yamlData)
	if err != nil {
		t.Fatal(err)
	}
	if ds.Name != "test-suite" {
		t.Errorf("expected name 'test-suite', got '%s'", ds.Name)
	}
	if len(ds.Entries) != 2 {
		t.Errorf("expected 2 entries, got %d", len(ds.Entries))
	}
	if ds.Entries[0].Tags[0] != "math" {
		t.Errorf("expected tag 'math', got '%s'", ds.Entries[0].Tags[0])
	}
}

func TestDatasetLoaderFromFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "dataset.yaml")
	content := []byte(`
name: file-test
entries:
  - id: "1"
    input: "hello"
    expected_output: "world"
`)
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	loader := NewDatasetLoader()
	ds, err := loader.LoadFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if ds.Name != "file-test" {
		t.Errorf("expected name 'file-test', got '%s'", ds.Name)
	}
}

func TestDatasetLoaderMissingFile(t *testing.T) {
	t.Parallel()

	loader := NewDatasetLoader()
	_, err := loader.LoadFromFile("/nonexistent/path.yaml")
	if err == nil {
		t.Error("expected error for missing file")
	}
}

func TestDatasetLoaderInvalidYAML(t *testing.T) {
	t.Parallel()

	loader := NewDatasetLoader()
	_, err := loader.LoadFromBytes([]byte(`{{{invalid`))
	if err == nil {
		t.Error("expected error for invalid YAML")
	}
}

func TestDatasetLoaderMissingName(t *testing.T) {
	t.Parallel()

	loader := NewDatasetLoader()
	_, err := loader.LoadFromBytes([]byte(`
entries:
  - id: "1"
    input: "x"
    expected_output: "y"
`))
	if err == nil {
		t.Error("expected error for missing name")
	}
}

func TestDatasetLoaderEmptyEntries(t *testing.T) {
	t.Parallel()

	loader := NewDatasetLoader()
	_, err := loader.LoadFromBytes([]byte(`
name: empty
entries: []
`))
	if err == nil {
		t.Error("expected error for empty entries")
	}
}

func TestDatasetSplitter(t *testing.T) {
	t.Parallel()

	ds := &Dataset{
		Name: "split-test",
		Entries: []DatasetEntry{
			{ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}, {ID: "5"},
			{ID: "6"}, {ID: "7"}, {ID: "8"}, {ID: "9"}, {ID: "10"},
		},
	}

	splitter := NewDatasetSplitter()
	result, err := splitter.Split(ds, 0.6, 0.2, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Train.Entries) != 6 {
		t.Errorf("expected 6 train entries, got %d", len(result.Train.Entries))
	}
	if len(result.Test.Entries) != 2 {
		t.Errorf("expected 2 test entries, got %d", len(result.Test.Entries))
	}
	if result.Validation == nil {
		t.Fatal("expected validation split")
	}
	if len(result.Validation.Entries) != 2 {
		t.Errorf("expected 2 validation entries, got %d", len(result.Validation.Entries))
	}
}

func TestDatasetSplitterShuffle(t *testing.T) {
	t.Parallel()

	ds := &Dataset{
		Name: "shuffle-test",
		Entries: []DatasetEntry{
			{ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}, {ID: "5"},
			{ID: "6"}, {ID: "7"}, {ID: "8"}, {ID: "9"}, {ID: "10"},
		},
	}

	splitter := NewDatasetSplitter()
	result, err := splitter.Split(ds, 0.8, 0.2, true)
	if err != nil {
		t.Fatal(err)
	}
	totalEntries := len(result.Train.Entries) + len(result.Test.Entries)
	if result.Validation != nil {
		totalEntries += len(result.Validation.Entries)
	}
	if totalEntries != 10 {
		t.Errorf("expected 10 total entries after split, got %d", totalEntries)
	}
}

func TestDatasetSplitterInvalidRatios(t *testing.T) {
	t.Parallel()

	ds := &Dataset{
		Name:    "ratio-test",
		Entries: []DatasetEntry{{ID: "1"}},
	}
	splitter := NewDatasetSplitter()

	_, err := splitter.Split(ds, 0.8, 0.5, false)
	if err == nil {
		t.Error("expected error for ratios > 1.0")
	}

	_, err = splitter.Split(ds, 0, 0.5, false)
	if err == nil {
		t.Error("expected error for zero train ratio")
	}

	_, err = splitter.Split(nil, 0.5, 0.5, false)
	if err == nil {
		t.Error("expected error for nil dataset")
	}
}

func TestDatasetFilterByTags(t *testing.T) {
	t.Parallel()

	ds := &Dataset{
		Name: "filter-test",
		Entries: []DatasetEntry{
			{ID: "1", Input: "a", Tags: []string{"math", "easy"}},
			{ID: "2", Input: "b", Tags: []string{"science"}},
			{ID: "3", Input: "c", Tags: []string{"math", "hard"}},
			{ID: "4", Input: "d", Tags: []string{"history"}},
		},
	}

	filter := NewDatasetFilter()
	result, err := filter.FilterByTags(ds, []string{"math"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 2 {
		t.Errorf("expected 2 entries with 'math' tag, got %d", len(result.Entries))
	}
}

func TestDatasetFilterByMultipleTags(t *testing.T) {
	t.Parallel()

	ds := &Dataset{
		Name: "multi-tag-test",
		Entries: []DatasetEntry{
			{ID: "1", Tags: []string{"a"}},
			{ID: "2", Tags: []string{"b"}},
			{ID: "3", Tags: []string{"c"}},
		},
	}

	filter := NewDatasetFilter()
	result, err := filter.FilterByTags(ds, []string{"a", "c"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 2 {
		t.Errorf("expected 2 entries, got %d", len(result.Entries))
	}
}

func TestDatasetFilterNilDataset(t *testing.T) {
	t.Parallel()

	filter := NewDatasetFilter()
	_, err := filter.FilterByTags(nil, []string{"tag"})
	if err == nil {
		t.Error("expected error for nil dataset")
	}
}

func TestDatasetFilterEmptyTags(t *testing.T) {
	t.Parallel()

	filter := NewDatasetFilter()
	_, err := filter.FilterByTags(&Dataset{Name: "x"}, nil)
	if err == nil {
		t.Error("expected error for empty tags")
	}
}

func TestDatasetStoreIsolation(t *testing.T) {
	t.Parallel()

	store := NewInMemoryDatasetStore()
	ds := &Dataset{
		Name:    "isolation-test",
		Entries: []DatasetEntry{{ID: "1", Input: "original"}},
	}
	_ = store.Save(ds)

	// Modify the original.
	ds.Entries[0].Input = "modified"

	// Retrieve and verify isolation.
	got, _ := store.Get(ds.ID)
	if got.Entries[0].Input != "original" {
		t.Error("store should be isolated from external mutations")
	}
}

func TestDatasetSplitterNoValidation(t *testing.T) {
	t.Parallel()

	ds := &Dataset{
		Name:    "no-val",
		Entries: []DatasetEntry{{ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}},
	}

	splitter := NewDatasetSplitter()
	result, err := splitter.Split(ds, 0.5, 0.5, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Validation != nil && len(result.Validation.Entries) > 0 {
		t.Error("expected no validation split when train+test=1.0")
	}
}
