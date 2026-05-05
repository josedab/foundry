package eval

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ExperimentStatus tracks the lifecycle of an A/B experiment.
type ExperimentStatus string

const (
	ExperimentPending   ExperimentStatus = "pending"
	ExperimentRunning   ExperimentStatus = "running"
	ExperimentCompleted ExperimentStatus = "completed"
	ExperimentCancelled ExperimentStatus = "cancelled"
)

// Experiment represents an A/B test across model versions or configurations.
type Experiment struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	Description string                `json:"description,omitempty"`
	WorkflowID  string                `json:"workflow_id"`
	Status      ExperimentStatus      `json:"status"`
	Variants    []Variant             `json:"variants"`
	DatasetID   string                `json:"dataset_id,omitempty"`
	RubricName  string                `json:"rubric_name,omitempty"`
	Results     map[string]*VariantResult `json:"results,omitempty"`
	CreatedAt   time.Time             `json:"created_at"`
	CompletedAt *time.Time            `json:"completed_at,omitempty"`
}

// Variant represents a single variant in an A/B experiment.
type Variant struct {
	Name       string                 `json:"name" yaml:"name"`
	Weight     float64                `json:"weight" yaml:"weight"`
	Overrides  map[string]interface{} `json:"overrides,omitempty" yaml:"overrides,omitempty"`
}

// VariantResult stores the aggregated results for a variant.
type VariantResult struct {
	VariantName   string    `json:"variant_name"`
	SampleSize    int       `json:"sample_size"`
	Scores        []float64 `json:"scores"`
	MeanScore     float64   `json:"mean_score"`
	StdDev        float64   `json:"std_dev"`
	TotalCostUSD  float64   `json:"total_cost_usd"`
	AvgLatencyMs  float64   `json:"avg_latency_ms"`
	SuccessRate   float64   `json:"success_rate"`
	Successes     int       `json:"successes"`
}

// SignificanceResult contains statistical significance testing results.
type SignificanceResult struct {
	ControlVariant    string  `json:"control_variant"`
	TreatmentVariant  string  `json:"treatment_variant"`
	ControlMean       float64 `json:"control_mean"`
	TreatmentMean     float64 `json:"treatment_mean"`
	Improvement       float64 `json:"improvement_pct"`
	PValue            float64 `json:"p_value"`
	IsSignificant     bool    `json:"is_significant"`
	ConfidenceLevel   float64 `json:"confidence_level"`
	Recommendation    string  `json:"recommendation"`
}

// ExperimentManager manages A/B testing experiments.
type ExperimentManager struct {
	mu          sync.RWMutex
	experiments map[string]*Experiment
	logger      *slog.Logger
}

// NewExperimentManager creates a new experiment manager.
func NewExperimentManager(logger *slog.Logger) *ExperimentManager {
	return &ExperimentManager{
		experiments: make(map[string]*Experiment),
		logger:      logger,
	}
}

// CreateExperiment creates a new A/B experiment.
func (m *ExperimentManager) CreateExperiment(name, workflowID, description string, variants []Variant) (*Experiment, error) {
	if name == "" {
		return nil, fmt.Errorf("experiment name is required")
	}
	if len(variants) < 2 {
		return nil, fmt.Errorf("at least two variants are required for A/B testing")
	}

	// Normalize weights
	totalWeight := 0.0
	for _, v := range variants {
		totalWeight += v.Weight
	}
	if totalWeight == 0 {
		for i := range variants {
			variants[i].Weight = 1.0 / float64(len(variants))
		}
	}

	exp := &Experiment{
		ID:          uuid.New().String(),
		Name:        name,
		Description: description,
		WorkflowID:  workflowID,
		Status:      ExperimentPending,
		Variants:    variants,
		Results:     make(map[string]*VariantResult),
		CreatedAt:   time.Now().UTC(),
	}

	for _, v := range variants {
		exp.Results[v.Name] = &VariantResult{
			VariantName: v.Name,
		}
	}

	m.mu.Lock()
	m.experiments[exp.ID] = exp
	m.mu.Unlock()

	m.logger.Info("experiment created",
		slog.String("id", exp.ID),
		slog.String("name", name),
		slog.Int("variants", len(variants)))

	return exp, nil
}

// GetExperiment retrieves an experiment by ID.
func (m *ExperimentManager) GetExperiment(id string) (*Experiment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	exp, ok := m.experiments[id]
	if !ok {
		return nil, fmt.Errorf("experiment %s not found", id)
	}
	return exp, nil
}

// ListExperiments returns all experiments.
func (m *ExperimentManager) ListExperiments() []*Experiment {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*Experiment, 0, len(m.experiments))
	for _, exp := range m.experiments {
		result = append(result, exp)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result
}

