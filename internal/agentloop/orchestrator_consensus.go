package agentloop

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"
)

// ConsensusRequest initiates a voting round among agents. Supports three
// strategies: "majority" (>= threshold fraction), "unanimous" (all votes
// identical), and "weighted" (highest vote count wins).
type ConsensusRequest struct {
	ID        string            `json:"id"`
	Topic     string            `json:"topic"`
	Agents    []string          `json:"agents"`
	Votes     map[string]string `json:"votes"`
	Strategy  string            `json:"strategy"` // majority, unanimous, weighted
	Threshold float64           `json:"threshold"`
	Result    string            `json:"result,omitempty"`
	Decided   bool              `json:"decided"`
}

// ConflictResolver handles conflicting outputs from multiple agents.
// Strategies: "priority" (highest-priority agent wins), "merge" (combine all
// outputs into a map), or default (first response wins).
type ConflictResolver struct {
	strategy string // merge, priority, vote
	logger   *slog.Logger
}

// NewConflictResolver creates a conflict resolver.
func NewConflictResolver(strategy string, logger *slog.Logger) *ConflictResolver {
	if strategy == "" {
		strategy = "priority"
	}
	return &ConflictResolver{strategy: strategy, logger: logger}
}

// Resolve selects a winning output from conflicting agent results.
// Returns the chosen output, the winning agent ID (or "merged"), and any error.
func (cr *ConflictResolver) Resolve(outputs map[string]json.RawMessage, priorities map[string]int) (json.RawMessage, string, error) {
	if len(outputs) == 0 {
		return nil, "", fmt.Errorf("no outputs to resolve")
	}

	switch cr.strategy {
	case "priority":
		bestAgent := ""
		bestPriority := -1
		for agentID := range outputs {
			p := priorities[agentID]
			if p > bestPriority || (p == bestPriority && (bestAgent == "" || agentID < bestAgent)) {
				bestPriority = p
				bestAgent = agentID
			}
		}
		return outputs[bestAgent], bestAgent, nil

	case "merge":
		merged := make(map[string]json.RawMessage)
		for agentID, output := range outputs {
			merged[agentID] = output
		}
		result, err := json.Marshal(merged)
		return result, "merged", err

	default:
		// First response wins
		for agentID, output := range outputs {
			return output, agentID, nil
		}
	}
	return nil, "", fmt.Errorf("could not resolve conflicts")
}

// InitiateConsensus starts a consensus round among agents.
func (o *Orchestrator) InitiateConsensus(topic string, agentIDs []string, strategy string, threshold float64) (*ConsensusRequest, error) {
	if len(agentIDs) == 0 {
		return nil, fmt.Errorf("at least one agent is required for consensus")
	}
	if strategy == "" {
		strategy = "majority"
	}
	if threshold <= 0 {
		switch strategy {
		case "unanimous":
			threshold = 1.0
		default:
			threshold = 0.5
		}
	}

	req := &ConsensusRequest{
		ID:        uuid.New().String(),
		Topic:     topic,
		Agents:    agentIDs,
		Votes:     make(map[string]string),
		Strategy:  strategy,
		Threshold: threshold,
	}

	o.mu.Lock()
	o.consensus[req.ID] = req
	o.mu.Unlock()

	// Broadcast consensus request
	content, _ := json.Marshal(req)
	for _, agentID := range agentIDs {
		if err := o.SendMessage(AgentMessage{
			From:      "orchestrator",
			To:        agentID,
			Type:      "consensus",
			Content:   content,
			Timestamp: time.Now().UTC(),
		}); err != nil {
			o.logger.Warn("failed to send consensus request",
				slog.String("agent_id", agentID),
				slog.String("error", err.Error()))
		}
	}

	return req, nil
}

// Vote records an agent's vote in a consensus round.
func (o *Orchestrator) Vote(consensusID, agentID, vote string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	req, ok := o.consensus[consensusID]
	if !ok {
		return fmt.Errorf("consensus %s not found", consensusID)
	}
	if req.Decided {
		return fmt.Errorf("consensus %s already decided", consensusID)
	}

	// Verify agent is part of the consensus
	found := false
	for _, id := range req.Agents {
		if id == agentID {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("agent %s not part of consensus %s", agentID, consensusID)
	}

	req.Votes[agentID] = vote

	// Check if consensus is reached
	if len(req.Votes) == len(req.Agents) {
		o.evaluateConsensus(req)
	}

	return nil
}

// evaluateConsensus tallies votes and determines if consensus has been reached.
// - "unanimous": all votes must be identical
// - "majority": a single option must meet or exceed the threshold fraction
// - "weighted": the option with the most votes wins (simple plurality)
func (o *Orchestrator) evaluateConsensus(req *ConsensusRequest) {
	voteCounts := make(map[string]int)
	for _, v := range req.Votes {
		voteCounts[v]++
	}

	total := len(req.Agents)
	switch req.Strategy {
	case "unanimous":
		if len(voteCounts) == 1 {
			for v := range voteCounts {
				req.Result = v
				req.Decided = true
			}
		}
	case "majority":
		for v, count := range voteCounts {
			if float64(count)/float64(total) >= req.Threshold {
				req.Result = v
				req.Decided = true
				break
			}
		}
	case "weighted":
		// Simple max-vote wins for weighted; ties broken by lexicographic order
		var options []string
		for v := range voteCounts {
			options = append(options, v)
		}
		sort.Strings(options)
		maxVote := ""
		maxCount := 0
		for _, v := range options {
			count := voteCounts[v]
			if count > maxCount {
				maxCount = count
				maxVote = v
			}
		}
		req.Result = maxVote
		req.Decided = true
	}
}
