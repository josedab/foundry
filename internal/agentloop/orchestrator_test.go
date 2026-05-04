package agentloop

import (
	"encoding/json"
	"log/slog"
	"testing"
)

func TestOrchestrator_RegisterAndListAgents(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())

	err := orch.RegisterAgent(&AgentRegistration{
		Name: "agent1",
		Role: "worker",
		Capabilities: []AgentCapability{
			{Name: "code_review", Description: "Reviews code"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	agents := orch.ListAgents()
	if len(agents) != 1 {
		t.Fatalf("expected 1 agent, got %d", len(agents))
	}
	if agents[0].Name != "agent1" {
		t.Errorf("expected agent1, got %s", agents[0].Name)
	}
}

func TestOrchestrator_SendReceiveMessage(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())

	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "sender", Role: "worker"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a2", Name: "receiver", Role: "worker"})

	err := orch.SendMessage(AgentMessage{
		From:    "a1",
		To:      "a2",
		Type:    "request",
		Content: json.RawMessage(`{"task": "hello"}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	msg, ok := orch.ReceiveMessage("a2")
	if !ok {
		t.Fatal("expected message")
	}
	if msg.From != "a1" {
		t.Errorf("expected from a1, got %s", msg.From)
	}
}

func TestOrchestrator_BroadcastMessage(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "broadcaster", Role: "supervisor"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a2", Name: "worker1", Role: "worker"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a3", Name: "worker2", Role: "worker"})

	err := orch.SendMessage(AgentMessage{
		From:    "a1",
		Type:    "broadcast",
		Content: json.RawMessage(`"update all"`),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, ok2 := orch.ReceiveMessage("a2")
	_, ok3 := orch.ReceiveMessage("a3")
	if !ok2 || !ok3 {
		t.Error("expected all workers to receive broadcast")
	}

	_, ok1 := orch.ReceiveMessage("a1")
	if ok1 {
		t.Error("broadcaster should not receive own broadcast")
	}
}

func TestOrchestrator_Delegation(t *testing.T) {
	orch := NewOrchestrator(TopologyHierarchical, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "sup", Name: "supervisor", Role: "supervisor"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "wrk", Name: "worker", Role: "worker", ParentID: "sup"})

	err := orch.Delegate(&DelegationRequest{
		FromAgent: "sup",
		ToAgent:   "wrk",
		Task:      "analyze data",
	})
	if err != nil {
		t.Fatal(err)
	}

	msg, ok := orch.ReceiveMessage("wrk")
	if !ok {
		t.Fatal("expected delegation message")
	}
	if msg.Type != "delegate" {
		t.Errorf("expected delegate type, got %s", msg.Type)
	}
}

func TestOrchestrator_Consensus(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "voter1", Role: "worker"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a2", Name: "voter2", Role: "worker"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a3", Name: "voter3", Role: "worker"})

	req, err := orch.InitiateConsensus("should we deploy?", []string{"a1", "a2", "a3"}, "majority", 0.5)
	if err != nil {
		t.Fatal(err)
	}

	_ = orch.Vote(req.ID, "a1", "yes")
	_ = orch.Vote(req.ID, "a2", "yes")
	_ = orch.Vote(req.ID, "a3", "no")

	orch.mu.RLock()
	consensus := orch.consensus[req.ID]
	orch.mu.RUnlock()

	if !consensus.Decided {
		t.Fatal("expected consensus to be decided")
	}
	if consensus.Result != "yes" {
		t.Errorf("expected yes, got %s", consensus.Result)
	}
}

func TestOrchestrator_UnanimousConsensus(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "v1", Role: "worker"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a2", Name: "v2", Role: "worker"})

	req, _ := orch.InitiateConsensus("agree?", []string{"a1", "a2"}, "unanimous", 1.0)
	_ = orch.Vote(req.ID, "a1", "yes")
	_ = orch.Vote(req.ID, "a2", "no")

	orch.mu.RLock()
	consensus := orch.consensus[req.ID]
	orch.mu.RUnlock()

	if consensus.Decided {
		t.Error("unanimous should not be decided with split votes")
	}
}

func TestOrchestrator_SharedMemory(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	mem := orch.SharedMem()
	mem.Set("shared_context", json.RawMessage(`{"key": "value"}`))

	val, ok := mem.Get("shared_context")
	if !ok {
		t.Fatal("expected value")
	}
	if string(val) != `{"key": "value"}` {
		t.Errorf("unexpected value: %s", string(val))
	}

	keys := mem.Keys()
	if len(keys) != 1 {
		t.Errorf("expected 1 key, got %d", len(keys))
	}

	mem.Delete("shared_context")
	_, ok = mem.Get("shared_context")
	if ok {
		t.Error("expected key to be deleted")
	}
}

func TestOrchestrator_AgentTracing(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "traced", Role: "worker"})

	orch.RecordTrace(AgentTrace{
		AgentID:   "a1",
		AgentName: "traced",
		Iteration: 1,
		Action:    "code_review",
		CostUSD:   0.005,
	})

	traces := orch.GetTraces("a1")
	if len(traces) != 1 {
		t.Fatalf("expected 1 trace, got %d", len(traces))
	}
	if traces[0].Action != "code_review" {
		t.Errorf("expected code_review, got %s", traces[0].Action)
	}

	all := orch.GetAllTraces()
	if len(all["a1"]) != 1 {
		t.Error("expected trace in all traces")
	}
}

func TestOrchestrator_HierarchicalTopology(t *testing.T) {
	orch := NewOrchestrator(TopologyHierarchical, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "parent", Name: "supervisor", Role: "supervisor"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "child1", Name: "worker1", Role: "worker", ParentID: "parent"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "child2", Name: "worker2", Role: "worker", ParentID: "parent"})

	children := orch.GetChildren("parent")
	if len(children) != 2 {
		t.Errorf("expected 2 children, got %d", len(children))
	}
}

func TestOrchestrator_FindByCapability(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{
		ID: "a1", Name: "coder", Role: "specialist",
		Capabilities: []AgentCapability{{Name: "coding"}},
	})
	_ = orch.RegisterAgent(&AgentRegistration{
		ID: "a2", Name: "reviewer", Role: "specialist",
		Capabilities: []AgentCapability{{Name: "review"}},
	})

	coders := orch.FindAgentByCapability("coding")
	if len(coders) != 1 {
		t.Errorf("expected 1 coder, got %d", len(coders))
	}
}

func TestOrchestrator_UnregisterAgent(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "temp", Role: "worker"})

	err := orch.UnregisterAgent("a1")
	if err != nil {
		t.Fatal(err)
	}

	agents := orch.ListAgents()
	if len(agents) != 0 {
		t.Errorf("expected 0 agents, got %d", len(agents))
	}
}

func TestConflictResolver_Priority(t *testing.T) {
	cr := NewConflictResolver("priority", slog.Default())
	outputs := map[string]json.RawMessage{
		"a1": json.RawMessage(`"answer1"`),
		"a2": json.RawMessage(`"answer2"`),
	}
	priorities := map[string]int{"a1": 1, "a2": 10}

	result, winner, err := cr.Resolve(outputs, priorities)
	if err != nil {
		t.Fatal(err)
	}
	if winner != "a2" {
		t.Errorf("expected a2, got %s", winner)
	}
	if string(result) != `"answer2"` {
		t.Errorf("expected answer2, got %s", string(result))
	}
}

func TestConflictResolver_Merge(t *testing.T) {
	cr := NewConflictResolver("merge", slog.Default())
	outputs := map[string]json.RawMessage{
		"a1": json.RawMessage(`"v1"`),
		"a2": json.RawMessage(`"v2"`),
	}

	result, winner, err := cr.Resolve(outputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if winner != "merged" {
		t.Errorf("expected merged, got %s", winner)
	}
	if result == nil {
		t.Error("expected merged result")
	}
}

func TestConflictResolver_Empty(t *testing.T) {
	cr := NewConflictResolver("priority", slog.Default())
	_, _, err := cr.Resolve(nil, nil)
	if err == nil {
		t.Error("expected error for empty outputs")
	}
}

func TestTopologyEngine_Hierarchical(t *testing.T) {
	orch := NewOrchestrator(TopologyHierarchical, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "parent", Name: "sup", Role: "supervisor"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "child", Name: "wrk", Role: "worker", ParentID: "parent"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "other", Name: "other", Role: "worker"})

	te := NewTopologyEngine(TopologyHierarchical, orch)

	// Parent→child should work
	err := te.ValidateMessage(AgentMessage{From: "parent", To: "child"})
	if err != nil {
		t.Errorf("expected parent→child to be valid: %v", err)
	}

	// Unrelated agents should fail
	err = te.ValidateMessage(AgentMessage{From: "child", To: "other"})
	if err == nil {
		t.Error("expected error for non-hierarchical message")
	}
}

func TestOrchestrator_RegisterAgentValidation(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	err := orch.RegisterAgent(&AgentRegistration{Name: ""})
	if err == nil {
		t.Error("expected error for empty agent name")
	}
}

func TestOrchestrator_SendToNonexistent(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "sender", Role: "worker"})

	err := orch.SendMessage(AgentMessage{From: "a1", To: "nonexistent", Type: "request"})
	if err == nil {
		t.Error("expected error for nonexistent receiver")
	}
}

func TestOrchestrator_CompleteDelegation_Valid(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "sup", Role: "supervisor"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a2", Name: "wrk", Role: "worker"})

	req := &DelegationRequest{
		FromAgent: "a1",
		ToAgent:   "a2",
		Task:      "analyze",
	}
	_ = orch.Delegate(req)

	err := orch.CompleteDelegation(req.ID, json.RawMessage(`{"status":"done"}`), true)
	if err != nil {
		t.Fatalf("CompleteDelegation: %v", err)
	}

	orch.mu.RLock()
	del := orch.delegations[req.ID]
	orch.mu.RUnlock()

	if del.Status != "completed" {
		t.Errorf("expected completed, got %s", del.Status)
	}
	if string(del.Result) != `{"status":"done"}` {
		t.Errorf("unexpected result: %s", string(del.Result))
	}
}

func TestOrchestrator_CompleteDelegation_Failed(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "sup", Role: "supervisor"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a2", Name: "wrk", Role: "worker"})

	req := &DelegationRequest{FromAgent: "a1", ToAgent: "a2", Task: "fail-task"}
	_ = orch.Delegate(req)

	err := orch.CompleteDelegation(req.ID, json.RawMessage(`{"error":"oops"}`), false)
	if err != nil {
		t.Fatalf("CompleteDelegation: %v", err)
	}

	orch.mu.RLock()
	del := orch.delegations[req.ID]
	orch.mu.RUnlock()

	if del.Status != "failed" {
		t.Errorf("expected failed, got %s", del.Status)
	}
}

func TestOrchestrator_CompleteDelegation_NotFound(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	err := orch.CompleteDelegation("nonexistent", nil, true)
	if err == nil {
		t.Error("expected error for nonexistent delegation")
	}
}

func TestOrchestrator_GetAgent_Valid(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "test-agent", Role: "worker"})

	agent, err := orch.GetAgent("a1")
	if err != nil {
		t.Fatalf("GetAgent: %v", err)
	}
	if agent.Name != "test-agent" {
		t.Errorf("expected test-agent, got %s", agent.Name)
	}
}

func TestOrchestrator_GetAgent_NotFound(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_, err := orch.GetAgent("nonexistent")
	if err == nil {
		t.Error("expected error for unknown agent")
	}
}

func TestTopologyEngine_PipelineValidation(t *testing.T) {
	orch := NewOrchestrator(TopologyPipeline, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "stage1", Role: "worker"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a2", Name: "stage2", Role: "worker"})

	te := NewTopologyEngine(TopologyPipeline, orch)

	// Pipeline currently allows all messages
	err := te.ValidateMessage(AgentMessage{From: "a1", To: "a2"})
	if err != nil {
		t.Errorf("pipeline should allow message: %v", err)
	}
}

func TestTopologyEngine_PeerToPeerValidation(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "agent1", Role: "worker"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a2", Name: "agent2", Role: "worker"})

	te := NewTopologyEngine(TopologyPeerToPeer, orch)

	err := te.ValidateMessage(AgentMessage{From: "a1", To: "a2"})
	if err != nil {
		t.Errorf("peer-to-peer should allow all: %v", err)
	}
}

func TestTopologyEngine_StarValidation(t *testing.T) {
	orch := NewOrchestrator(TopologyStar, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "hub", Name: "hub", Role: "supervisor"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "spoke", Name: "spoke", Role: "worker"})

	te := NewTopologyEngine(TopologyStar, orch)

	err := te.ValidateMessage(AgentMessage{From: "hub", To: "spoke"})
	if err != nil {
		t.Errorf("star should allow all: %v", err)
	}
}

func TestTopologyEngine_HierarchicalSiblings(t *testing.T) {
	orch := NewOrchestrator(TopologyHierarchical, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "parent", Name: "sup", Role: "supervisor"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "sib1", Name: "worker1", Role: "worker", ParentID: "parent"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "sib2", Name: "worker2", Role: "worker", ParentID: "parent"})

	te := NewTopologyEngine(TopologyHierarchical, orch)

	// Siblings should be able to communicate
	err := te.ValidateMessage(AgentMessage{From: "sib1", To: "sib2"})
	if err != nil {
		t.Errorf("siblings should communicate: %v", err)
	}
}

func TestOrchestrator_ConsensusWeighted(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "v1", Role: "worker"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a2", Name: "v2", Role: "worker"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a3", Name: "v3", Role: "worker"})

	req, _ := orch.InitiateConsensus("choice?", []string{"a1", "a2", "a3"}, "weighted", 0)
	_ = orch.Vote(req.ID, "a1", "option-a")
	_ = orch.Vote(req.ID, "a2", "option-b")
	_ = orch.Vote(req.ID, "a3", "option-a")

	orch.mu.RLock()
	consensus := orch.consensus[req.ID]
	orch.mu.RUnlock()

	if !consensus.Decided {
		t.Fatal("weighted consensus should decide")
	}
	if consensus.Result != "option-a" {
		t.Errorf("expected option-a, got %s", consensus.Result)
	}
}

func TestOrchestrator_ConsensusNoAgents(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_, err := orch.InitiateConsensus("topic", []string{}, "majority", 0.5)
	if err == nil {
		t.Error("expected error for empty agent list")
	}
}

func TestOrchestrator_VoteNonexistentConsensus(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	err := orch.Vote("nonexistent", "a1", "yes")
	if err == nil {
		t.Error("expected error for nonexistent consensus")
	}
}

func TestOrchestrator_VoteNonParticipant(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "v1", Role: "worker"})

	req, _ := orch.InitiateConsensus("topic", []string{"a1"}, "majority", 0.5)
	err := orch.Vote(req.ID, "outsider", "yes")
	if err == nil {
		t.Error("expected error for non-participant vote")
	}
}

func TestOrchestrator_SendFromNonexistent(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "recv", Role: "worker"})

	err := orch.SendMessage(AgentMessage{From: "nonexistent", To: "a1", Type: "request"})
	if err == nil {
		t.Error("expected error for nonexistent sender")
	}
}

func TestOrchestrator_ReceiveEmpty(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "a1", Name: "agent", Role: "worker"})

	msg, ok := orch.ReceiveMessage("a1")
	if ok || msg != nil {
		t.Error("expected no message on empty mailbox")
	}
}

func TestOrchestrator_ReceiveNonexistent(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	msg, ok := orch.ReceiveMessage("nonexistent")
	if ok || msg != nil {
		t.Error("expected no message for nonexistent agent")
	}
}

func TestOrchestrator_UnregisterWithParent(t *testing.T) {
	orch := NewOrchestrator(TopologyHierarchical, slog.Default())
	_ = orch.RegisterAgent(&AgentRegistration{ID: "parent", Name: "sup", Role: "supervisor"})
	_ = orch.RegisterAgent(&AgentRegistration{ID: "child", Name: "wrk", Role: "worker", ParentID: "parent"})

	children := orch.GetChildren("parent")
	if len(children) != 1 {
		t.Fatalf("expected 1 child, got %d", len(children))
	}

	err := orch.UnregisterAgent("child")
	if err != nil {
		t.Fatal(err)
	}

	children = orch.GetChildren("parent")
	if len(children) != 0 {
		t.Errorf("expected 0 children after unregister, got %d", len(children))
	}
}

func TestOrchestrator_UnregisterNonexistent(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	err := orch.UnregisterAgent("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent agent")
	}
}

func TestOrchestrator_DefaultAgentValues(t *testing.T) {
	orch := NewOrchestrator(TopologyPeerToPeer, slog.Default())
	reg := &AgentRegistration{Name: "agent"}
	_ = orch.RegisterAgent(reg)

	if reg.ID == "" {
		t.Error("expected auto-generated ID")
	}
	if reg.MaxIterations != 10 {
		t.Errorf("expected default MaxIterations=10, got %d", reg.MaxIterations)
	}
	if reg.MaxCostUSD != 1.0 {
		t.Errorf("expected default MaxCostUSD=1.0, got %f", reg.MaxCostUSD)
	}
}

func TestConflictResolver_DefaultStrategy(t *testing.T) {
	cr := NewConflictResolver("", slog.Default())
	outputs := map[string]json.RawMessage{
		"a1": json.RawMessage(`"result1"`),
	}
	result, winner, err := cr.Resolve(outputs, map[string]int{"a1": 1})
	if err != nil {
		t.Fatal(err)
	}
	if winner != "a1" {
		t.Errorf("expected a1, got %s", winner)
	}
	if string(result) != `"result1"` {
		t.Errorf("unexpected result: %s", string(result))
	}
}
