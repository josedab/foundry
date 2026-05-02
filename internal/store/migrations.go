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

CREATE TABLE IF NOT EXISTS checkpoints (
    id            TEXT PRIMARY KEY,
    execution_id  TEXT NOT NULL,
    workflow_id   TEXT NOT NULL,
    step_states   TEXT NOT NULL DEFAULT '{}',
    step_outputs  TEXT NOT NULL DEFAULT '{}',
    total_cost    REAL NOT NULL DEFAULT 0,
    metadata      TEXT NOT NULL DEFAULT '{}',
    sequence_num  INTEGER NOT NULL DEFAULT 0,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_checkpoints_execution_id ON checkpoints(execution_id);
CREATE INDEX IF NOT EXISTS idx_checkpoints_sequence ON checkpoints(execution_id, sequence_num);

CREATE TABLE IF NOT EXISTS schedules (
    id            TEXT PRIMARY KEY,
    workflow_id   TEXT NOT NULL REFERENCES workflows(id),
    cron_expr     TEXT NOT NULL,
    timezone      TEXT NOT NULL DEFAULT 'UTC',
    enabled       BOOLEAN NOT NULL DEFAULT TRUE,
    overlap_policy TEXT NOT NULL DEFAULT 'skip',
    catch_up      BOOLEAN NOT NULL DEFAULT FALSE,
    last_run_at   TIMESTAMP,
    next_run_at   TIMESTAMP,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_schedules_next_run ON schedules(next_run_at);
CREATE INDEX IF NOT EXISTS idx_schedules_workflow ON schedules(workflow_id);

CREATE TABLE IF NOT EXISTS guardrail_violations (
    id            TEXT PRIMARY KEY,
    execution_id  TEXT NOT NULL,
    step_id       TEXT NOT NULL,
    guardrail_type TEXT NOT NULL,
    severity      TEXT NOT NULL,
    message       TEXT NOT NULL DEFAULT '',
    phase         TEXT NOT NULL DEFAULT 'pre',
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_guardrail_violations_execution ON guardrail_violations(execution_id);

CREATE TABLE IF NOT EXISTS namespaces (
    id                  TEXT PRIMARY KEY,
    name                TEXT NOT NULL UNIQUE,
    api_key             TEXT,
    max_concurrent_execs INTEGER NOT NULL DEFAULT 10,
    max_cost_budget     REAL NOT NULL DEFAULT 100.0,
    max_workflows       INTEGER NOT NULL DEFAULT 100,
    rate_limit_rpm      INTEGER NOT NULL DEFAULT 60,
    enabled             BOOLEAN NOT NULL DEFAULT TRUE,
    created_at          TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at          TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_namespaces_name ON namespaces(name);
`
