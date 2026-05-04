package store

import (
	"context"
	"database/sql"
	"fmt"
)

// dbStore provides shared Migrate, Ping, Close, and BeginTx implementations
// for concrete store types that wrap a *sql.DB.
type dbStore struct {
	db *sql.DB
	baseStore
	ph placeholderConverter
}

func (s *dbStore) Migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, MigrationsSQL)
	return err
}

func (s *dbStore) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *dbStore) Close() error {
	return s.db.Close()
}

func (s *dbStore) BeginTx(ctx context.Context) (StoreTx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("beginning transaction: %w", err)
	}
	return &txStore{
		tx:        tx,
		baseStore: baseStore{ex: tx, ph: s.ph},
	}, nil
}

// txStore provides shared transaction methods for both SQLite and PostgreSQL.
type txStore struct {
	tx *sql.Tx
	baseStore
}

func (ts *txStore) Commit() error   { return ts.tx.Commit() }
func (ts *txStore) Rollback() error { return ts.tx.Rollback() }

func (ts *txStore) Migrate(ctx context.Context) error {
	_, err := ts.tx.ExecContext(ctx, MigrationsSQL)
	return err
}

func (ts *txStore) Ping(_ context.Context) error { return nil }
func (ts *txStore) Close() error                 { return nil }

func (ts *txStore) BeginTx(_ context.Context) (StoreTx, error) {
	return nil, fmt.Errorf("nested transactions not supported")
}
