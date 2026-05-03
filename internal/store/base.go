package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
)

// defaultQueryTimeout is the maximum duration for a single database query.
const defaultQueryTimeout = 5 * time.Second

// queryCtx wraps a context with a per-query deadline to prevent unbounded
// database operations.
func queryCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, defaultQueryTimeout)
}

// placeholderConverter converts SQL queries with ? placeholders to the
// dialect-specific format. SQLite uses ? as-is; PostgreSQL uses $1, $2, etc.
type placeholderConverter func(query string) string

func sqlitePlaceholders(query string) string { return query }

func postgresPlaceholders(query string) string {
	var b strings.Builder
	n := 1
	for i := 0; i < len(query); i++ {
		if query[i] == '?' {
			fmt.Fprintf(&b, "$%d", n)
			n++
		} else {
			b.WriteByte(query[i])
		}
	}
	return b.String()
}

// dbExecutor abstracts *sql.DB and *sql.Tx so that CRUD methods can be shared.
type dbExecutor interface {
	ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row
}

// baseStore contains the shared CRUD logic for both store and transaction types.
type baseStore struct {
	ex dbExecutor
	ph placeholderConverter
}

func (b *baseStore) CreateWorkflow(ctx context.Context, wf *model.Workflow) error {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	def, err := json.Marshal(wf.Steps)
	if err != nil {
		return fmt.Errorf("marshaling steps: %w", err)
	}
	_, err = b.ex.ExecContext(ctx,
		b.ph(`INSERT INTO workflows (id, name, version, description, cost_budget, definition, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`),
		wf.ID, wf.Name, wf.Version, wf.Description, wf.CostBudget, string(def), wf.CreatedAt, wf.UpdatedAt,
	)
	return err
}

func (b *baseStore) GetWorkflow(ctx context.Context, id string) (*model.Workflow, error) {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	wf := &model.Workflow{}
	var def string
	err := b.ex.QueryRowContext(ctx,
		b.ph(`SELECT id, name, version, description, cost_budget, definition, created_at, updated_at
		 FROM workflows WHERE id = ?`), id,
	).Scan(&wf.ID, &wf.Name, &wf.Version, &wf.Description, &wf.CostBudget, &def, &wf.CreatedAt, &wf.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(def), &wf.Steps); err != nil {
		return nil, fmt.Errorf("unmarshaling steps: %w", err)
	}
	return wf, nil
}

func (b *baseStore) ListWorkflows(ctx context.Context, limit, offset int) ([]*model.Workflow, error) {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	rows, err := b.ex.QueryContext(ctx,
		b.ph(`SELECT id, name, version, description, cost_budget, definition, created_at, updated_at
		 FROM workflows ORDER BY created_at DESC LIMIT ? OFFSET ?`), limit, offset,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var workflows []*model.Workflow
	for rows.Next() {
		wf := &model.Workflow{}
		var def string
		if err := rows.Scan(&wf.ID, &wf.Name, &wf.Version, &wf.Description, &wf.CostBudget, &def, &wf.CreatedAt, &wf.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(def), &wf.Steps); err != nil {
			return nil, err
		}
		workflows = append(workflows, wf)
	}
	return workflows, rows.Err()
}

func (b *baseStore) DeleteWorkflow(ctx context.Context, id string) error {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	result, err := b.ex.ExecContext(ctx, b.ph(`DELETE FROM workflows WHERE id = ?`), id)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("workflow %s not found", id)
	}
	return nil
}

func (b *baseStore) CountWorkflows(ctx context.Context) (int64, error) {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	var count int64
	err := b.ex.QueryRowContext(ctx, `SELECT COUNT(*) FROM workflows`).Scan(&count)
	return count, err
}

