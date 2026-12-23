package db

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// InTx and Exec are for the short writes of requests and background jobs: up to 7 attempts, 40 ms longer
// before each one, and only for SQLITE_BUSY. SQLite answers a write that races with another writer's commit
// with it at once in some cases (busy_timeout does not apply).
//
// The library scanner has its own loop on purpose: it writes large batches that compete with other scans, so
// it waits longer (8 attempts, 100 ms steps), serialises its writes with a mutex and also retries on the other
// texts SQLite uses for a lock.

// InTx runs fn in a transaction. While the database is busy the whole transaction is tried again, so fn must
// be repeatable.
func InTx(ctx context.Context, conn *sql.DB, fn func(tx *sql.Tx) error) error {
	var beginErr error // not retried: BEGIN has already waited for busy_timeout
	err := retryBusy(ctx, func() error {
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			beginErr = err
			return nil
		}
		if err = fn(tx); err == nil {
			return tx.Commit()
		}
		tx.Rollback()
		return err
	})
	if beginErr != nil {
		return beginErr
	}
	return err
}

// Exec runs one write statement, trying again while the database is busy.
func Exec(ctx context.Context, conn *sql.DB, query string, args ...any) error {
	return retryBusy(ctx, func() error {
		_, err := conn.ExecContext(ctx, query, args...)
		return err
	})
}

func retryBusy(ctx context.Context, fn func() error) error {
	for attempt := 0; ; attempt++ {
		err := fn()
		if err == nil || attempt >= 6 || !strings.Contains(err.Error(), "SQLITE_BUSY") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 40 * time.Millisecond):
		}
	}
}