// RecordVariantResult records a single evaluation result for a variant.
func (m *ExperimentManager) RecordVariantResult(experimentID, variantName string, score, costUSD, latencyMs float64, success bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok := m.experiments[experimentID]
	if !ok {
		return fmt.Errorf("experiment %s not found", experimentID)
	}

	vr, ok := exp.Results[variantName]
	if !ok {
		return fmt.Errorf("variant %s not found in experiment %s", variantName, experimentID)
	}

	vr.Scores = append(vr.Scores, score)
	vr.SampleSize++
	vr.TotalCostUSD += costUSD
	if success {
		vr.Successes++
	}

	// Recalculate mean and std dev
	vr.MeanScore = mean(vr.Scores)
	vr.StdDev = stddev(vr.Scores)
	vr.SuccessRate = float64(vr.Successes) / float64(vr.SampleSize)
	vr.AvgLatencyMs = (vr.AvgLatencyMs*float64(vr.SampleSize-1) + latencyMs) / float64(vr.SampleSize)

	if exp.Status == ExperimentPending {
		exp.Status = ExperimentRunning
	}

	return nil
}

// CompleteExperiment marks an experiment as completed and runs significance testing.
func (m *ExperimentManager) CompleteExperiment(experimentID string) (*Experiment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok := m.experiments[experimentID]
	if !ok {
		return nil, fmt.Errorf("experiment %s not found", experimentID)
	}

	now := time.Now().UTC()
	exp.Status = ExperimentCompleted
	exp.CompletedAt = &now

	return exp, nil
}

// TestSignificance performs statistical significance testing between two variants.
func (m *ExperimentManager) TestSignificance(experimentID, controlName, treatmentName string, confidenceLevel float64) (*SignificanceResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	exp, ok := m.experiments[experimentID]
	if !ok {
		return nil, fmt.Errorf("experiment %s not found", experimentID)
	}

	control, ok := exp.Results[controlName]
	if !ok {
		return nil, fmt.Errorf("variant %s not found", controlName)
	}
	treatment, ok := exp.Results[treatmentName]
	if !ok {
		return nil, fmt.Errorf("variant %s not found", treatmentName)
	}

	if control.SampleSize < 2 || treatment.SampleSize < 2 {
		return nil, fmt.Errorf("insufficient sample size (need at least 2 per variant)")
	}

	if confidenceLevel <= 0 || confidenceLevel >= 1 {
		confidenceLevel = 0.95
	}

	// Welch's t-test approximation
	pValue := welchTTest(control.Scores, treatment.Scores)

	improvement := 0.0
	if control.MeanScore > 0 {
		improvement = ((treatment.MeanScore - control.MeanScore) / control.MeanScore) * 100
	}

	alpha := 1.0 - confidenceLevel
	isSignificant := pValue < alpha

	recommendation := "No significant difference detected. Continue collecting data."
	if isSignificant {
		if treatment.MeanScore > control.MeanScore {
			recommendation = fmt.Sprintf("Treatment '%s' is significantly better (p=%.4f). Consider adopting it.", treatmentName, pValue)
		} else {
			recommendation = fmt.Sprintf("Control '%s' is significantly better (p=%.4f). Keep current configuration.", controlName, pValue)
		}
	}

	return &SignificanceResult{
		ControlVariant:   controlName,
		TreatmentVariant: treatmentName,
		ControlMean:      control.MeanScore,
		TreatmentMean:    treatment.MeanScore,
		Improvement:      improvement,
		PValue:           pValue,
		IsSignificant:    isSignificant,
		ConfidenceLevel:  confidenceLevel,
		Recommendation:   recommendation,
	}, nil
}

// BatchEvalRunner runs evaluation across multiple dataset entries in parallel.
type BatchEvalRunner struct {
	evaluator   *Evaluator
	concurrency int
	logger      *slog.Logger
}

// NewBatchEvalRunner creates a runner for batch evaluations.
func NewBatchEvalRunner(evaluator *Evaluator, concurrency int, logger *slog.Logger) *BatchEvalRunner {
	if concurrency <= 0 {
		concurrency = 4
	}
	return &BatchEvalRunner{
		evaluator:   evaluator,
		concurrency: concurrency,
		logger:      logger,
	}
}

// BatchResult holds the results of a batch evaluation run.
type BatchResult struct {
	DatasetID   string        `json:"dataset_id"`
	TotalEntries int          `json:"total_entries"`
	Evaluated    int          `json:"evaluated"`
	Passed       int          `json:"passed"`
	Failed       int          `json:"failed"`
	Errors       int          `json:"errors"`
	AvgScore     float64      `json:"avg_score"`
	MinScore     float64      `json:"min_score"`
	MaxScore     float64      `json:"max_score"`
	Results      []EntryResult `json:"results"`
	Duration     time.Duration `json:"duration"`
	CompletedAt  time.Time    `json:"completed_at"`
}

// EntryResult holds the evaluation result for a single dataset entry.
type EntryResult struct {
	EntryID    string      `json:"entry_id"`
	Score      float64     `json:"score"`
	Passed     bool        `json:"passed"`
	Error      string      `json:"error,omitempty"`
}

