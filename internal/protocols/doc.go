// Package protocols contains implementations of agent communication
// protocols supported by Foundry. It currently includes two sub-packages:
//
//   - a2a: Google's Agent-to-Agent protocol for inter-agent task
//     management and streaming message exchange via JSON-RPC 2.0.
//   - mcp: Anthropic's Model Context Protocol for tool and resource
//     discovery, enabling workflow steps to access external tools,
//     data sources, and prompt templates.
package protocols
