package db_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/db/dbtest"
)

var errBusy = errors.New("database is locked (5) (SQLITE_BUSY)")

// The waits are 40, 80, ... 240 ms; synctest runs them on a fake clock, so their sum can be checked.
func TestInTx(t *testing.T) {
	var numbered []error
	for i := range 7 {
		numbered = append(numbered, fmt.Errorf("attempt %d: %w", i, errBusy))
	}
	other := errors.New("boom")
	locked := errors.New("database table is locked (6) (SQLITE_LOCKED)")
	worded := errors.New("database is locked")

	tests := []struct {
		name    string
		script  *dbtest.Script
		fnErrs  []error
		timeout time.Duration
		want    error

		begins, commits, rollbacks int
		waited                     time.Duration
	}{
		{name: "success", begins: 1, commits: 1},
		{name: "busy twice", fnErrs: []error{errBusy, errBusy}, begins: 3, commits: 1, rollbacks: 2, waited: 120 * time.Millisecond},
		{name: "busy commit", script: &dbtest.Script{CommitErrs: []error{errBusy}}, begins: 2, commits: 2, waited: 40 * time.Millisecond},
		{name: "gives up with the last error", fnErrs: numbered, want: numbered[6], begins: 7, rollbacks: 7, waited: 840 * time.Millisecond},
		{name: "other error", fnErrs: []error{other}, want: other, begins: 1, rollbacks: 1},
		{name: "SQLITE_LOCKED is not retried", fnErrs: []error{locked}, want: locked, begins: 1, rollbacks: 1},
		{name: "a locked text without the code is not retried", fnErrs: []error{worded}, want: worded, begins: 1, rollbacks: 1},
		{name: "busy begin is not retried", script: &dbtest.Script{BeginErrs: []error{errBusy}}, want: errBusy, begins: 1},
		{name: "cancelled while waiting", fnErrs: numbered, timeout: 50 * time.Millisecond, want: context.DeadlineExceeded,
			begins: 2, rollbacks: 2, waited: 50 * time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				script := tt.script
				if script == nil {
					script = &dbtest.Script{}
				}
				conn := dbtest.Open(script)
				defer conn.Close()
				ctx := context.Background()
				if tt.timeout > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tt.timeout)
					defer cancel()
				}
				start := time.Now()
				fnErrs := tt.fnErrs
				err := db.InTx(ctx, conn, func(*sql.Tx) error {
					if len(fnErrs) == 0 {
						return nil
					}
					err := fnErrs[0]
					fnErrs = fnErrs[1:]
					return err
				})
				if waited := time.Since(start); waited != tt.waited {
					t.Errorf("waited %v, want %v", waited, tt.waited)
				}
				synctest.Wait()
				if err != tt.want {
					t.Errorf("err = %v, want %v", err, tt.want)
				}
				if script.Begins != tt.begins || script.Commits != tt.commits || script.Rollbacks != tt.rollbacks {
					t.Errorf("begins, commits, rollbacks = %d, %d, %d, want %d, %d, %d",
						script.Begins, script.Commits, script.Rollbacks, tt.begins, tt.commits, tt.rollbacks)
				}
			})
		})
	}
}

func TestExec(t *testing.T) {
	var numbered []error
	for i := range 7 {
		numbered = append(numbered, fmt.Errorf("attempt %d: %w", i, errBusy))
	}
	other := errors.New("boom")
	locked := errors.New("database table is locked (6) (SQLITE_LOCKED)")
	worded := errors.New("database is locked")

	tests := []struct {
		name    string
		errs    []error
		timeout time.Duration
		want    error
		execs   int
		waited  time.Duration
	}{
		{name: "success", execs: 1},
		{name: "busy twice", errs: []error{errBusy, errBusy}, execs: 3, waited: 120 * time.Millisecond},
		{name: "gives up with the last error", errs: numbered, want: numbered[6], execs: 7, waited: 840 * time.Millisecond},
		{name: "other error", errs: []error{other}, want: other, execs: 1},
		{name: "SQLITE_LOCKED is not retried", errs: []error{locked}, want: locked, execs: 1},
		{name: "a locked text without the code is not retried", errs: []error{worded}, want: worded, execs: 1},
		{name: "cancelled while waiting", errs: numbered, timeout: 50 * time.Millisecond, want: context.DeadlineExceeded,
			execs: 2, waited: 50 * time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				script := &dbtest.Script{ExecErrs: slices.Clone(tt.errs)}
				conn := dbtest.Open(script)
				defer conn.Close()
				ctx := context.Background()
				if tt.timeout > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tt.timeout)
					defer cancel()
				}
				start := time.Now()
				err := db.Exec(ctx, conn, "UPDATE t SET a = ? WHERE id = ?", "x", 7)
				if waited := time.Since(start); waited != tt.waited {
					t.Errorf("waited %v, want %v", waited, tt.waited)
				}
				if err != tt.want {
					t.Errorf("err = %v, want %v", err, tt.want)
				}
				if script.Execs != tt.execs {
					t.Errorf("execs = %d, want %d", script.Execs, tt.execs)
				}
				if script.Query != "UPDATE t SET a = ? WHERE id = ?" || !slices.Equal(script.Args, []any{"x", int64(7)}) {
					t.Errorf("statement %q %v", script.Query, script.Args)
				}
			})
		})
	}
}