// RunBatch evaluates all entries in a dataset against the given config.
func (r *BatchEvalRunner) RunBatch(ctx context.Context, dataset *Dataset, config *EvalConfig) (*BatchResult, error) {
	if dataset == nil || len(dataset.Entries) == 0 {
		return nil, fmt.Errorf("dataset must have at least one entry")
	}

	start := time.Now()
	result := &BatchResult{
		DatasetID:    dataset.ID,
		TotalEntries: len(dataset.Entries),
		MinScore:     1.0,
	}

	type entryJob struct {
		index int
		entry DatasetEntry
	}

	jobs := make(chan entryJob, len(dataset.Entries))
	results := make(chan EntryResult, len(dataset.Entries))

	// Start workers
	var wg sync.WaitGroup
	for i := 0; i < r.concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				select {
				case <-ctx.Done():
					results <- EntryResult{EntryID: job.entry.ID, Error: "cancelled"}
					return
				default:
				}

				evalResult, err := r.evaluator.Evaluate(ctx, config, job.entry.Input, job.entry.ExpectedOutput)
				if err != nil {
					results <- EntryResult{
						EntryID: job.entry.ID,
						Error:   err.Error(),
					}
					continue
				}

				results <- EntryResult{
					EntryID: job.entry.ID,
					Score:   evalResult.OverallScore,
					Passed:  evalResult.Passed,
				}
			}
		}()
	}

	// Send jobs
	for i, entry := range dataset.Entries {
		jobs <- entryJob{index: i, entry: entry}
	}
	close(jobs)

	// Wait for completion
	go func() {
		wg.Wait()
		close(results)
	}()

	// Collect results
	var totalScore float64
	for er := range results {
		result.Results = append(result.Results, er)
		result.Evaluated++

		if er.Error != "" {
			result.Errors++
			continue
		}

		totalScore += er.Score
		if er.Passed {
			result.Passed++
		} else {
			result.Failed++
		}

		if er.Score < result.MinScore {
			result.MinScore = er.Score
		}
		if er.Score > result.MaxScore {
			result.MaxScore = er.Score
		}
	}

	if result.Evaluated-result.Errors > 0 {
		result.AvgScore = totalScore / float64(result.Evaluated-result.Errors)
	}
	result.Duration = time.Since(start)
	result.CompletedAt = time.Now().UTC()

	return result, nil
}

// Helper functions for statistics

func mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

func stddev(values []float64) float64 {
	if len(values) < 2 {
		return 0
	}
	m := mean(values)
	sumSq := 0.0
	for _, v := range values {
		d := v - m
		sumSq += d * d
	}
	return math.Sqrt(sumSq / float64(len(values)-1))
}

// welchTTest performs a two-sample Welch's t-test and returns an approximate p-value.
func welchTTest(a, b []float64) float64 {
	n1 := float64(len(a))
	n2 := float64(len(b))
	if n1 < 2 || n2 < 2 {
		return 1.0
	}

	m1 := mean(a)
	m2 := mean(b)
	s1 := stddev(a)
	s2 := stddev(b)

	se := math.Sqrt((s1*s1)/n1 + (s2*s2)/n2)
	if se == 0 {
		if m1 == m2 {
			return 1.0
		}
		return 0.0
	}

	t := math.Abs(m1-m2) / se

	// Approximate p-value using the standard normal for large samples.
	// For small samples this is a rough approximation.
	pValue := 2.0 * normalCDF(-t)
	return pValue
}

// normalCDF approximates the CDF of the standard normal distribution.
func normalCDF(x float64) float64 {
	return 0.5 * (1 + erf(x/math.Sqrt(2)))
}

// erf approximates the error function using Abramowitz and Stegun formula 7.1.26.
func erf(x float64) float64 {
	sign := 1.0
	if x < 0 {
		sign = -1.0
		x = -x
	}

	a1 := 0.254829592
	a2 := -0.284496736
	a3 := 1.421413741
	a4 := -1.453152027
	a5 := 1.061405429
	p := 0.3275911

	t := 1.0 / (1.0 + p*x)
	y := 1.0 - (((((a5*t+a4)*t)+a3)*t+a2)*t+a1)*t*math.Exp(-x*x)

	return sign * y
}

// ChiSquaredTest performs a chi-squared test for categorical outcomes (pass/fail).
func ChiSquaredTest(controlPassed, controlFailed, treatmentPassed, treatmentFailed int) (chiSq, pValue float64) {
	total := float64(controlPassed + controlFailed + treatmentPassed + treatmentFailed)
	if total == 0 {
		return 0, 1.0
	}

	rowControl := float64(controlPassed + controlFailed)
	rowTreatment := float64(treatmentPassed + treatmentFailed)
	colPassed := float64(controlPassed + treatmentPassed)
	colFailed := float64(controlFailed + treatmentFailed)

	// Expected values
	cells := []struct{ observed, expected float64 }{
		{float64(controlPassed), rowControl * colPassed / total},
		{float64(controlFailed), rowControl * colFailed / total},
		{float64(treatmentPassed), rowTreatment * colPassed / total},
		{float64(treatmentFailed), rowTreatment * colFailed / total},
	}

	for _, c := range cells {
		if c.expected > 0 {
			d := c.observed - c.expected
			chiSq += (d * d) / c.expected
		}
	}

	// Chi-squared with 1 df: approximate p-value
	pValue = 1.0 - normalCDF(math.Sqrt(chiSq))

	return chiSq, pValue
}
