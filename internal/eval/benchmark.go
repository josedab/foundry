// Package eval provides benchmarking capabilities for comparing LLM models
// across evaluation datasets with Pareto analysis and auto-recommendation.
package eval

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/llm"
	"github.com/google/uuid"
)

// DatasetEntry represents a single entry in an evaluation dataset.
type DatasetEntry struct {
	ID             string   `json:"id" yaml:"id"`
	Input          string   `json:"input" yaml:"input"`
	ExpectedOutput string   `json:"expected_output" yaml:"expected_output"`
	Tags           []string `json:"tags,omitempty" yaml:"tags,omitempty"`
}

// BenchmarkConfig configures a multi-model benchmark run.
type BenchmarkConfig struct {
	Dataset     []DatasetEntry `json:"dataset" yaml:"dataset"`
	Models      []string       `json:"models" yaml:"models"`
	Metrics     []MetricConfig `json:"metrics" yaml:"metrics"`
	Concurrency int            `json:"concurrency,omitempty" yaml:"concurrency,omitempty"`
	JudgeModel  string         `json:"judge_model,omitempty" yaml:"judge_model,omitempty"`
}

// ModelScore holds aggregated evaluation results for a single model.
type ModelScore struct {
	Model        string             `json:"model"`
	OverallScore float64            `json:"overall_score"`
	MetricScores map[MetricType]float64 `json:"metric_scores"`
	AvgLatency   float64            `json:"avg_latency_seconds"`
	AvgCost      float64            `json:"avg_cost_usd"`
	EntryResults []EvalResult       `json:"entry_results"`
}

// ParetoPoint represents a single point in Pareto analysis.
type ParetoPoint struct {
	Model      string  `json:"model"`
	Cost       float64 `json:"cost"`
	Quality    float64 `json:"quality"`
	Latency    float64 `json:"latency"`
	OnFrontier bool    `json:"on_frontier"`
}

// ParetoAnalysis holds the result of a Pareto frontier computation.
type ParetoAnalysis struct {
	Points   []ParetoPoint `json:"points"`
	Frontier []ParetoPoint `json:"frontier"`
}

// Recommendation holds the result of an auto-recommendation.
type Recommendation struct {
	Model     string  `json:"model"`
	Quality   float64 `json:"quality"`
	Cost      float64 `json:"cost"`
	Latency   float64 `json:"latency"`
	Reasoning string  `json:"reasoning"`
}

// BenchmarkResult holds the complete result of a benchmark run.
type BenchmarkResult struct {
	ID        string       `json:"id"`
	Config    BenchmarkConfig `json:"config"`
	Scores    []ModelScore `json:"scores"`
	Rankings  []string     `json:"rankings"`
	Pareto    *ParetoAnalysis `json:"pareto,omitempty"`
	StartedAt time.Time    `json:"started_at"`
	Duration  time.Duration `json:"duration"`
}

// Benchmark runs evaluation datasets across multiple models.
type Benchmark struct {
	registry *llm.Registry
	logger   *slog.Logger
}

// NewBenchmark creates a new Benchmark runner.
func NewBenchmark(registry *llm.Registry, logger *slog.Logger) *Benchmark {
	return &Benchmark{registry: registry, logger: logger}
}

// Run executes the benchmark across all configured models and returns results.
func (b *Benchmark) Run(ctx context.Context, config *BenchmarkConfig) (*BenchmarkResult, error) {
	if err := b.validateConfig(config); err != nil {
		return nil, fmt.Errorf("invalid benchmark config: %w", err)
	}

	startedAt := time.Now().UTC()
	resultID := uuid.New().String()

	concurrency := config.Concurrency
	if concurrency <= 0 {
		concurrency = 1
	}

	evalConfig := &EvalConfig{
		Metrics:          config.Metrics,
		QualityThreshold: 0,
		JudgeModel:       config.JudgeModel,
	}

	scores := make([]ModelScore, len(config.Models))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, concurrency)
	errs := make([]error, len(config.Models))

	for i, model := range config.Models {
		wg.Add(1)
		go func(idx int, modelName string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			b.logger.Info("benchmarking model", slog.String("model", modelName))

			score, err := b.evaluateModel(ctx, modelName, config.Dataset, evalConfig)
			mu.Lock()
			if err != nil {
				errs[idx] = err
				scores[idx] = ModelScore{Model: modelName}
			} else {
				scores[idx] = *score
			}
			mu.Unlock()
		}(i, model)
	}
	wg.Wait()

	// Collect any errors.
	for i, err := range errs {
		if err != nil {
			b.logger.Warn("model benchmark failed",
				slog.String("model", config.Models[i]),
				slog.String("error", err.Error()))
		}
	}

	rankings := computeRankings(scores)
	pareto := ComputePareto(scores)

	return &BenchmarkResult{
		ID:        resultID,
		Config:    *config,
		Scores:    scores,
		Rankings:  rankings,
		Pareto:    pareto,
		StartedAt: startedAt,
		Duration:  time.Since(startedAt),
	}, nil
}

func (b *Benchmark) validateConfig(config *BenchmarkConfig) error {
	if len(config.Models) == 0 {
		return fmt.Errorf("at least one model is required")
	}
	if len(config.Dataset) == 0 {
		return fmt.Errorf("at least one dataset entry is required")
	}
	if len(config.Metrics) == 0 {
		return fmt.Errorf("at least one metric is required")
	}
	return nil
}

