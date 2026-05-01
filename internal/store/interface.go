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
	// Migrations
	Migrate(ctx context.Context) error

	// Workflows
	CreateWorkflow(ctx context.Context, wf *model.Workflow) error
	GetWorkflow(ctx context.Context, id string) (*model.Workflow, error)
	ListWorkflows(ctx context.Context, limit, offset int) ([]*model.Workflow, error)
	DeleteWorkflow(ctx context.Context, id string) error
	CountWorkflows(ctx context.Context) (int64, error)

	// Executions
	CreateExecution(ctx context.Context, exec *model.Execution) error
	GetExecution(ctx context.Context, id string) (*model.Execution, error)
	UpdateExecution(ctx context.Context, exec *model.Execution) error
	ListExecutions(ctx context.Context, workflowID string, limit, offset int) ([]*model.Execution, error)
	ListRunningExecutions(ctx context.Context) ([]*model.Execution, error)
	CountExecutions(ctx context.Context) (int64, error)

	// Step Executions
	CreateStepExecution(ctx context.Context, se *model.StepExecution) error
	GetStepExecution(ctx context.Context, id string) (*model.StepExecution, error)
	GetStepExecutionByStepID(ctx context.Context, executionID, stepID string) (*model.StepExecution, error)
	UpdateStepExecution(ctx context.Context, se *model.StepExecution) error
	ListStepExecutions(ctx context.Context, executionID string) ([]*model.StepExecution, error)

	// Transactions
	BeginTx(ctx context.Context) (StoreTx, error)

	// Health
	Ping(ctx context.Context) error
	Close() error
}
