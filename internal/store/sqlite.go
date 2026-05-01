package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "modernc.org/sqlite"

	"github.com/foundry-ai/foundry/internal/model"
)

// SQLiteStore implements Store using modernc.org/sqlite.
type SQLiteStore struct {
	db *sql.DB
}

// NewSQLiteStore opens (or creates) a SQLite database.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("opening sqlite: %w", err)
	}
	// WAL mode for better concurrency.
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return nil, fmt.Errorf("setting WAL mode: %w", err)
	}
	db.SetMaxOpenConns(1)
	return &SQLiteStore{db: db}, nil
}

func (s *SQLiteStore) Migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, MigrationsSQL)
	return err
}

func (s *SQLiteStore) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

// sqliteTxStore wraps a sql.Tx to implement StoreTx.
type sqliteTxStore struct {
	tx *sql.Tx
}

func (s *SQLiteStore) BeginTx(ctx context.Context) (StoreTx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("beginning transaction: %w", err)
	}
	return &sqliteTxStore{tx: tx}, nil
}

func (ts *sqliteTxStore) Commit() error   { return ts.tx.Commit() }
func (ts *sqliteTxStore) Rollback() error { return ts.tx.Rollback() }

func (ts *sqliteTxStore) Migrate(ctx context.Context) error {
	_, err := ts.tx.ExecContext(ctx, MigrationsSQL)
	return err
}

func (ts *sqliteTxStore) Ping(ctx context.Context) error { return nil }
func (ts *sqliteTxStore) Close() error                   { return nil }

func (ts *sqliteTxStore) BeginTx(ctx context.Context) (StoreTx, error) {
	return nil, fmt.Errorf("nested transactions not supported")
}

func (ts *sqliteTxStore) CreateWorkflow(ctx context.Context, wf *model.Workflow) error {
	def, err := json.Marshal(wf.Steps)
	if err != nil {
		return fmt.Errorf("marshaling steps: %w", err)
	}
	_, err = ts.tx.ExecContext(ctx,
		`INSERT INTO workflows (id, name, version, description, cost_budget, definition, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		wf.ID, wf.Name, wf.Version, wf.Description, wf.CostBudget, string(def), wf.CreatedAt, wf.UpdatedAt,
	)
	return err
}

func (ts *sqliteTxStore) GetWorkflow(ctx context.Context, id string) (*model.Workflow, error) {
	wf := &model.Workflow{}
	var def string
	err := ts.tx.QueryRowContext(ctx,
		`SELECT id, name, version, description, cost_budget, definition, created_at, updated_at
		 FROM workflows WHERE id = ?`, id,
	).Scan(&wf.ID, &wf.Name, &wf.Version, &wf.Description, &wf.CostBudget, &def, &wf.CreatedAt, &wf.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(def), &wf.Steps); err != nil {
		return nil, fmt.Errorf("unmarshaling steps: %w", err)
	}
	return wf, nil
}

func (ts *sqliteTxStore) ListWorkflows(ctx context.Context, limit, offset int) ([]*model.Workflow, error) {
	return nil, fmt.Errorf("ListWorkflows not supported in transaction")
}

func (ts *sqliteTxStore) DeleteWorkflow(ctx context.Context, id string) error {
	result, err := ts.tx.ExecContext(ctx, `DELETE FROM workflows WHERE id = ?`, id)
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

func (ts *sqliteTxStore) CountWorkflows(ctx context.Context) (int64, error) {
	var count int64
	err := ts.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM workflows`).Scan(&count)
	return count, err
}

