// Package mcp implements Anthropic's Model Context Protocol (MCP) for
// tool and resource access via JSON-RPC 2.0. It provides client
// capabilities for connecting to MCP servers, discovering available
// tools and resources, and invoking them as workflow steps.
//
// Supported MCP methods include initialize, tools/list, tools/call,
// resources/list, resources/read, prompts/list, prompts/get, and ping.
// This allows Foundry workflows to seamlessly integrate external tool
// providers and data sources through the MCP standard.
package mcp
