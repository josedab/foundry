package eval

import (
	"sync"
	"time"
)

// EvalDashboard tracks evaluation scores over time for trend analysis.
type EvalDashboard struct {
	mu      sync.RWMutex
	records map[string][]EvalRecord // workflowID → evaluation records
	maxSize int
}

// EvalRecord stores evaluation results with version context.
type EvalRecord struct {
	WorkflowID  string      `json:"workflow_id"`
	Version     string      `json:"version"`
	ExecutionID string      `json:"execution_id"`
	StepID      string      `json:"step_id"`
	Result      *EvalResult `json:"result"`
	RecordedAt  time.Time   `json:"recorded_at"`
}

// NewEvalDashboard creates a new eval dashboard.
func NewEvalDashboard(maxSize int) *EvalDashboard {
	if maxSize <= 0 {
		maxSize = 10000
	}
	return &EvalDashboard{
		records: make(map[string][]EvalRecord),
		maxSize: maxSize,
	}
}

// Record stores an evaluation result.
func (d *EvalDashboard) Record(workflowID, version, executionID, stepID string, result *EvalResult) {
	d.mu.Lock()
	defer d.mu.Unlock()

	record := EvalRecord{
		WorkflowID:  workflowID,
		Version:     version,
		ExecutionID: executionID,
		StepID:      stepID,
		Result:      result,
		RecordedAt:  time.Now().UTC(),
	}

	recs := d.records[workflowID]
	if len(recs) >= d.maxSize {
		recs = recs[1:]
	}
	d.records[workflowID] = append(recs, record)
}

// GetHistory returns evaluation history for a workflow.
func (d *EvalDashboard) GetHistory(workflowID string) []EvalRecord {
	d.mu.RLock()
	defer d.mu.RUnlock()
	recs := d.records[workflowID]
	result := make([]EvalRecord, len(recs))
	copy(result, recs)
	return result
}

// AverageScore computes the average overall score for a workflow.
func (d *EvalDashboard) AverageScore(workflowID string) float64 {
	d.mu.RLock()
	defer d.mu.RUnlock()

	recs := d.records[workflowID]
	if len(recs) == 0 {
		return 0
	}

	total := 0.0
	for _, r := range recs {
		total += r.Result.OverallScore
	}
	return total / float64(len(recs))
}

// CompareVersions returns average scores grouped by version.
func (d *EvalDashboard) CompareVersions(workflowID string) map[string]float64 {
	d.mu.RLock()
	defer d.mu.RUnlock()

	versionScores := make(map[string][]float64)
	for _, r := range d.records[workflowID] {
		versionScores[r.Version] = append(versionScores[r.Version], r.Result.OverallScore)
	}

	result := make(map[string]float64)
	for version, scores := range versionScores {
		total := 0.0
		for _, s := range scores {
			total += s
		}
		result[version] = total / float64(len(scores))
	}
	return result
}
