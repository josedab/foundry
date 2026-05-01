package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/foundry-ai/foundry/internal/model"
)

// PostgresStore implements Store using PostgreSQL via pgx.
type PostgresStore struct {
	db *sql.DB
}

// NewPostgresStore connects to PostgreSQL.
func NewPostgresStore(connStr string) (*PostgresStore, error) {
	db, err := sql.Open("pgx", connStr)
	if err != nil {
		return nil, fmt.Errorf("connecting to postgres: %w", err)
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(3 * time.Minute)

	// Verify connectivity with a timeout
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("pinging postgres: %w", err)
	}

	return &PostgresStore{db: db}, nil
}

func (s *PostgresStore) Migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, MigrationsSQL)
	return err
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *PostgresStore) Close() error {
	return s.db.Close()
}

// postgresTxStore wraps a sql.Tx to implement StoreTx.
type postgresTxStore struct {
	tx *sql.Tx
}

func (s *PostgresStore) BeginTx(ctx context.Context) (StoreTx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("beginning transaction: %w", err)
	}
	return &postgresTxStore{tx: tx}, nil
}

func (ts *postgresTxStore) Commit() error   { return ts.tx.Commit() }
func (ts *postgresTxStore) Rollback() error { return ts.tx.Rollback() }

func (ts *postgresTxStore) Migrate(ctx context.Context) error {
	_, err := ts.tx.ExecContext(ctx, MigrationsSQL)
	return err
}

func (ts *postgresTxStore) Ping(ctx context.Context) error { return nil }
func (ts *postgresTxStore) Close() error                   { return nil }

func (ts *postgresTxStore) BeginTx(ctx context.Context) (StoreTx, error) {
	return nil, fmt.Errorf("nested transactions not supported")
}

func (ts *postgresTxStore) CreateWorkflow(ctx context.Context, wf *model.Workflow) error {
	def, err := json.Marshal(wf.Steps)
	if err != nil {
		return fmt.Errorf("marshaling steps: %w", err)
	}
	_, err = ts.tx.ExecContext(ctx,
		`INSERT INTO workflows (id, name, version, description, cost_budget, definition, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		wf.ID, wf.Name, wf.Version, wf.Description, wf.CostBudget, string(def), wf.CreatedAt, wf.UpdatedAt,
	)
	return err
}

func (ts *postgresTxStore) GetWorkflow(ctx context.Context, id string) (*model.Workflow, error) {
	wf := &model.Workflow{}
	var def string
	err := ts.tx.QueryRowContext(ctx,
		`SELECT id, name, version, description, cost_budget, definition, created_at, updated_at
		 FROM workflows WHERE id = $1`, id,
	).Scan(&wf.ID, &wf.Name, &wf.Version, &wf.Description, &wf.CostBudget, &def, &wf.CreatedAt, &wf.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(def), &wf.Steps); err != nil {
		return nil, fmt.Errorf("unmarshaling steps: %w", err)
	}
	return wf, nil
}

func (ts *postgresTxStore) ListWorkflows(ctx context.Context, limit, offset int) ([]*model.Workflow, error) {
	return nil, fmt.Errorf("ListWorkflows not supported in transaction")
}

func (ts *postgresTxStore) DeleteWorkflow(ctx context.Context, id string) error {
	result, err := ts.tx.ExecContext(ctx, `DELETE FROM workflows WHERE id = $1`, id)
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

func (ts *postgresTxStore) CountWorkflows(ctx context.Context) (int64, error) {
	var count int64
	err := ts.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM workflows`).Scan(&count)
	return count, err
}

