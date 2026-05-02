package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore implements Store using modernc.org/sqlite.
type SQLiteStore struct {
	db *sql.DB
	baseStore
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
	return &SQLiteStore{
		db:        db,
		baseStore: baseStore{ex: db, ph: sqlitePlaceholders},
	}, nil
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
	baseStore
}

func (s *SQLiteStore) BeginTx(ctx context.Context) (StoreTx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("beginning transaction: %w", err)
	}
	return &sqliteTxStore{
		tx:        tx,
		baseStore: baseStore{ex: tx, ph: sqlitePlaceholders},
	}, nil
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
