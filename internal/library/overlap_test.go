package library_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// whileWriteLocked starts both calls while the test holds the write lock, so that each gets as far as it
// can without it, then releases it and returns what they returned.
func (e *env) whileWriteLocked(a, b func() error) []error {
	e.t.Helper()
	tx, err := e.db.Begin()
	if err != nil {
		e.t.Fatal(err)
	}
	defer tx.Rollback()
	done := make(chan error, 2)
	go func() { done <- a() }()
	go func() { done <- b() }()
	for deadline := time.Now().Add(3 * time.Second); e.db.Stats().InUse < 3; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			e.t.Fatal("the calls do not wait for the write lock")
		}
	}
	time.Sleep(200 * time.Millisecond)
	if err := tx.Rollback(); err != nil {
		e.t.Fatal(err)
	}
	return []error{<-done, <-done}
}

// wantOneConflict expects one of two calls to succeed and the other to report the overlap.
func wantOneConflict(t *testing.T, errs []error) {
	t.Helper()
	ok, conflicts := 0, 0
	for _, err := range errs {
		var bad *library.SettingError
		switch {
		case err == nil:
			ok++
		case errors.As(err, &bad) && bad.Conflict:
			conflicts++
		}
	}
	if ok != 1 || conflicts != 1 {
		t.Errorf("errors: %v", errs)
	}
}

func (e *env) service() *library.LibraryService {
	return &library.LibraryService{DB: e.db, DataDir: e.data, Scans: library.NewManager(context.Background(), e.s, 0)}
}

func TestSimultaneousCreateDoesNotOverlap(t *testing.T) {
	e := newEnv(t, library.KindBook)
	s := e.service()
	base := t.TempDir()
	create := func(p string) func() error {
		return func() error {
			_, err := s.Create(context.Background(), library.NewLibrary{Name: "n", Kind: "book", Paths: []string{p}})
			return err
		}
	}
	wantOneConflict(t, e.whileWriteLocked(create(base), create(mkdir(t, base, "sub"))))
}

func TestSimultaneousUpdateDoesNotOverlap(t *testing.T) {
	e := newEnv(t, library.KindBook)
	s := e.service()
	base := t.TempDir()
	var other int64
	if err := e.db.QueryRow(`INSERT INTO libraries (name, root_path, kind) VALUES ('Other', ?, 'book') RETURNING id`,
		t.TempDir()).Scan(&other); err != nil {
		t.Fatal(err)
	}
	update := func(id int64, p string) func() error {
		return func() error {
			_, err := s.Update(context.Background(), id, library.LibraryChange{Paths: &[]string{p}})
			return err
		}
	}
	wantOneConflict(t, e.whileWriteLocked(update(e.lib.ID, base), update(other, mkdir(t, base, "sub"))))
}

func TestUnreadableFoldersStopTheOverlapCheck(t *testing.T) {
	e := newEnv(t, library.KindBook)
	// A folder that cannot be scanned into a string.
	for _, q := range []string{
		`DROP TABLE library_paths`,
		`CREATE TABLE library_paths (id INTEGER PRIMARY KEY, library_id INTEGER, path TEXT, position INTEGER)`,
		`INSERT INTO library_paths (library_id, path, position) SELECT id, NULL, 0 FROM libraries`,
	} {
		if _, err := e.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_, err := e.service().Create(context.Background(), library.NewLibrary{Name: "n", Kind: "book", Paths: []string{t.TempDir()}})
	if !errors.Is(err, library.ErrOverlapCheck) {
		t.Errorf("err = %v", err)
	}
}

func mkdir(t *testing.T, elem ...string) string {
	t.Helper()
	p := filepath.Join(elem...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}
