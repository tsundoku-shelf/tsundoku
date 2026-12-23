package convert

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db/dbtest"
)

// The waits are 40, 80, ... 240 ms; synctest runs them on a fake clock, so their sum can be checked.
func TestExecRetry(t *testing.T) {
	busy := errors.New("database is locked (5) (SQLITE_BUSY)")
	var numbered []error
	for i := range 7 {
		numbered = append(numbered, fmt.Errorf("attempt %d: %w", i, busy))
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
		{name: "busy twice", errs: []error{busy, busy}, execs: 3, waited: 120 * time.Millisecond},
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
				err := (&Service{DB: conn}).exec(ctx, "UPDATE t SET a = ? WHERE id = ?", "x", 7)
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
