package agentloop

import (
	"encoding/json"
	"log/slog"
	"testing"
)

func TestConsensusRequest_MajorityReached(t *testing.T) {
	tests := []struct {
		name      string
		agents    []string
		votes     map[string]string
		threshold float64
		wantDecided bool
		wantResult  string
	}{
		{
			name:      "2/3 majority with 0.5 threshold",
			agents:    []string{"a1", "a2", "a3"},
			votes:     map[string]string{"a1": "yes", "a2": "yes", "a3": "no"},
			threshold: 0.5,
			wantDecided: true,
			wantResult:  "yes",
		},
		{
			name:      "unanimous yes with 0.5 threshold",
			agents:    []string{"a1", "a2"},
			votes:     map[string]string{"a1": "yes", "a2": "yes"},
			threshold: 0.5,
			wantDecided: true,
			wantResult:  "yes",
		},
		{
			name:      "split vote below threshold",
			agents:    []string{"a1", "a2", "a3", "a4"},
			votes:     map[string]string{"a1": "yes", "a2": "no", "a3": "yes", "a4": "no"},
			threshold: 0.75,
			wantDecided: false,
			wantResult:  "",
		},
		{
			name:      "exactly at threshold",
			agents:    []string{"a1", "a2", "a3", "a4"},
			votes:     map[string]string{"a1": "yes", "a2": "yes", "a3": "yes", "a4": "no"},
			threshold: 0.75,
			wantDecided: true,
			wantResult:  "yes",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
			for _, id := range tt.agents {
				_ = orch.RegisterAgent(&AgentRegistration{ID: id, Name: id, Role: "worker"})
			}

			req, err := orch.InitiateConsensus("topic", tt.agents, "majority", tt.threshold)
			if err != nil {
				t.Fatal(err)
			}

			for agentID, vote := range tt.votes {
				if err := orch.Vote(req.ID, agentID, vote); err != nil {
					t.Fatal(err)
				}
			}

			orch.mu.RLock()
			c := orch.consensus[req.ID]
			orch.mu.RUnlock()

			if c.Decided != tt.wantDecided {
				t.Errorf("Decided = %v, want %v", c.Decided, tt.wantDecided)
			}
			if c.Result != tt.wantResult {
				t.Errorf("Result = %q, want %q", c.Result, tt.wantResult)
			}
		})
	}
}

func TestConsensusRequest_UnanimousStrategy(t *testing.T) {
	tests := []struct {
		name        string
		votes       map[string]string
		wantDecided bool
		wantResult  string
	}{
		{
			name:        "all agree",
			votes:       map[string]string{"a1": "approve", "a2": "approve", "a3": "approve"},
			wantDecided: true,
			wantResult:  "approve",
		},
		{
			name:        "one dissent",
			votes:       map[string]string{"a1": "approve", "a2": "approve", "a3": "reject"},
			wantDecided: false,
			wantResult:  "",
		},
		{
			name:        "all different",
			votes:       map[string]string{"a1": "a", "a2": "b", "a3": "c"},
			wantDecided: false,
			wantResult:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
			agents := []string{"a1", "a2", "a3"}
			for _, id := range agents {
				_ = orch.RegisterAgent(&AgentRegistration{ID: id, Name: id, Role: "worker"})
			}

			req, err := orch.InitiateConsensus("topic", agents, "unanimous", 1.0)
			if err != nil {
				t.Fatal(err)
			}

			for agentID, vote := range tt.votes {
				if err := orch.Vote(req.ID, agentID, vote); err != nil {
					t.Fatal(err)
				}
			}

			orch.mu.RLock()
			c := orch.consensus[req.ID]
			orch.mu.RUnlock()

			if c.Decided != tt.wantDecided {
				t.Errorf("Decided = %v, want %v", c.Decided, tt.wantDecided)
			}
			if c.Result != tt.wantResult {
				t.Errorf("Result = %q, want %q", c.Result, tt.wantResult)
			}
		})
	}
}

func TestConsensusRequest_WeightedStrategy(t *testing.T) {
	tests := []struct {
		name       string
		votes      map[string]string
		wantResult string
	}{
		{
			name:       "clear winner",
			votes:      map[string]string{"a1": "X", "a2": "X", "a3": "Y"},
			wantResult: "X",
		},
		{
			name:       "tie broken lexicographically",
			votes:      map[string]string{"a1": "beta", "a2": "alpha"},
			wantResult: "alpha",
		},
		{
			name:       "single voter",
			votes:      map[string]string{"a1": "only"},
			wantResult: "only",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
			var agents []string
			for id := range tt.votes {
				agents = append(agents, id)
			}
			for _, id := range agents {
				_ = orch.RegisterAgent(&AgentRegistration{ID: id, Name: id, Role: "worker"})
			}

			req, err := orch.InitiateConsensus("topic", agents, "weighted", 0)
			if err != nil {
				t.Fatal(err)
			}

			for agentID, vote := range tt.votes {
				if err := orch.Vote(req.ID, agentID, vote); err != nil {
					t.Fatal(err)
				}
			}

			orch.mu.RLock()
			c := orch.consensus[req.ID]
			orch.mu.RUnlock()

			if !c.Decided {
				t.Fatal("weighted should always decide")
			}
			if c.Result != tt.wantResult {
				t.Errorf("Result = %q, want %q", c.Result, tt.wantResult)
			}
		})
	}
}