func (ts *postgresTxStore) CreateExecution(ctx context.Context, exec *model.Execution) error {
	_, err := ts.tx.ExecContext(ctx,
		`INSERT INTO executions (id, workflow_id, status, total_cost, cost_budget, input, started_at, completed_at, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		exec.ID, exec.WorkflowID, string(exec.Status), exec.TotalCost, exec.CostBudget,
		nullableBytes(exec.Input), nullableTime(exec.StartedAt), nullableTime(exec.CompletedAt),
		exec.CreatedAt, exec.UpdatedAt,
	)
	return err
}

func (ts *postgresTxStore) GetExecution(ctx context.Context, id string) (*model.Execution, error) {
	exec := &model.Execution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := ts.tx.QueryRowContext(ctx,
		`SELECT id, workflow_id, status, total_cost, cost_budget, input, output, started_at, completed_at, created_at, updated_at
		 FROM executions WHERE id = $1`, id,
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

func (ts *postgresTxStore) UpdateExecution(ctx context.Context, exec *model.Execution) error {
	result, err := ts.tx.ExecContext(ctx,
		`UPDATE executions SET status=$1, total_cost=$2, output=$3, started_at=$4, completed_at=$5, updated_at=$6
		 WHERE id=$7 AND updated_at=$8`,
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

func (ts *postgresTxStore) ListExecutions(ctx context.Context, workflowID string, limit, offset int) ([]*model.Execution, error) {
	return nil, fmt.Errorf("ListExecutions not supported in transaction")
}

func (ts *postgresTxStore) ListRunningExecutions(ctx context.Context) ([]*model.Execution, error) {
	return nil, fmt.Errorf("ListRunningExecutions not supported in transaction")
}

func (ts *postgresTxStore) CountExecutions(ctx context.Context) (int64, error) {
	var count int64
	err := ts.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM executions`).Scan(&count)
	return count, err
}

