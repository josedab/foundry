// Package engine provides the workflow scheduler and executor with
// latency-aware step dispatch.
//
// The scheduler determines which steps are ready to run based on
// dependency resolution, while the executor manages step lifecycle
// including retries, state transitions, and handler invocation.
package engine
