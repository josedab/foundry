// Package store defines the storage interface and provides SQLite and
// PostgreSQL backends for workflow and execution persistence.
//
// Migrations are embedded as raw SQL and applied idempotently on startup.
// Both backends implement the same Store interface for portability.
package store
