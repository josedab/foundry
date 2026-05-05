// Package collaboration provides real-time multi-user collaboration
// features for workflow editing in the Foundry playground. It supports
// presence tracking (cursor positions), shared editing sessions, comment
// threads with resolution, and live synchronization between connected
// users via WebSocket or SSE.
//
// Typical usage involves creating a collaboration session for a
// playground workspace, then allowing multiple users to join, observe
// each other's cursor positions, and exchange comments on specific
// workflow steps or YAML regions.
package collaboration