func (b *Benchmark) evaluateModel(ctx context.Context, model string, entries []DatasetEntry, evalConfig *EvalConfig) (*ModelScore, error) {
	evaluator := NewEvaluator(b.registry, b.logger)
	metricScores := make(map[MetricType][]float64)
	var entryResults []EvalResult
	var totalLatency, totalCost float64

	for _, entry := range entries {
		resp, err := b.registry.Call(ctx, &llm.Request{
			Model:    model,
			Messages: []llm.Message{{Role: "user", Content: entry.Input}},
		})
		if err != nil {
			return nil, fmt.Errorf("model %s call failed for entry %s: %w", model, entry.ID, err)
		}

		totalLatency += resp.Latency
		totalCost += resp.CostUSD

		result, err := evaluator.Evaluate(ctx, evalConfig, resp.Content, entry.ExpectedOutput)
		if err != nil {
			return nil, fmt.Errorf("evaluation failed for model %s entry %s: %w", model, entry.ID, err)
		}

		entryResults = append(entryResults, *result)
		for _, mr := range result.MetricResults {
			metricScores[mr.Type] = append(metricScores[mr.Type], mr.Score)
		}
	}

	avgMetrics := make(map[MetricType]float64)
	overallTotal := 0.0
	metricCount := 0
	for mt, ss := range metricScores {
		sum := 0.0
		for _, s := range ss {
			sum += s
		}
		avg := sum / float64(len(ss))
		avgMetrics[mt] = avg
		overallTotal += avg
		metricCount++
	}

	overallScore := 0.0
	if metricCount > 0 {
		overallScore = overallTotal / float64(metricCount)
	}

	n := float64(len(entries))
	return &ModelScore{
		Model:        model,
		OverallScore: overallScore,
		MetricScores: avgMetrics,
		AvgLatency:   totalLatency / n,
		AvgCost:      totalCost / n,
		EntryResults: entryResults,
	}, nil
}

func computeRankings(scores []ModelScore) []string {
	type ranked struct {
		model string
		score float64
	}
	items := make([]ranked, len(scores))
	for i, s := range scores {
		items[i] = ranked{model: s.Model, score: s.OverallScore}
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].score > items[j].score
	})
	result := make([]string, len(items))
	for i, item := range items {
		result[i] = item.model
	}
	return result
}

// ComputePareto computes the Pareto frontier for cost vs quality vs latency.
func ComputePareto(scores []ModelScore) *ParetoAnalysis {
	points := make([]ParetoPoint, len(scores))
	for i, s := range scores {
		points[i] = ParetoPoint{
			Model:   s.Model,
			Cost:    s.AvgCost,
			Quality: s.OverallScore,
			Latency: s.AvgLatency,
		}
	}

	// A point is on the Pareto frontier if no other point dominates it.
	// Point A dominates B if A has >= quality AND <= cost AND <= latency,
	// with at least one strict inequality.
	for i := range points {
		dominated := false
		for j := range points {
			if i == j {
				continue
			}
			if dominates(points[j], points[i]) {
				dominated = true
				break
			}
		}
		points[i].OnFrontier = !dominated
	}

	var frontier []ParetoPoint
	for _, p := range points {
		if p.OnFrontier {
			frontier = append(frontier, p)
		}
	}

	return &ParetoAnalysis{
		Points:   points,
		Frontier: frontier,
	}
}

func dominates(a, b ParetoPoint) bool {
	betterOrEqual := a.Quality >= b.Quality && a.Cost <= b.Cost && a.Latency <= b.Latency
	strictlyBetter := a.Quality > b.Quality || a.Cost < b.Cost || a.Latency < b.Latency
	return betterOrEqual && strictlyBetter
}

// AutoRecommend recommends the optimal model based on constraints.
func AutoRecommend(scores []ModelScore, maxCost, minQuality, maxLatency float64) (*Recommendation, error) {
	if len(scores) == 0 {
		return nil, fmt.Errorf("no model scores provided")
	}

	var candidates []ModelScore
	for _, s := range scores {
		if maxCost > 0 && s.AvgCost > maxCost {
			continue
		}
		if minQuality > 0 && s.OverallScore < minQuality {
			continue
		}
		if maxLatency > 0 && s.AvgLatency > maxLatency {
			continue
		}
		candidates = append(candidates, s)
	}

	if len(candidates) == 0 {
		// Fall back to the model closest to constraints.
		best := findClosest(scores, maxCost, minQuality, maxLatency)
		return &Recommendation{
			Model:     best.Model,
			Quality:   best.OverallScore,
			Cost:      best.AvgCost,
			Latency:   best.AvgLatency,
			Reasoning: "no model meets all constraints; selected closest match",
		}, nil
	}

	// Among candidates, pick the one with the highest quality.
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].OverallScore > candidates[j].OverallScore
	})

	best := candidates[0]
	return &Recommendation{
		Model:     best.Model,
		Quality:   best.OverallScore,
		Cost:      best.AvgCost,
		Latency:   best.AvgLatency,
		Reasoning: "best quality within constraints",
	}, nil
}

func findClosest(scores []ModelScore, maxCost, minQuality, maxLatency float64) ModelScore {
	best := scores[0]
	bestDist := math.MaxFloat64

	for _, s := range scores {
		dist := 0.0
		if maxCost > 0 && s.AvgCost > maxCost {
			dist += (s.AvgCost - maxCost) / maxCost
		}
		if minQuality > 0 && s.OverallScore < minQuality {
			dist += (minQuality - s.OverallScore) / minQuality
		}
		if maxLatency > 0 && s.AvgLatency > maxLatency {
			dist += (s.AvgLatency - maxLatency) / maxLatency
		}
		if dist < bestDist {
			bestDist = dist
			best = s
		}
	}
	return best
}
