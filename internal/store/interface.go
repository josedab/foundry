// Package store defines the storage interface and provides SQLite and PostgreSQL backends.
package store

import (
	"context"
	"errors"

	"github.com/foundry-ai/foundry/internal/model"
)

// ErrConcurrentModification is returned when an optimistic locking conflict is detected.
var ErrConcurrentModification = errors.New("concurrent modification detected")

// StoreTx extends Store with transaction control methods.
type StoreTx interface {
	Store
	Commit() error
	Rollback() error
}

// Store abstracts the persistence layer so both PostgreSQL and SQLite
// can implement it.
type Store interface {
	// Migrate applies all pending database schema migrations. It is safe to call
	// on every startup; migrations use IF NOT EXISTS to avoid re-application.
	Migrate(ctx context.Context) error

	// CreateWorkflow persists a new workflow definition. Returns an error if a
	// workflow with the same ID already exists.
	CreateWorkflow(ctx context.Context, wf *model.Workflow) error
	// GetWorkflow retrieves a workflow by ID. Returns an error if not found.
	GetWorkflow(ctx context.Context, id string) (*model.Workflow, error)
	// ListWorkflows returns a paginated list of workflow definitions ordered by
	// creation time. limit and offset control pagination.
	ListWorkflows(ctx context.Context, limit, offset int) ([]*model.Workflow, error)
	// DeleteWorkflow removes a workflow definition by ID. Returns an error if not found.
	DeleteWorkflow(ctx context.Context, id string) error
	// CountWorkflows returns the total number of stored workflow definitions.
	CountWorkflows(ctx context.Context) (int64, error)

	// CreateExecution persists a new execution record. Returns an error if an
	// execution with the same ID already exists.
	CreateExecution(ctx context.Context, exec *model.Execution) error
	// GetExecution retrieves an execution by ID, including its current status
	// and cost data. Returns an error if not found.
	GetExecution(ctx context.Context, id string) (*model.Execution, error)
	// UpdateExecution persists changes to an existing execution. Uses optimistic
	// locking via UpdatedAt; returns ErrConcurrentModification on conflict.
	UpdateExecution(ctx context.Context, exec *model.Execution) error
	// ListExecutions returns a paginated list of executions for a given workflow.
	// Pass an empty workflowID to list across all workflows.
	ListExecutions(ctx context.Context, workflowID string, limit, offset int) ([]*model.Execution, error)
	// ListRunningExecutions returns all executions with status "running" or
	// "pending", used by the scheduler to resume work after a restart.
	ListRunningExecutions(ctx context.Context) ([]*model.Execution, error)
	// CountExecutions returns the total number of stored executions.
	CountExecutions(ctx context.Context) (int64, error)

	// CreateStepExecution persists a new step execution record.
	CreateStepExecution(ctx context.Context, se *model.StepExecution) error
	// GetStepExecution retrieves a step execution by its unique ID.
	GetStepExecution(ctx context.Context, id string) (*model.StepExecution, error)
	// GetStepExecutionByStepID retrieves a step execution by its logical step ID
	// within a given execution. Returns an error if not found.
	GetStepExecutionByStepID(ctx context.Context, executionID, stepID string) (*model.StepExecution, error)
	// UpdateStepExecution persists changes to an existing step execution. Uses
	// optimistic locking via UpdatedAt; returns ErrConcurrentModification on conflict.
	UpdateStepExecution(ctx context.Context, se *model.StepExecution) error
	// ListStepExecutions returns all step executions belonging to a given execution,
	// ordered by creation time.
	ListStepExecutions(ctx context.Context, executionID string) ([]*model.StepExecution, error)

	// BeginTx starts a new database transaction and returns a StoreTx that wraps
	// this Store with Commit/Rollback capabilities.
	BeginTx(ctx context.Context) (StoreTx, error)

	// Ping verifies the database connection is alive. Returns nil on success or
	// an error describing the connectivity failure.
	Ping(ctx context.Context) error
	// Close releases database resources (connection pool, file handles). Must be
	// called during graceful shutdown.
	Close() error
}