func (b *baseStore) CreateExecution(ctx context.Context, exec *model.Execution) error {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	_, err := b.ex.ExecContext(ctx,
		b.ph(`INSERT INTO executions (id, workflow_id, status, total_cost, cost_budget, input, started_at, completed_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		exec.ID, exec.WorkflowID, string(exec.Status), exec.TotalCost, exec.CostBudget,
		nullableBytes(exec.Input), nullableTime(exec.StartedAt), nullableTime(exec.CompletedAt),
		exec.CreatedAt, exec.UpdatedAt,
	)
	return err
}

func (b *baseStore) GetExecution(ctx context.Context, id string) (*model.Execution, error) {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	exec := &model.Execution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := b.ex.QueryRowContext(ctx,
		b.ph(`SELECT id, workflow_id, status, total_cost, cost_budget, input, output, started_at, completed_at, created_at, updated_at
		 FROM executions WHERE id = ?`), id,
	).Scan(&exec.ID, &exec.WorkflowID, &exec.Status, &exec.TotalCost, &exec.CostBudget,
		&input, &output, &startedAt, &completedAt, &exec.CreatedAt, &exec.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if input.Valid {
		exec.Input = []byte(input.String)
	}
	if output.Valid {
		exec.Output = []byte(output.String)
	}
	if startedAt.Valid {
		exec.StartedAt = &startedAt.Time
	}
	if completedAt.Valid {
		exec.CompletedAt = &completedAt.Time
	}
	return exec, nil
}

func (b *baseStore) UpdateExecution(ctx context.Context, exec *model.Execution) error {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	result, err := b.ex.ExecContext(ctx,
		b.ph(`UPDATE executions SET status=?, total_cost=?, output=?, started_at=?, completed_at=?, updated_at=?
		 WHERE id=? AND updated_at=?`),
		string(exec.Status), exec.TotalCost, nullableBytes(exec.Output),
		nullableTime(exec.StartedAt), nullableTime(exec.CompletedAt), exec.UpdatedAt, exec.ID, exec.PreviousUpdatedAt(),
	)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrConcurrentModification
	}
	exec.ResetOptimisticLock()
	return nil
}

func (b *baseStore) ListExecutions(ctx context.Context, workflowID string, limit, offset int) ([]*model.Execution, error) {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	var rows *sql.Rows
	var err error
	if workflowID == "" {
		rows, err = b.ex.QueryContext(ctx,
			b.ph(`SELECT id, workflow_id, status, total_cost, cost_budget, created_at, updated_at
			 FROM executions ORDER BY created_at DESC LIMIT ? OFFSET ?`),
			limit, offset,
		)
	} else {
		rows, err = b.ex.QueryContext(ctx,
			b.ph(`SELECT id, workflow_id, status, total_cost, cost_budget, created_at, updated_at
			 FROM executions WHERE workflow_id = ? ORDER BY created_at DESC LIMIT ? OFFSET ?`),
			workflowID, limit, offset,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var execs []*model.Execution
	for rows.Next() {
		exec := &model.Execution{}
		if err := rows.Scan(&exec.ID, &exec.WorkflowID, &exec.Status, &exec.TotalCost, &exec.CostBudget, &exec.CreatedAt, &exec.UpdatedAt); err != nil {
			return nil, err
		}
		execs = append(execs, exec)
	}
	return execs, rows.Err()
}

func (b *baseStore) CountExecutions(ctx context.Context) (int64, error) {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	var count int64
	err := b.ex.QueryRowContext(ctx, `SELECT COUNT(*) FROM executions`).Scan(&count)
	return count, err
}

func (b *baseStore) ListRunningExecutions(ctx context.Context) ([]*model.Execution, error) {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	rows, err := b.ex.QueryContext(ctx,
		b.ph(`SELECT id, workflow_id, status, total_cost, cost_budget, created_at, updated_at
		 FROM executions WHERE status = ? ORDER BY created_at ASC`),
		string(model.ExecutionRunning),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var execs []*model.Execution
	for rows.Next() {
		exec := &model.Execution{}
		if err := rows.Scan(&exec.ID, &exec.WorkflowID, &exec.Status, &exec.TotalCost, &exec.CostBudget, &exec.CreatedAt, &exec.UpdatedAt); err != nil {
			return nil, err
		}
		execs = append(execs, exec)
	}
	return execs, rows.Err()
}

func (b *baseStore) CreateStepExecution(ctx context.Context, se *model.StepExecution) error {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	_, err := b.ex.ExecContext(ctx,
		b.ph(`INSERT INTO step_executions (id, execution_id, step_id, status, attempt, actual_cost, input, error_message, started_at, completed_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		se.ID, se.ExecutionID, se.StepID, string(se.Status), se.Attempt, se.ActualCost,
		nullableBytes(se.Input), se.ErrorMessage,
		nullableTime(se.StartedAt), nullableTime(se.CompletedAt), se.CreatedAt, se.UpdatedAt,
	)
	return err
}

func (b *baseStore) GetStepExecution(ctx context.Context, id string) (*model.StepExecution, error) {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	se := &model.StepExecution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := b.ex.QueryRowContext(ctx,
		b.ph(`SELECT id, execution_id, step_id, status, attempt, actual_cost, input, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE id = ?`), id,
	).Scan(&se.ID, &se.ExecutionID, &se.StepID, &se.Status, &se.Attempt, &se.ActualCost,
		&input, &output, &se.ErrorMessage, &startedAt, &completedAt, &se.CreatedAt, &se.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if input.Valid {
		se.Input = []byte(input.String)
	}
	if output.Valid {
		se.Output = []byte(output.String)
	}
	if startedAt.Valid {
		se.StartedAt = &startedAt.Time
	}
	if completedAt.Valid {
		se.CompletedAt = &completedAt.Time
	}
	return se, nil
}

func (b *baseStore) GetStepExecutionByStepID(ctx context.Context, executionID, stepID string) (*model.StepExecution, error) {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	se := &model.StepExecution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := b.ex.QueryRowContext(ctx,
		b.ph(`SELECT id, execution_id, step_id, status, attempt, actual_cost, input, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE execution_id = ? AND step_id = ?`), executionID, stepID,
	).Scan(&se.ID, &se.ExecutionID, &se.StepID, &se.Status, &se.Attempt, &se.ActualCost,
		&input, &output, &se.ErrorMessage, &startedAt, &completedAt, &se.CreatedAt, &se.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if input.Valid {
		se.Input = []byte(input.String)
	}
	if output.Valid {
		se.Output = []byte(output.String)
	}
	if startedAt.Valid {
		se.StartedAt = &startedAt.Time
	}
	if completedAt.Valid {
		se.CompletedAt = &completedAt.Time
	}
	return se, nil
}

func (b *baseStore) UpdateStepExecution(ctx context.Context, se *model.StepExecution) error {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	result, err := b.ex.ExecContext(ctx,
		b.ph(`UPDATE step_executions SET status=?, attempt=?, actual_cost=?, output=?, error_message=?, started_at=?, completed_at=?, updated_at=?
		 WHERE id=? AND updated_at=?`),
		string(se.Status), se.Attempt, se.ActualCost, nullableBytes(se.Output), se.ErrorMessage,
		nullableTime(se.StartedAt), nullableTime(se.CompletedAt), se.UpdatedAt, se.ID, se.PreviousUpdatedAt(),
	)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrConcurrentModification
	}
	se.ResetOptimisticLock()
	return nil
}

func (b *baseStore) ListStepExecutions(ctx context.Context, executionID string) ([]*model.StepExecution, error) {
	ctx, cancel := queryCtx(ctx)
	defer cancel()
	rows, err := b.ex.QueryContext(ctx,
		b.ph(`SELECT id, execution_id, step_id, status, attempt, actual_cost, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE execution_id = ? ORDER BY created_at ASC`), executionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var steps []*model.StepExecution
	for rows.Next() {
		se := &model.StepExecution{}
		var output sql.NullString
		var startedAt, completedAt sql.NullTime
		if err := rows.Scan(&se.ID, &se.ExecutionID, &se.StepID, &se.Status, &se.Attempt, &se.ActualCost,
			&output, &se.ErrorMessage, &startedAt, &completedAt, &se.CreatedAt, &se.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if output.Valid {
			se.Output = []byte(output.String)
		}
		if startedAt.Valid {
			se.StartedAt = &startedAt.Time
		}
		if completedAt.Valid {
			se.CompletedAt = &completedAt.Time
		}
		steps = append(steps, se)
	}
	return steps, rows.Err()
}
