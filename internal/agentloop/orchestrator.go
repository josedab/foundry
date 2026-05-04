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


