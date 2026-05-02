package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// PostgresStore implements Store using PostgreSQL via pgx.
type PostgresStore struct {
	db *sql.DB
	baseStore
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

	return &PostgresStore{
		db:        db,
		baseStore: baseStore{ex: db, ph: postgresPlaceholders},
	}, nil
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
	baseStore
}

func (s *PostgresStore) BeginTx(ctx context.Context) (StoreTx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("beginning transaction: %w", err)
	}
	return &postgresTxStore{
		tx:        tx,
		baseStore: baseStore{ex: tx, ph: postgresPlaceholders},
	}, nil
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
