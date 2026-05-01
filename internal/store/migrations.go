package store

// MigrationsSQL contains the DDL for both PostgreSQL and SQLite.
// The SQL is written to be compatible with both engines using standard SQL.
const MigrationsSQL = `
CREATE TABLE IF NOT EXISTS workflows (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    version     TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    cost_budget REAL NOT NULL DEFAULT 0,
    definition  TEXT NOT NULL,
    created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS executions (
    id          TEXT PRIMARY KEY,
    workflow_id TEXT NOT NULL REFERENCES workflows(id),
    status      TEXT NOT NULL DEFAULT 'pending',
    total_cost  REAL NOT NULL DEFAULT 0,
    cost_budget REAL NOT NULL DEFAULT 0,
    input       TEXT,
    output      TEXT,
    started_at  TIMESTAMP,
    completed_at TIMESTAMP,
    created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS step_executions (
    id            TEXT PRIMARY KEY,
    execution_id  TEXT NOT NULL REFERENCES executions(id),
    step_id       TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'pending',
    attempt       INTEGER NOT NULL DEFAULT 1,
    actual_cost   REAL NOT NULL DEFAULT 0,
    input         TEXT,
    output        TEXT,
    error_message TEXT NOT NULL DEFAULT '',
    started_at    TIMESTAMP,
    completed_at  TIMESTAMP,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_executions_workflow_id ON executions(workflow_id);
CREATE INDEX IF NOT EXISTS idx_step_executions_execution_id ON step_executions(execution_id);
CREATE INDEX IF NOT EXISTS idx_executions_status ON executions(status);
CREATE INDEX IF NOT EXISTS idx_step_executions_status ON step_executions(status);
CREATE UNIQUE INDEX IF NOT EXISTS idx_step_executions_exec_step ON step_executions(execution_id, step_id);
`
