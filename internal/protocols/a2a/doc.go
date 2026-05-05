// Package a2a implements Google's Agent-to-Agent (A2A) protocol for
// inter-agent communication via JSON-RPC 2.0. It provides both client
// and server capabilities including agent card discovery
// (/.well-known/agent.json), task lifecycle management (send, get,
// cancel), streaming subscriptions, and push notifications.
//
// A2A enables Foundry workflows to communicate with external AI agents
// using a standardized protocol, allowing multi-agent orchestration
// across organizational boundaries.
package a2a
