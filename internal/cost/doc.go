// Package cost provides per-workflow cost tracking and budget enforcement.
//
// It records inference costs per execution step and terminates workflows
// that exceed their declared cost budget.
package cost
