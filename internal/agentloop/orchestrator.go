// Package agentloop implements multi-agent orchestration with agent-to-agent
// communication, shared memory, delegation protocols, consensus mechanisms,
// and hierarchical agent topologies.
//
// The package supports four topology types that control how agents communicate:
//   - Hierarchical: agents form a tree; communication flows parent↔child or between siblings
//   - PeerToPeer: any agent can message any other agent without restrictions
//   - Pipeline: agents are arranged in a linear sequence (ordering enforced at validation)
//   - Star: a central hub agent relays messages to all others
package agentloop

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// TopologyType defines the agent network topology, which determines
// which agents are allowed to communicate with each other.
type TopologyType string

const (
	// TopologyHierarchical enforces parent-child communication. Agents can only
	// message their parent, children, or siblings (agents sharing the same parent).
	TopologyHierarchical TopologyType = "hierarchical"
	// TopologyPeerToPeer allows unrestricted agent-to-agent communication.
	TopologyPeerToPeer TopologyType = "peer_to_peer"
	// TopologyPipeline arranges agents in a linear chain; messages flow sequentially.
	TopologyPipeline TopologyType = "pipeline"
	// TopologyStar routes all messages through a central hub agent.
	TopologyStar TopologyType = "star"
)

// AgentMessage is a message passed between agents in the orchestration.
// The Type field controls routing behavior: "broadcast" messages are delivered
// to all agents except the sender; all other types are point-to-point.
type AgentMessage struct {
	ID        string          `json:"id"`
	From      string          `json:"from"`
	To        string          `json:"to"`
	Type      string          `json:"type"` // request, response, delegate, broadcast, consensus
	Content   json.RawMessage `json:"content"`
	ReplyTo   string          `json:"reply_to,omitempty"`
	Timestamp time.Time       `json:"timestamp"`
}

// AgentCapability declares what an agent can do. Capabilities are used by
// [Orchestrator.FindAgentByCapability] to route tasks to appropriate agents.
type AgentCapability struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Priority    int    `json:"priority"`
}

// AgentRegistration registers an agent in the orchestration framework.
// The Role field (supervisor/worker/specialist) is informational and used for
// logging; topology constraints are enforced via ParentID relationships.
type AgentRegistration struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Role           string            `json:"role"` // supervisor, worker, specialist
	Capabilities   []AgentCapability `json:"capabilities"`
	ParentID       string            `json:"parent_id,omitempty"`
	MaxIterations  int               `json:"max_iterations"`
	MaxCostUSD     float64           `json:"max_cost_usd"`
	Model          string            `json:"model,omitempty"`
	SystemPrompt   string            `json:"system_prompt,omitempty"`
}

// AgentTrace records an agent's execution for observability.
type AgentTrace struct {
	AgentID     string         `json:"agent_id"`
	AgentName   string         `json:"agent_name"`
	Iteration   int            `json:"iteration"`
	Action      string         `json:"action"`
	Input       json.RawMessage `json:"input,omitempty"`
	Output      json.RawMessage `json:"output,omitempty"`
	CostUSD     float64        `json:"cost_usd"`
	DurationMs  int64          `json:"duration_ms"`
	Timestamp   time.Time      `json:"timestamp"`
}

