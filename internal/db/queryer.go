package db

import (
	"context"
	"database/sql"
)

// Execer and Queryer are what *sql.DB and *sql.Tx have in common, so a function can run inside or outside a
// transaction. A function that needs less may declare a narrower interface of its own.

// Execer runs statements.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Queryer runs statements and queries.
type Queryer interface {
	Execer
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

var (
	_ Queryer = (*sql.DB)(nil)
	_ Queryer = (*sql.Tx)(nil)
)
