package store

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore implements Store using modernc.org/sqlite.
type SQLiteStore struct {
	dbStore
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
		dbStore: dbStore{
			db:        db,
			baseStore: baseStore{ex: db, ph: sqlitePlaceholders},
			ph:        sqlitePlaceholders,
		},
	}, nil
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