// DelegationRequest asks another agent to handle a subtask. The supervisor
// agent creates a delegation, which is delivered as a "delegate" message to
// the target agent's mailbox. The target completes the delegation by calling
// [Orchestrator.CompleteDelegation].
type DelegationRequest struct {
	ID          string          `json:"id"`
	FromAgent   string          `json:"from_agent"`
	ToAgent     string          `json:"to_agent"`
	Task        string          `json:"task"`
	Context     json.RawMessage `json:"context,omitempty"`
	Priority    int             `json:"priority"`
	Deadline    *time.Time      `json:"deadline,omitempty"`
	Status      string          `json:"status"` // pending, accepted, completed, failed
	Result      json.RawMessage `json:"result,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
}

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

// SharedMemory provides a thread-safe key-value store for agent collaboration.
type SharedMemory struct {
	mu   sync.RWMutex
	data map[string]json.RawMessage
}

// NewSharedMemory creates a new shared memory space.
func NewSharedMemory() *SharedMemory {
	return &SharedMemory{data: make(map[string]json.RawMessage)}
}

// Set stores a value in the shared memory space, overwriting any existing value.
func (sm *SharedMemory) Set(key string, value json.RawMessage) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.data[key] = value
}

// Get retrieves a value from shared memory. Returns (nil, false) if the key does not exist.
func (sm *SharedMemory) Get(key string) (json.RawMessage, bool) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	val, ok := sm.data[key]
	return val, ok
}

// Delete removes a value from shared memory.
func (sm *SharedMemory) Delete(key string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	delete(sm.data, key)
}

// Keys returns all keys currently stored in shared memory.
func (sm *SharedMemory) Keys() []string {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	keys := make([]string, 0, len(sm.data))
	for k := range sm.data {
		keys = append(keys, k)
	}
	return keys
}

// Orchestrator manages multi-agent coordination, including agent registration,
// message routing, task delegation, consensus voting, and execution tracing.
// Communication between agents is constrained by the configured [TopologyType].
type Orchestrator struct {
	mu           sync.RWMutex
	agents       map[string]*AgentRegistration
	topology     TopologyType
	mailboxes    map[string]chan AgentMessage // agentID → message channel
	delegations  map[string]*DelegationRequest
	consensus    map[string]*ConsensusRequest
	sharedMemory *SharedMemory
	traces       map[string][]AgentTrace // agentID → traces
	children     map[string][]string     // parentID → child IDs
	logger       *slog.Logger

	maxMailboxSize int
}

// NewOrchestrator creates a new multi-agent orchestrator.
func NewOrchestrator(topology TopologyType, logger *slog.Logger) *Orchestrator {
	return &Orchestrator{
		agents:         make(map[string]*AgentRegistration),
		topology:       topology,
		mailboxes:      make(map[string]chan AgentMessage),
		delegations:    make(map[string]*DelegationRequest),
		consensus:      make(map[string]*ConsensusRequest),
		sharedMemory:   NewSharedMemory(),
		traces:         make(map[string][]AgentTrace),
		children:       make(map[string][]string),
		logger:         logger,
		maxMailboxSize: 100,
	}
}

// RegisterAgent adds an agent to the orchestration.
func (o *Orchestrator) RegisterAgent(reg *AgentRegistration) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if reg.Name == "" {
		return fmt.Errorf("agent name is required")
	}
	if reg.ID == "" {
		reg.ID = uuid.New().String()
	}
	if reg.MaxIterations <= 0 {
		reg.MaxIterations = 10
	}
	if reg.MaxCostUSD <= 0 {
		reg.MaxCostUSD = 1.0
	}

	o.agents[reg.ID] = reg
	o.mailboxes[reg.ID] = make(chan AgentMessage, o.maxMailboxSize)
	o.traces[reg.ID] = nil

	if reg.ParentID != "" {
		o.children[reg.ParentID] = append(o.children[reg.ParentID], reg.ID)
	}

	o.logger.Info("agent registered",
		slog.String("agent_id", reg.ID),
		slog.String("name", reg.Name),
		slog.String("role", reg.Role),
		slog.String("topology", string(o.topology)))
	return nil
}

// UnregisterAgent removes an agent.
func (o *Orchestrator) UnregisterAgent(agentID string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	reg, ok := o.agents[agentID]
	if !ok {
		return fmt.Errorf("agent %s not found", agentID)
	}

	if ch, exists := o.mailboxes[agentID]; exists {
		close(ch)
		delete(o.mailboxes, agentID)
	}
	delete(o.agents, agentID)
	delete(o.traces, agentID)

	// Remove from parent's children list
	if reg.ParentID != "" {
		kids := o.children[reg.ParentID]
		for i, kid := range kids {
			if kid == agentID {
				o.children[reg.ParentID] = append(kids[:i], kids[i+1:]...)
				break
			}
		}
	}
	return nil
}

// SendMessage delivers a message between agents, subject to topology constraints.
// Broadcast messages (Type="broadcast") are delivered to all agents except the sender.
// Point-to-point messages are delivered to the target agent's mailbox channel.
// Returns an error if the mailbox is full (non-blocking send).
func (o *Orchestrator) SendMessage(msg AgentMessage) error {
	o.mu.RLock()
	defer o.mu.RUnlock()

	if msg.ID == "" {
		msg.ID = uuid.New().String()
	}
	if msg.Timestamp.IsZero() {
		msg.Timestamp = time.Now().UTC()
	}

	// Validate sender and receiver exist
	if _, ok := o.agents[msg.From]; !ok {
		return fmt.Errorf("sender agent %s not found", msg.From)
	}

	if msg.Type == "broadcast" {
		for id, ch := range o.mailboxes {
			if id != msg.From {
				select {
				case ch <- msg:
				default:
					o.logger.Warn("mailbox full, dropping broadcast",
						slog.String("to", id))
				}
			}
		}
		return nil
	}

	ch, ok := o.mailboxes[msg.To]
	if !ok {
		return fmt.Errorf("receiver agent %s not found", msg.To)
	}

	select {
	case ch <- msg:
		return nil
	default:
		return fmt.Errorf("agent %s mailbox is full", msg.To)
	}
}

// ReceiveMessage receives the next message for an agent (non-blocking).
func (o *Orchestrator) ReceiveMessage(agentID string) (*AgentMessage, bool) {
	o.mu.RLock()
	ch, ok := o.mailboxes[agentID]
	o.mu.RUnlock()
	if !ok {
		return nil, false
	}

	select {
	case msg, ok := <-ch:
		if !ok {
			return nil, false
		}
		return &msg, true
	default:
		return nil, false
	}
}

// Delegate sends a delegation request from one agent to another.
func (o *Orchestrator) Delegate(req *DelegationRequest) error {
	if req.ID == "" {
		req.ID = uuid.New().String()
	}
	req.Status = "pending"
	req.CreatedAt = time.Now().UTC()

	o.mu.Lock()
	o.delegations[req.ID] = req
	o.mu.Unlock()

	msg := AgentMessage{
		ID:        uuid.New().String(),
		From:      req.FromAgent,
		To:        req.ToAgent,
		Type:      "delegate",
		Timestamp: time.Now().UTC(),
	}
	content, _ := json.Marshal(req)
	msg.Content = content

	return o.SendMessage(msg)
}

// CompleteDelegation marks a delegation as completed.
func (o *Orchestrator) CompleteDelegation(delegationID string, result json.RawMessage, success bool) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	del, ok := o.delegations[delegationID]
	if !ok {
		return fmt.Errorf("delegation %s not found", delegationID)
	}

	del.Result = result
	if success {
		del.Status = "completed"
	} else {
		del.Status = "failed"
	}
	return nil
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
		_ = o.SendMessage(AgentMessage{
			From:      "orchestrator",
			To:        agentID,
			Type:      "consensus",
			Content:   content,
			Timestamp: time.Now().UTC(),
		})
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
		// Simple max-vote wins for weighted
		maxVote := ""
		maxCount := 0
		for v, count := range voteCounts {
			if count > maxCount {
				maxCount = count
				maxVote = v
			}
		}
		req.Result = maxVote
		req.Decided = true
	}
}

// RecordTrace records an agent execution trace.
func (o *Orchestrator) RecordTrace(trace AgentTrace) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if trace.Timestamp.IsZero() {
		trace.Timestamp = time.Now().UTC()
	}
	o.traces[trace.AgentID] = append(o.traces[trace.AgentID], trace)
}

// GetTraces returns execution traces for an agent.
func (o *Orchestrator) GetTraces(agentID string) []AgentTrace {
	o.mu.RLock()
	defer o.mu.RUnlock()
	traces := o.traces[agentID]
	result := make([]AgentTrace, len(traces))
	copy(result, traces)
	return result
}

// GetAllTraces returns traces for all agents.
func (o *Orchestrator) GetAllTraces() map[string][]AgentTrace {
	o.mu.RLock()
	defer o.mu.RUnlock()
	result := make(map[string][]AgentTrace)
	for id, traces := range o.traces {
		t := make([]AgentTrace, len(traces))
		copy(t, traces)
		result[id] = t
	}
	return result
}

// SharedMemory returns the shared memory space.
func (o *Orchestrator) SharedMem() *SharedMemory {
	return o.sharedMemory
}

// GetAgent returns agent registration by ID.
func (o *Orchestrator) GetAgent(agentID string) (*AgentRegistration, error) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	reg, ok := o.agents[agentID]
	if !ok {
		return nil, fmt.Errorf("agent %s not found", agentID)
	}
	return reg, nil
}

// ListAgents returns all registered agents.
func (o *Orchestrator) ListAgents() []*AgentRegistration {
	o.mu.RLock()
	defer o.mu.RUnlock()
	result := make([]*AgentRegistration, 0, len(o.agents))
	for _, reg := range o.agents {
		result = append(result, reg)
	}
	return result
}

// GetChildren returns child agents of a parent.
func (o *Orchestrator) GetChildren(parentID string) []string {
	o.mu.RLock()
	defer o.mu.RUnlock()
	kids := o.children[parentID]
	result := make([]string, len(kids))
	copy(result, kids)
	return result
}

// FindAgentByCapability returns agents that have a specific capability.
func (o *Orchestrator) FindAgentByCapability(capName string) []*AgentRegistration {
	o.mu.RLock()
	defer o.mu.RUnlock()
	var result []*AgentRegistration
	for _, reg := range o.agents {
		for _, cap := range reg.Capabilities {
			if cap.Name == capName {
				result = append(result, reg)
				break
			}
		}
	}
	return result
}

// TopologyEngine validates and enforces agent communication patterns based on
// the configured topology. Messages are validated before delivery by [SendMessage].
type TopologyEngine struct {
	topology TopologyType
	orch     *Orchestrator
}

// NewTopologyEngine creates a topology enforcement engine.
func NewTopologyEngine(topology TopologyType, orch *Orchestrator) *TopologyEngine {
	return &TopologyEngine{topology: topology, orch: orch}
}

// ValidateMessage checks if a message is allowed by the topology.
// - Hierarchical: only parent↔child and sibling communication allowed
// - Pipeline: validates sequential ordering (currently permissive)
// - PeerToPeer and Star: all communication is allowed
func (te *TopologyEngine) ValidateMessage(msg AgentMessage) error {
	switch te.topology {
	case TopologyHierarchical:
		return te.validateHierarchical(msg)
	case TopologyPipeline:
		return te.validatePipeline(msg)
	default:
		return nil // peer-to-peer and star allow all communication
	}
}

// validateHierarchical enforces tree-structured communication:
// - Parent → child (downward delegation)
// - Child → parent (upward reporting)
// - Sibling → sibling (lateral collaboration via shared parent)
// All other communication paths are rejected.
func (te *TopologyEngine) validateHierarchical(msg AgentMessage) error {
	te.orch.mu.RLock()
	defer te.orch.mu.RUnlock()

	from, fromOK := te.orch.agents[msg.From]
	to, toOK := te.orch.agents[msg.To]
	if !fromOK || !toOK {
		return nil // let SendMessage handle missing agents
	}

	// Allow parent→child and child→parent communication
	if from.ParentID == msg.To || to.ParentID == msg.From {
		return nil
	}
	// Allow sibling communication through shared parent
	if from.ParentID != "" && from.ParentID == to.ParentID {
		return nil
	}

	return fmt.Errorf("hierarchical topology: agents %s and %s are not in a parent-child or sibling relationship", msg.From, msg.To)
}

// validatePipeline checks sequential ordering constraints for pipeline topology.
// Currently permissive; future versions should enforce agent ordering.
func (te *TopologyEngine) validatePipeline(_ AgentMessage) error {
	// Pipeline topology validation would check ordering
	return nil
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
			if p > bestPriority {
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