func (ts *postgresTxStore) CreateStepExecution(ctx context.Context, se *model.StepExecution) error {
	_, err := ts.tx.ExecContext(ctx,
		`INSERT INTO step_executions (id, execution_id, step_id, status, attempt, actual_cost, input, error_message, started_at, completed_at, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		se.ID, se.ExecutionID, se.StepID, string(se.Status), se.Attempt, se.ActualCost,
		nullableBytes(se.Input), se.ErrorMessage,
		nullableTime(se.StartedAt), nullableTime(se.CompletedAt), se.CreatedAt, se.UpdatedAt,
	)
	return err
}

func (ts *postgresTxStore) GetStepExecution(ctx context.Context, id string) (*model.StepExecution, error) {
	se := &model.StepExecution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := ts.tx.QueryRowContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, input, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE id = $1`, id,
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

func (ts *postgresTxStore) GetStepExecutionByStepID(ctx context.Context, executionID, stepID string) (*model.StepExecution, error) {
	se := &model.StepExecution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := ts.tx.QueryRowContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, input, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE execution_id = $1 AND step_id = $2`, executionID, stepID,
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

func (ts *postgresTxStore) UpdateStepExecution(ctx context.Context, se *model.StepExecution) error {
	result, err := ts.tx.ExecContext(ctx,
		`UPDATE step_executions SET status=$1, attempt=$2, actual_cost=$3, output=$4, error_message=$5, started_at=$6, completed_at=$7, updated_at=$8
		 WHERE id=$9 AND updated_at=$10`,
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

func (ts *postgresTxStore) ListStepExecutions(ctx context.Context, executionID string) ([]*model.StepExecution, error) {
	rows, err := ts.tx.QueryContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE execution_id = $1 ORDER BY created_at ASC`, executionID,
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

func (s *PostgresStore) CreateWorkflow(ctx context.Context, wf *model.Workflow) error {
	def, err := json.Marshal(wf.Steps)
	if err != nil {
		return fmt.Errorf("marshaling steps: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO workflows (id, name, version, description, cost_budget, definition, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		wf.ID, wf.Name, wf.Version, wf.Description, wf.CostBudget, string(def), wf.CreatedAt, wf.UpdatedAt,
	)
	return err
}

func (s *PostgresStore) GetWorkflow(ctx context.Context, id string) (*model.Workflow, error) {
	wf := &model.Workflow{}
	var def string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, version, description, cost_budget, definition, created_at, updated_at
		 FROM workflows WHERE id = $1`, id,
	).Scan(&wf.ID, &wf.Name, &wf.Version, &wf.Description, &wf.CostBudget, &def, &wf.CreatedAt, &wf.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(def), &wf.Steps); err != nil {
		return nil, fmt.Errorf("unmarshaling steps: %w", err)
	}
	return wf, nil
}

func (s *PostgresStore) ListWorkflows(ctx context.Context, limit, offset int) ([]*model.Workflow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, version, description, cost_budget, definition, created_at, updated_at
		 FROM workflows ORDER BY created_at DESC LIMIT $1 OFFSET $2`, limit, offset,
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

func (s *PostgresStore) DeleteWorkflow(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM workflows WHERE id = $1`, id)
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

func (s *PostgresStore) CountWorkflows(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM workflows`).Scan(&count)
	return count, err
}

func (s *PostgresStore) CreateExecution(ctx context.Context, exec *model.Execution) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO executions (id, workflow_id, status, total_cost, cost_budget, input, started_at, completed_at, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		exec.ID, exec.WorkflowID, string(exec.Status), exec.TotalCost, exec.CostBudget,
		nullableBytes(exec.Input), nullableTime(exec.StartedAt), nullableTime(exec.CompletedAt),
		exec.CreatedAt, exec.UpdatedAt,
	)
	return err
}

func (s *PostgresStore) GetExecution(ctx context.Context, id string) (*model.Execution, error) {
	exec := &model.Execution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := s.db.QueryRowContext(ctx,
		`SELECT id, workflow_id, status, total_cost, cost_budget, input, output, started_at, completed_at, created_at, updated_at
		 FROM executions WHERE id = $1`, id,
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

func (s *PostgresStore) UpdateExecution(ctx context.Context, exec *model.Execution) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE executions SET status=$1, total_cost=$2, output=$3, started_at=$4, completed_at=$5, updated_at=$6
		 WHERE id=$7 AND updated_at=$8`,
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

func (s *PostgresStore) ListExecutions(ctx context.Context, workflowID string, limit, offset int) ([]*model.Execution, error) {
	var rows *sql.Rows
	var err error
	if workflowID == "" {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, workflow_id, status, total_cost, cost_budget, created_at, updated_at
			 FROM executions ORDER BY created_at DESC LIMIT $1 OFFSET $2`,
			limit, offset,
		)
	} else {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id, workflow_id, status, total_cost, cost_budget, created_at, updated_at
			 FROM executions WHERE workflow_id = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3`,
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

func (s *PostgresStore) CountExecutions(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM executions`).Scan(&count)
	return count, err
}

func (s *PostgresStore) ListRunningExecutions(ctx context.Context) ([]*model.Execution, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, workflow_id, status, total_cost, cost_budget, created_at, updated_at
		 FROM executions WHERE status = $1 ORDER BY created_at ASC`,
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

func (s *PostgresStore) CreateStepExecution(ctx context.Context, se *model.StepExecution) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO step_executions (id, execution_id, step_id, status, attempt, actual_cost, input, error_message, started_at, completed_at, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		se.ID, se.ExecutionID, se.StepID, string(se.Status), se.Attempt, se.ActualCost,
		nullableBytes(se.Input), se.ErrorMessage,
		nullableTime(se.StartedAt), nullableTime(se.CompletedAt), se.CreatedAt, se.UpdatedAt,
	)
	return err
}

func (s *PostgresStore) GetStepExecution(ctx context.Context, id string) (*model.StepExecution, error) {
	se := &model.StepExecution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := s.db.QueryRowContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, input, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE id = $1`, id,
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

func (s *PostgresStore) GetStepExecutionByStepID(ctx context.Context, executionID, stepID string) (*model.StepExecution, error) {
	se := &model.StepExecution{}
	var input, output sql.NullString
	var startedAt, completedAt sql.NullTime
	err := s.db.QueryRowContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, input, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE execution_id = $1 AND step_id = $2`, executionID, stepID,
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

func (s *PostgresStore) UpdateStepExecution(ctx context.Context, se *model.StepExecution) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE step_executions SET status=$1, attempt=$2, actual_cost=$3, output=$4, error_message=$5, started_at=$6, completed_at=$7, updated_at=$8
		 WHERE id=$9 AND updated_at=$10`,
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

func (s *PostgresStore) ListStepExecutions(ctx context.Context, executionID string) ([]*model.StepExecution, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, execution_id, step_id, status, attempt, actual_cost, output, error_message, started_at, completed_at, created_at, updated_at
		 FROM step_executions WHERE execution_id = $1 ORDER BY created_at ASC`, executionID,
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
