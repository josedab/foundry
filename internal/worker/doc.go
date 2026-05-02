// Package worker provides typed worker pools for inference, IO, CPU,
// and human approval steps.
//
// Each pool has a configurable size and bounded task queue. The pool
// manager dispatches tasks to the appropriate pool based on step type.
package worker
