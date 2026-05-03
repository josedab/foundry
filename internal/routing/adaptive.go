package routing

import (
	"context"
	"log/slog"
	"math"
	"math/rand/v2"
	"sync"
	"time"
)

// AdaptiveRouter uses Thompson sampling to dynamically select models
// based on real-time latency, cost, and quality metrics.
type AdaptiveRouter struct {
	mu      sync.RWMutex
	arms    map[string]*ModelArm // model name → arm
	router  *Router
	logger  *slog.Logger
	config  AdaptiveConfig
}

// AdaptiveConfig controls the adaptive routing behavior.
type AdaptiveConfig struct {
	ExplorationWeight float64 // Weight for exploration vs exploitation (0.0–1.0)
	CostWeight        float64 // Weight for cost in reward (0.0–1.0)
	LatencyWeight     float64 // Weight for latency in reward (0.0–1.0)
	QualityWeight     float64 // Weight for quality in reward (0.0–1.0)
	MinObservations   int     // Minimum observations before adaptive routing kicks in
	DecayFactor       float64 // Exponential decay for older observations
}

// DefaultAdaptiveConfig returns balanced adaptive routing settings.
func DefaultAdaptiveConfig() AdaptiveConfig {
	return AdaptiveConfig{
		ExplorationWeight: 0.1,
		CostWeight:        0.3,
		LatencyWeight:     0.3,
		QualityWeight:     0.4,
		MinObservations:   5,
		DecayFactor:       0.95,
	}
}

// ModelArm represents a multi-armed bandit arm for a model.
type ModelArm struct {
	ModelName     string        `json:"model_name"`
	Alpha         float64       `json:"alpha"`          // successes + 1 (Beta distribution)
	Beta          float64       `json:"beta"`           // failures + 1 (Beta distribution)
	Observations  []Observation `json:"-"`
	TotalCost     float64       `json:"total_cost"`
	TotalLatency  float64       `json:"total_latency_ms"`
	TotalQuality  float64       `json:"total_quality"`
	TotalRequests int           `json:"total_requests"`
	AvgCost       float64       `json:"avg_cost"`
	AvgLatencyMs  float64       `json:"avg_latency_ms"`
	AvgQuality    float64       `json:"avg_quality"`
	LastUsed      time.Time     `json:"last_used"`
}

// Observation records a single model interaction result.
type Observation struct {
	CostUSD    float64
	LatencyMs  float64
	Quality    float64 // 0.0–1.0 (success = 1.0, failure = 0.0)
	Timestamp  time.Time
}

// NewAdaptiveRouter creates an adaptive model router with Thompson sampling.
func NewAdaptiveRouter(router *Router, logger *slog.Logger, config AdaptiveConfig) *AdaptiveRouter {
	if logger == nil {
		logger = slog.Default()
	}
	return &AdaptiveRouter{
		arms:   make(map[string]*ModelArm),
		router: router,
		logger: logger,
		config: config,
	}
}

// RegisterModel adds a model to the adaptive routing pool.
func (ar *AdaptiveRouter) RegisterModel(name string) {
	ar.mu.Lock()
	defer ar.mu.Unlock()
	if _, ok := ar.arms[name]; !ok {
		ar.arms[name] = &ModelArm{
			ModelName: name,
			Alpha:     1.0, // Uniform prior
			Beta:      1.0,
		}
	}
}

// RecordOutcome records the result of a model call for learning.
func (ar *AdaptiveRouter) RecordOutcome(modelName string, costUSD, latencyMs, quality float64, success bool) {
	ar.mu.Lock()
	defer ar.mu.Unlock()

	arm, ok := ar.arms[modelName]
	if !ok {
		arm = &ModelArm{ModelName: modelName, Alpha: 1.0, Beta: 1.0}
		ar.arms[modelName] = arm
	}

	// Update Beta distribution parameters
	if success {
		arm.Alpha++
	} else {
		arm.Beta++
	}

	obs := Observation{
		CostUSD:   costUSD,
		LatencyMs: latencyMs,
		Quality:   quality,
		Timestamp: time.Now(),
	}

	arm.Observations = append(arm.Observations, obs)
	if len(arm.Observations) > 1000 {
		arm.Observations = arm.Observations[len(arm.Observations)-1000:]
	}

	arm.TotalRequests++
	arm.TotalCost += costUSD
	arm.TotalLatency += latencyMs
	arm.TotalQuality += quality
	arm.AvgCost = arm.TotalCost / float64(arm.TotalRequests)
	arm.AvgLatencyMs = arm.TotalLatency / float64(arm.TotalRequests)
	arm.AvgQuality = arm.TotalQuality / float64(arm.TotalRequests)
	arm.LastUsed = time.Now()
}