func TestConsensusRequest_DefaultThresholds(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "a1", Role: "worker"})

	req, err := orch.InitiateConsensus("topic", []string{"a1"}, "majority", 0)
	if err != nil {
		t.Fatal(err)
	}
	if req.Threshold != 0.5 {
		t.Errorf("default majority threshold = %f, want 0.5", req.Threshold)
	}

	req2, err := orch.InitiateConsensus("topic", []string{"a1"}, "unanimous", 0)
	if err != nil {
		t.Fatal(err)
	}
	if req2.Threshold != 1.0 {
		t.Errorf("default unanimous threshold = %f, want 1.0", req2.Threshold)
	}
}

func TestConsensusRequest_VoteOnDecidedConsensus(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "a1", Role: "worker"})

	req, _ := orch.InitiateConsensus("topic", []string{"a1"}, "weighted", 0)
	_ = orch.Vote(req.ID, "a1", "yes")

	err := orch.Vote(req.ID, "a1", "no")
	if err == nil {
		t.Error("expected error voting on decided consensus")
	}
}

func TestConflictResolver_PriorityDeterministic(t *testing.T) {
	cr := NewConflictResolver("priority", slog.Default())

	tests := []struct {
		name       string
		outputs    map[string]json.RawMessage
		priorities map[string]int
		wantWinner string
	}{
		{
			name: "higher priority wins",
			outputs: map[string]json.RawMessage{
				"a1": json.RawMessage(`"low"`),
				"a2": json.RawMessage(`"high"`),
			},
			priorities: map[string]int{"a1": 1, "a2": 10},
			wantWinner: "a2",
		},
		{
			name: "equal priority tie-break by agent ID",
			outputs: map[string]json.RawMessage{
				"beta":  json.RawMessage(`"b"`),
				"alpha": json.RawMessage(`"a"`),
			},
			priorities: map[string]int{"alpha": 5, "beta": 5},
			wantWinner: "alpha",
		},
		{
			name: "single agent",
			outputs: map[string]json.RawMessage{
				"only": json.RawMessage(`"result"`),
			},
			priorities: map[string]int{"only": 1},
			wantWinner: "only",
		},
		{
			name: "missing priority defaults to zero",
			outputs: map[string]json.RawMessage{
				"a1": json.RawMessage(`"x"`),
				"a2": json.RawMessage(`"y"`),
			},
			priorities: map[string]int{"a2": 1},
			wantWinner: "a2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, winner, err := cr.Resolve(tt.outputs, tt.priorities)
			if err != nil {
				t.Fatal(err)
			}
			if winner != tt.wantWinner {
				t.Errorf("winner = %q, want %q", winner, tt.wantWinner)
			}
		})
	}
}

func TestConflictResolver_MergeOutput(t *testing.T) {
	cr := NewConflictResolver("merge", slog.Default())
	outputs := map[string]json.RawMessage{
		"a1": json.RawMessage(`"result1"`),
		"a2": json.RawMessage(`"result2"`),
	}

	result, winner, err := cr.Resolve(outputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if winner != "merged" {
		t.Errorf("winner = %q, want merged", winner)
	}

	var merged map[string]json.RawMessage
	if err := json.Unmarshal(result, &merged); err != nil {
		t.Fatalf("failed to unmarshal merged result: %v", err)
	}
	if len(merged) != 2 {
		t.Errorf("expected 2 entries in merged output, got %d", len(merged))
	}
	if string(merged["a1"]) != `"result1"` {
		t.Errorf("a1 = %s, want \"result1\"", string(merged["a1"]))
	}
}

func TestConflictResolver_DefaultFirstWins(t *testing.T) {
	cr := NewConflictResolver("unknown_strategy", slog.Default())
	outputs := map[string]json.RawMessage{
		"a1": json.RawMessage(`"only"`),
	}

	result, winner, err := cr.Resolve(outputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if winner != "a1" {
		t.Errorf("winner = %q, want a1", winner)
	}
	if string(result) != `"only"` {
		t.Errorf("result = %s, want \"only\"", string(result))
	}
}

func TestConflictResolver_EmptyOutputs(t *testing.T) {
	strategies := []string{"priority", "merge", "default"}
	for _, s := range strategies {
		t.Run(s, func(t *testing.T) {
			cr := NewConflictResolver(s, slog.Default())
			_, _, err := cr.Resolve(nil, nil)
			if err == nil {
				t.Error("expected error for empty outputs")
			}
		})
	}
}

func TestConsensusRequest_DefaultStrategyIsMajority(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "a1", Role: "worker"})

	req, err := orch.InitiateConsensus("topic", []string{"a1"}, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if req.Strategy != "majority" {
		t.Errorf("Strategy = %q, want majority", req.Strategy)
	}
}
