// Package dag provides directed acyclic graph construction, cycle detection, and dependency resolution.
package dag

import (
	"fmt"
	"sync"

	"github.com/foundry-ai/foundry/internal/model"
)

// Node represents a node in the execution graph.
type Node struct {
	Step         *model.Step
	Status       model.StepStatus
	Dependencies []string // Step IDs this node depends on
	Dependents   []string // Step IDs that depend on this node
	Outputs      map[string]interface{}
	mu           sync.RWMutex
}

// SetStatus updates the node status thread-safely.
func (n *Node) SetStatus(status model.StepStatus) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.Status = status
}

// GetStatus returns the current status thread-safely.
func (n *Node) GetStatus() model.StepStatus {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.Status
}

// SetOutputs sets the node outputs thread-safely.
func (n *Node) SetOutputs(outputs map[string]interface{}) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.Outputs = outputs
}

// GetOutputs returns node outputs thread-safely.
func (n *Node) GetOutputs() map[string]interface{} {
	n.mu.RLock()
	defer n.mu.RUnlock()
	result := make(map[string]interface{}, len(n.Outputs))
	for k, v := range n.Outputs {
		result[k] = v
	}
	return result
}

// Graph represents an execution DAG.
type Graph struct {
	Nodes map[string]*Node
	mu    sync.RWMutex
}

// NewGraph creates a new empty graph.
func NewGraph() *Graph {
	return &Graph{
		Nodes: make(map[string]*Node),
	}
}

// BuildFromWorkflow constructs a graph from a workflow definition.
func BuildFromWorkflow(wf *model.Workflow) (*Graph, error) {
	g := NewGraph()

	// Add all nodes
	for i := range wf.Steps {
		step := &wf.Steps[i]
		node := &Node{
			Step:         step,
			Status:       model.StepPending,
			Dependencies: make([]string, len(step.Dependencies)),
			Dependents:   make([]string, 0),
		}
		copy(node.Dependencies, step.Dependencies)
		g.Nodes[step.ID] = node
	}

	// Build reverse dependency edges (dependents)
	for _, node := range g.Nodes {
		for _, depID := range node.Dependencies {
			depNode, exists := g.Nodes[depID]
			if !exists {
				return nil, fmt.Errorf("step '%s' depends on unknown step '%s'", node.Step.ID, depID)
			}
			depNode.Dependents = append(depNode.Dependents, node.Step.ID)
		}
	}

	// Detect cycles
	if err := g.DetectCycles(); err != nil {
		return nil, err
	}

	return g, nil
}

// DetectCycles checks the graph for cycles using DFS.
func (g *Graph) DetectCycles() error {
	const (
		white = 0 // unvisited
		gray  = 1 // in current path
		black = 2 // fully processed
	)

	colors := make(map[string]int, len(g.Nodes))
	for id := range g.Nodes {
		colors[id] = white
	}

	var dfs func(nodeID string) error
	dfs = func(nodeID string) error {
		colors[nodeID] = gray

		node := g.Nodes[nodeID]
		for _, depID := range node.Dependents {
			switch colors[depID] {
			case gray:
				return fmt.Errorf("cycle detected: %s -> %s", nodeID, depID)
			case white:
				if err := dfs(depID); err != nil {
					return err
				}
			}
		}

		colors[nodeID] = black
		return nil
	}

	for id := range g.Nodes {
		if colors[id] == white {
			if err := dfs(id); err != nil {
				return err
			}
		}
	}

	return nil
}

// ReadySteps returns all steps whose dependencies are satisfied and that are still pending.
func (g *Graph) ReadySteps() []*Node {
	g.mu.RLock()
	defer g.mu.RUnlock()

	var ready []*Node
	for _, node := range g.Nodes {
		if node.GetStatus() != model.StepPending {
			continue
		}
		if g.areDependenciesSatisfied(node) {
			ready = append(ready, node)
		}
	}
	return ready
}

// areDependenciesSatisfied checks if all dependencies of a node are completed or skipped.
func (g *Graph) areDependenciesSatisfied(node *Node) bool {
	for _, depID := range node.Dependencies {
		depNode, exists := g.Nodes[depID]
		if !exists {
			return false
		}
		status := depNode.GetStatus()
		if status != model.StepCompleted && status != model.StepSkipped {
			return false
		}
	}
	return true
}

// isTerminal returns true if the step status is a terminal state.
func isTerminal(status model.StepStatus) bool {
	switch status {
	case model.StepCompleted, model.StepFailed, model.StepSkipped, model.StepCancelled:
		return true
	}
	return false
}

// IsComplete returns true if all nodes are in a terminal state.
func (g *Graph) IsComplete() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()

	for _, node := range g.Nodes {
		if !isTerminal(node.GetStatus()) {
			return false
		}
	}
	return true
}

// HasFailures returns true if any node has failed.
func (g *Graph) HasFailures() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()

	for _, node := range g.Nodes {
		if node.GetStatus() == model.StepFailed {
			return true
		}
	}
	return false
}

// GetNode returns a node by step ID.
func (g *Graph) GetNode(stepID string) (*Node, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	node, ok := g.Nodes[stepID]
	return node, ok
}

// TopologicalOrder returns nodes in a valid execution order.
func (g *Graph) TopologicalOrder() []string {
	g.mu.RLock()
	defer g.mu.RUnlock()

	inDegree := make(map[string]int, len(g.Nodes))
	for id, node := range g.Nodes {
		inDegree[id] = len(node.Dependencies)
	}

	var queue []string
	for id, degree := range inDegree {
		if degree == 0 {
			queue = append(queue, id)
		}
	}

	var order []string
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		order = append(order, current)

		node := g.Nodes[current]
		for _, depID := range node.Dependents {
			inDegree[depID]--
			if inDegree[depID] == 0 {
				queue = append(queue, depID)
			}
		}
	}

	return order
}

// StepOutputs returns all completed step outputs indexed by step ID.
func (g *Graph) StepOutputs() map[string]map[string]interface{} {
	g.mu.RLock()
	defer g.mu.RUnlock()

	result := make(map[string]map[string]interface{})
	for id, node := range g.Nodes {
		outputs := node.GetOutputs()
		if len(outputs) > 0 {
			result[id] = outputs
		}
	}
	return result
}
