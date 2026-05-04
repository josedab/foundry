package agentloop

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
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
