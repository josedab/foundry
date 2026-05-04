package eval

import (
	"fmt"
	"math/rand"
	"os"
	"sync"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

// Dataset represents a collection of evaluation entries with metadata.
type Dataset struct {
	ID       string            `json:"id" yaml:"id"`
	Name     string            `json:"name" yaml:"name"`
	Entries  []DatasetEntry    `json:"entries" yaml:"entries"`
	Metadata map[string]string `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Tags     []string          `json:"tags,omitempty" yaml:"tags,omitempty"`
}

// DatasetStore defines persistence operations for datasets.
type DatasetStore interface {
	Save(dataset *Dataset) error
	Get(id string) (*Dataset, error)
	List() ([]*Dataset, error)
	Delete(id string) error
}

// InMemoryDatasetStore implements DatasetStore with in-memory storage.
type InMemoryDatasetStore struct {
	mu       sync.RWMutex
	datasets map[string]*Dataset
}

// NewInMemoryDatasetStore creates a new in-memory dataset store.
func NewInMemoryDatasetStore() *InMemoryDatasetStore {
	return &InMemoryDatasetStore{
		datasets: make(map[string]*Dataset),
	}
}

// Save stores a dataset. If the dataset has no ID, one is generated.
func (s *InMemoryDatasetStore) Save(dataset *Dataset) error {
	if dataset == nil {
		return fmt.Errorf("dataset cannot be nil")
	}
	if dataset.ID == "" {
		dataset.ID = uuid.New().String()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Store a copy to prevent external mutation.
	cp := *dataset
	cp.Entries = make([]DatasetEntry, len(dataset.Entries))
	copy(cp.Entries, dataset.Entries)
	s.datasets[cp.ID] = &cp
	return nil
}

// Get retrieves a dataset by ID.
func (s *InMemoryDatasetStore) Get(id string) (*Dataset, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ds, ok := s.datasets[id]
	if !ok {
		return nil, fmt.Errorf("dataset not found: %s", id)
	}

	// Return a copy.
	cp := *ds
	cp.Entries = make([]DatasetEntry, len(ds.Entries))
	copy(cp.Entries, ds.Entries)
	return &cp, nil
}

// List returns all stored datasets.
func (s *InMemoryDatasetStore) List() ([]*Dataset, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]*Dataset, 0, len(s.datasets))
	for _, ds := range s.datasets {
		cp := *ds
		cp.Entries = make([]DatasetEntry, len(ds.Entries))
		copy(cp.Entries, ds.Entries)
		result = append(result, &cp)
	}
	return result, nil
}

// Delete removes a dataset by ID.
func (s *InMemoryDatasetStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.datasets[id]; !ok {
		return fmt.Errorf("dataset not found: %s", id)
	}
	delete(s.datasets, id)
	return nil
}

// DatasetLoader loads datasets from YAML files.
type DatasetLoader struct{}

// NewDatasetLoader creates a new DatasetLoader.
func NewDatasetLoader() *DatasetLoader {
	return &DatasetLoader{}
}

// LoadFromFile loads a dataset from a YAML file.
func (l *DatasetLoader) LoadFromFile(path string) (*Dataset, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read dataset file: %w", err)
	}
	return l.LoadFromBytes(data)
}

// LoadFromBytes parses a dataset from YAML bytes.
func (l *DatasetLoader) LoadFromBytes(data []byte) (*Dataset, error) {
	var ds Dataset
	if err := yaml.Unmarshal(data, &ds); err != nil {
		return nil, fmt.Errorf("failed to parse dataset YAML: %w", err)
	}
	if ds.ID == "" {
		ds.ID = uuid.New().String()
	}
	if ds.Name == "" {
		return nil, fmt.Errorf("dataset name is required")
	}
	if len(ds.Entries) == 0 {
		return nil, fmt.Errorf("dataset must have at least one entry")
	}
	return &ds, nil
}

// DatasetSplitter splits a dataset into train/test/validation subsets.
type DatasetSplitter struct{}

// NewDatasetSplitter creates a new DatasetSplitter.
func NewDatasetSplitter() *DatasetSplitter {
	return &DatasetSplitter{}
}

// SplitResult holds the result of a dataset split.
type SplitResult struct {
	Train      *Dataset `json:"train"`
	Test       *Dataset `json:"test"`
	Validation *Dataset `json:"validation,omitempty"`
}

// Split divides a dataset into train/test/validation subsets.
// trainRatio and testRatio should sum to <= 1.0. The remainder goes to validation.
func (s *DatasetSplitter) Split(dataset *Dataset, trainRatio, testRatio float64, shuffle bool) (*SplitResult, error) {
	if dataset == nil || len(dataset.Entries) == 0 {
		return nil, fmt.Errorf("dataset must have at least one entry")
	}
	if trainRatio <= 0 || testRatio <= 0 {
		return nil, fmt.Errorf("train and test ratios must be positive")
	}
	if trainRatio+testRatio > 1.0 {
		return nil, fmt.Errorf("train + test ratios must not exceed 1.0")
	}

	entries := make([]DatasetEntry, len(dataset.Entries))
	copy(entries, dataset.Entries)

	if shuffle {
		rand.Shuffle(len(entries), func(i, j int) {
			entries[i], entries[j] = entries[j], entries[i]
		})
	}

	n := len(entries)
	trainEnd := int(float64(n) * trainRatio)
	testEnd := trainEnd + int(float64(n)*testRatio)
	if trainEnd == 0 {
		trainEnd = 1
	}
	if testEnd <= trainEnd {
		testEnd = trainEnd + 1
	}
	if testEnd > n {
		testEnd = n
	}

	result := &SplitResult{
		Train: &Dataset{
			ID:       uuid.New().String(),
			Name:     dataset.Name + "-train",
			Entries:  entries[:trainEnd],
			Metadata: dataset.Metadata,
			Tags:     dataset.Tags,
		},
		Test: &Dataset{
			ID:       uuid.New().String(),
			Name:     dataset.Name + "-test",
			Entries:  entries[trainEnd:testEnd],
			Metadata: dataset.Metadata,
			Tags:     dataset.Tags,
		},
	}

	if testEnd < n {
		result.Validation = &Dataset{
			ID:       uuid.New().String(),
			Name:     dataset.Name + "-validation",
			Entries:  entries[testEnd:],
			Metadata: dataset.Metadata,
			Tags:     dataset.Tags,
		}
	}

	return result, nil
}

// DatasetFilter filters dataset entries by tags.
type DatasetFilter struct{}

// NewDatasetFilter creates a new DatasetFilter.
func NewDatasetFilter() *DatasetFilter {
	return &DatasetFilter{}
}

// FilterByTags returns a new dataset containing only entries that have at least one of the specified tags.
func (f *DatasetFilter) FilterByTags(dataset *Dataset, tags []string) (*Dataset, error) {
	if dataset == nil {
		return nil, fmt.Errorf("dataset cannot be nil")
	}
	if len(tags) == 0 {
		return nil, fmt.Errorf("at least one tag is required")
	}

	tagSet := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		tagSet[t] = struct{}{}
	}

	var filtered []DatasetEntry
	for _, entry := range dataset.Entries {
		for _, et := range entry.Tags {
			if _, ok := tagSet[et]; ok {
				filtered = append(filtered, entry)
				break
			}
		}
	}

	return &Dataset{
		ID:       uuid.New().String(),
		Name:     dataset.Name + "-filtered",
		Entries:  filtered,
		Metadata: dataset.Metadata,
		Tags:     tags,
	}, nil
}
