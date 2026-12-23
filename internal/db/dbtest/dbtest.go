// Package dbtest provides a scripted database/sql driver for tests that need a database that fails on demand.
package dbtest

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
)

// Script says which calls fail and counts them. Each call takes the next error of its list; a nil entry or
// an empty list means success. Read the counters only when no call is running.
type Script struct {
	BeginErrs, ExecErrs, CommitErrs []error

	Begins, Execs, Commits, Rollbacks int
	// Query and Args are those of the last statement.
	Query string
	Args  []any

	mu sync.Mutex
}

// Open returns a database that behaves as s says.
func Open(s *Script) *sql.DB { return sql.OpenDB(connector{s}) }

func (s *Script) next(count *int, errs *[]error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	*count++
	if len(*errs) == 0 {
		return nil
	}
	err := (*errs)[0]
	*errs = (*errs)[1:]
	return err
}

type connector struct{ s *Script }

func (c connector) Connect(context.Context) (driver.Conn, error) { return conn(c), nil }
func (c connector) Driver() driver.Driver                        { return nil }

type conn struct{ s *Script }

func (c conn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("dbtest: no statements") }
func (c conn) Close() error                        { return nil }
func (c conn) Begin() (driver.Tx, error)           { return c.BeginTx(context.Background(), driver.TxOptions{}) }

func (c conn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	if err := c.s.next(&c.s.Begins, &c.s.BeginErrs); err != nil {
		return nil, err
	}
	return tx(c), nil
}

func (c conn) ExecContext(_ context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	err := c.s.next(&c.s.Execs, &c.s.ExecErrs)
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	c.s.Query, c.s.Args = q, nil
	for _, a := range args {
		c.s.Args = append(c.s.Args, a.Value)
	}
	if err != nil {
		return nil, err
	}
	return driver.RowsAffected(1), nil
}

type tx struct{ s *Script }

func (t tx) Commit() error { return t.s.next(&t.s.Commits, &t.s.CommitErrs) }

func (t tx) Rollback() error {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	t.s.Rollbacks++
	return nil
}