func (ts *sqliteTxStore) CreateExecution(ctx context.Context, exec *model.Execution) error {
	_, err := ts.tx.ExecContext(ctx,
		`INSERT INTO executions (id, workflow_id, status, total_cost, cost_budget, input, started_at, completed_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		exec.ID, exec.WorkflowID, string(exec.Status), exec.TotalCost, exec.CostBudget,
		nullableBytes(exec.Input), nullableTime(exec.StartedAt), nullableTime(exec.CompletedAt),
		exec.CreatedAt, exec.UpdatedAt,
	)
	return err
}

func (ts *sqliteTxStore) GetExecution(ctx context.Context, id string) (*model.Execution, error) {
	exec := &model.Execution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := ts.tx.QueryRowContext(ctx,
		`SELECT id, workflow_id, status, total_cost, cost_budget, input, output, started_at, completed_at, created_at, updated_at
		 FROM executions WHERE id = ?`, id,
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

func (ts *sqliteTxStore) UpdateExecution(ctx context.Context, exec *model.Execution) error {
	result, err := ts.tx.ExecContext(ctx,
		`UPDATE executions SET status=?, total_cost=?, output=?, started_at=?, completed_at=?, updated_at=?
		 WHERE id=? AND updated_at=?`,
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

func (ts *sqliteTxStore) ListExecutions(ctx context.Context, workflowID string, limit, offset int) ([]*model.Execution, error) {
	return nil, fmt.Errorf("ListExecutions not supported in transaction")
}

func (ts *sqliteTxStore) ListRunningExecutions(ctx context.Context) ([]*model.Execution, error) {
	return nil, fmt.Errorf("ListRunningExecutions not supported in transaction")
}

func (ts *sqliteTxStore) CountExecutions(ctx context.Context) (int64, error) {
	var count int64
	err := ts.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM executions`).Scan(&count)
	return count, err
}