// SelectModel uses Thompson sampling to choose the optimal model.
func (ar *AdaptiveRouter) SelectModel(_ context.Context, candidates []string, maxCostPerStep, remainingBudget float64) (string, error) {
	ar.mu.RLock()
	defer ar.mu.RUnlock()

	if len(candidates) == 0 {
		return "", ErrNoCandidates
	}

	// If insufficient data, fall back to uniform random selection
	allBelow := true
	for _, name := range candidates {
		if arm, ok := ar.arms[name]; ok && arm.TotalRequests >= ar.config.MinObservations {
			allBelow = false
			break
		}
	}
	if allBelow {
		return candidates[rand.IntN(len(candidates))], nil
	}

	bestScore := math.Inf(-1)
	bestModel := candidates[0]

	for _, name := range candidates {
		arm, ok := ar.arms[name]
		if !ok {
			continue
		}

		// Budget filter
		if maxCostPerStep > 0 && arm.AvgCost > maxCostPerStep {
			continue
		}
		if remainingBudget > 0 && arm.AvgCost > remainingBudget {
			continue
		}

		score := ar.thompsonScore(arm)
		if score > bestScore {
			bestScore = score
			bestModel = name
		}
	}

	return bestModel, nil
}

// thompsonScore computes the Thompson sampling score for a model arm.
func (ar *AdaptiveRouter) thompsonScore(arm *ModelArm) float64 {
	// Sample from Beta distribution for success probability
	successProb := betaSample(arm.Alpha, arm.Beta)

	// Compute normalized metrics
	costScore := 1.0
	if arm.AvgCost > 0 {
		costScore = 1.0 / (1.0 + arm.AvgCost*100) // Lower cost = higher score
	}

	latencyScore := 1.0
	if arm.AvgLatencyMs > 0 {
		latencyScore = 1.0 / (1.0 + arm.AvgLatencyMs/1000) // Lower latency = higher score
	}

	qualityScore := arm.AvgQuality
	if arm.TotalRequests == 0 {
		qualityScore = 0.5 // Neutral prior
	}

	// Weighted combination
	reward := ar.config.QualityWeight*qualityScore +
		ar.config.CostWeight*costScore +
		ar.config.LatencyWeight*latencyScore

	// Thompson sampling: blend reward with sampled success probability
	return reward*(1-ar.config.ExplorationWeight) + successProb*ar.config.ExplorationWeight
}

// betaSample samples from a Beta distribution using the Joehnk method.
func betaSample(alpha, beta float64) float64 {
	if alpha <= 0 {
		alpha = 1
	}
	if beta <= 0 {
		beta = 1
	}

	// Use gamma function ratio for accurate Beta sampling
	x := gammaSample(alpha)
	y := gammaSample(beta)
	if x+y == 0 {
		return 0.5
	}
	return x / (x + y)
}

// gammaSample generates a sample from Gamma(alpha, 1) using Marsaglia-Tsang.
func gammaSample(alpha float64) float64 {
	if alpha < 1 {
		return gammaSample(1+alpha) * math.Pow(rand.Float64(), 1.0/alpha)
	}

	d := alpha - 1.0/3.0
	c := 1.0 / math.Sqrt(9.0*d)

	for {
		var x, v float64
		for {
			x = rand.NormFloat64()
			v = 1.0 + c*x
			if v > 0 {
				break
			}
		}
		v = v * v * v
		u := rand.Float64()

		if u < 1.0-0.0331*(x*x)*(x*x) {
			return d * v
		}
		if math.Log(u) < 0.5*x*x+d*(1.0-v+math.Log(v)) {
			return d * v
		}
	}
}

// GetArmStats returns statistics for all model arms.
func (ar *AdaptiveRouter) GetArmStats() map[string]*ModelArm {
	ar.mu.RLock()
	defer ar.mu.RUnlock()

	result := make(map[string]*ModelArm, len(ar.arms))
	for name, arm := range ar.arms {
		copy := *arm
		copy.Observations = nil // Don't expose raw observations
		result[name] = &copy
	}
	return result
}

// ErrNoCandidates is returned when no candidate models are available.
var ErrNoCandidates = &routingError{"no candidate models available"}

type routingError struct {
	msg string
}

func (e *routingError) Error() string {
	return e.msg
}