func (ts *sqliteTxStore) CreateStepExecution(ctx context.Context, se *model.StepExecution) error {
	_, err := ts.tx.ExecContext(ctx,
		`INSERT INTO step_executions (id, execution_id, step_id, status, attempt, actual_cost, input, error_message, started_at, completed_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		se.ID, se.ExecutionID, se.StepID, string(se.Status), se.Attempt, se.ActualCost,
		nullableBytes(se.Input), se.ErrorMessage,
		nullableTime(se.StartedAt), nullableTime(se.CompletedAt), se.CreatedAt, se.UpdatedAt,
	)
	return err
}

func (ts *sqliteTxStore) GetStepExecution(ctx context.Context, id string) (*model.StepExecution, error) {
	se := &model.StepExecution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := ts.tx.QueryRowContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, input, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE id = ?`, id,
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

func (ts *sqliteTxStore) GetStepExecutionByStepID(ctx context.Context, executionID, stepID string) (*model.StepExecution, error) {
	se := &model.StepExecution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := ts.tx.QueryRowContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, input, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE execution_id = ? AND step_id = ?`, executionID, stepID,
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

func (ts *sqliteTxStore) UpdateStepExecution(ctx context.Context, se *model.StepExecution) error {
	result, err := ts.tx.ExecContext(ctx,
		`UPDATE step_executions SET status=?, attempt=?, actual_cost=?, output=?, error_message=?, started_at=?, completed_at=?, updated_at=?
		 WHERE id=? AND updated_at=?`,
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

func (ts *sqliteTxStore) ListStepExecutions(ctx context.Context, executionID string) ([]*model.StepExecution, error) {
	rows, err := ts.tx.QueryContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE execution_id = ? ORDER BY created_at ASC`, executionID,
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

func (s *SQLiteStore) CreateWorkflow(ctx context.Context, wf *model.Workflow) error {
	def, err := json.Marshal(wf.Steps)
	if err != nil {
		return fmt.Errorf("marshaling steps: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO workflows (id, name, version, description, cost_budget, definition, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		wf.ID, wf.Name, wf.Version, wf.Description, wf.CostBudget, string(def), wf.CreatedAt, wf.UpdatedAt,
	)
	return err
}

func (s *SQLiteStore) GetWorkflow(ctx context.Context, id string) (*model.Workflow, error) {
	wf := &model.Workflow{}
	var def string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, version, description, cost_budget, definition, created_at, updated_at
		 FROM workflows WHERE id = ?`, id,
	).Scan(&wf.ID, &wf.Name, &wf.Version, &wf.Description, &wf.CostBudget, &def, &wf.CreatedAt, &wf.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(def), &wf.Steps); err != nil {
		return nil, fmt.Errorf("unmarshaling steps: %w", err)
	}
	return wf, nil
}

func (s *SQLiteStore) ListWorkflows(ctx context.Context, limit, offset int) ([]*model.Workflow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, version, description, cost_budget, definition, created_at, updated_at
		 FROM workflows ORDER BY created_at DESC LIMIT ? OFFSET ?`, limit, offset,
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

func (s *SQLiteStore) DeleteWorkflow(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM workflows WHERE id = ?`, id)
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

func (s *SQLiteStore) CountWorkflows(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM workflows`).Scan(&count)
	return count, err
}

func (s *SQLiteStore) CreateExecution(ctx context.Context, exec *model.Execution) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO executions (id, workflow_id, status, total_cost, cost_budget, input, started_at, completed_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		exec.ID, exec.WorkflowID, string(exec.Status), exec.TotalCost, exec.CostBudget,
		nullableBytes(exec.Input), nullableTime(exec.StartedAt), nullableTime(exec.CompletedAt),
		exec.CreatedAt, exec.UpdatedAt,
	)
	return err
}

func (s *SQLiteStore) GetExecution(ctx context.Context, id string) (*model.Execution, error) {
	exec := &model.Execution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := s.db.QueryRowContext(ctx,
		`SELECT id, workflow_id, status, total_cost, cost_budget, input, output, started_at, completed_at, created_at, updated_at
		 FROM executions WHERE id = ?`, id,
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

func (s *SQLiteStore) UpdateExecution(ctx context.Context, exec *model.Execution) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE executions SET status=?, total_cost=?, output=?, started_at=?, completed_at=?, updated_at=?
		 WHERE id=? AND updated_at=?`,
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

func (s *SQLiteStore) ListExecutions(ctx context.Context, workflowID string, limit, offset int) ([]*model.Execution, error) {
	var rows *sql.Rows
	var err error
	if workflowID == "" {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, workflow_id, status, total_cost, cost_budget, created_at, updated_at
			 FROM executions ORDER BY created_at DESC LIMIT ? OFFSET ?`,
			limit, offset,
		)
	} else {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, workflow_id, status, total_cost, cost_budget, created_at, updated_at
			 FROM executions WHERE workflow_id = ? ORDER BY created_at DESC LIMIT ? OFFSET ?`,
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

func (s *SQLiteStore) CountExecutions(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM executions`).Scan(&count)
	return count, err
}

func (s *SQLiteStore) ListRunningExecutions(ctx context.Context) ([]*model.Execution, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, workflow_id, status, total_cost, cost_budget, created_at, updated_at
		 FROM executions WHERE status = ? ORDER BY created_at ASC`,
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

func (s *SQLiteStore) CreateStepExecution(ctx context.Context, se *model.StepExecution) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO step_executions (id, execution_id, step_id, status, attempt, actual_cost, input, error_message, started_at, completed_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		se.ID, se.ExecutionID, se.StepID, string(se.Status), se.Attempt, se.ActualCost,
		nullableBytes(se.Input), se.ErrorMessage,
		nullableTime(se.StartedAt), nullableTime(se.CompletedAt), se.CreatedAt, se.UpdatedAt,
	)
	return err
}

func (s *SQLiteStore) GetStepExecution(ctx context.Context, id string) (*model.StepExecution, error) {
	se := &model.StepExecution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := s.db.QueryRowContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, input, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE id = ?`, id,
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

func (s *SQLiteStore) GetStepExecutionByStepID(ctx context.Context, executionID, stepID string) (*model.StepExecution, error) {
	se := &model.StepExecution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := s.db.QueryRowContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, input, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE execution_id = ? AND step_id = ?`, executionID, stepID,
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

func (s *SQLiteStore) UpdateStepExecution(ctx context.Context, se *model.StepExecution) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE step_executions SET status=?, attempt=?, actual_cost=?, output=?, error_message=?, started_at=?, completed_at=?, updated_at=?
		 WHERE id=? AND updated_at=?`,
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

func (s *SQLiteStore) ListStepExecutions(ctx context.Context, executionID string) ([]*model.StepExecution, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE execution_id = ? ORDER BY created_at ASC`, executionID,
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

// helpers

func nullableBytes(b []byte) interface{} {
	if b == nil {
		return nil
	}
	return string(b)
}

func nullableTime(t *time.Time) interface{} {
	if t == nil {
		return nil
	}
	return *t
}
