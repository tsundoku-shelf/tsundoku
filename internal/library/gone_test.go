package library_test

import (
	"bytes"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// failStat makes the stat of the files with these names fail, as on a Docker Desktop bind mount: the folder
// lists them, but looking at them gives ENOENT.
func (e *env) failStat(names ...string) {
	e.s.FakeFS(nil, func(d fs.DirEntry) (fs.FileInfo, error) {
		if slices.Contains(names, d.Name()) {
			return nil, &fs.PathError{Op: "lstat", Path: d.Name(), Err: syscall.ENOENT}
		}
		return d.Info()
	}, nil)
}

// failFolder makes a folder impossible to read, for the walk and for listing it.
func (e *env) failFolder(dir string, errno syscall.Errno) {
	fail := &fs.PathError{Op: "open", Path: dir, Err: errno}
	e.s.FakeFS(func(root string, fn fs.WalkDirFunc) error {
		return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if p == dir {
				return fn(p, d, fail)
			}
			return fn(p, d, err)
		})
	}, nil, func(d string) ([]string, error) {
		if d == dir {
			return nil, fail
		}
		f, err := os.Open(d)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return f.Readdirnames(-1)
	})
}

// read marks a book as half read and returns its ID.
func (e *env) read(path string) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM books WHERE path = ?`, path).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT OR IGNORE INTO users (id, username, password_hash, role) VALUES (1, 'u', 'x', 'admin')`); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO read_progress (user_id, book_id, locator, percent) VALUES (1, ?, '3', 0.5)`, id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// kept checks that the book is still there under its ID, with its reading progress.
func (e *env) kept(id int64, path string) {
	e.t.Helper()
	if n := e.count(`SELECT COUNT(*) FROM books b JOIN read_progress p ON p.book_id = b.id WHERE b.id = ? AND b.path = ?`, id, path); n != 1 {
		e.t.Errorf("book %d at %s or its progress is lost", id, path)
	}
}

func TestScanKeepsListedFileThatCannotBeStated(t *testing.T) {
	e := newEnv(t, library.KindManga)
	one := e.write("Saga/Saga - 001.cbz", volume(1))
	two := e.write("Saga/Saga - 002.cbz", volume(2))
	e.scan(false)
	id := e.read(two)
	var log bytes.Buffer
	e.s.Log = slog.New(slog.NewTextHandler(&log, nil))

	e.failStat("Saga - 002.cbz")
	if res := e.scan(false); res.Removed != 0 || res.Added != 0 || res.Moved != 0 || res.Unchanged != 1 || res.Unreadable != 1 {
		t.Fatalf("scan with failing stat: %+v", res)
	}
	e.kept(id, two)
	if !e.has(one) {
		t.Error("the other volume is gone")
	}
	if got := log.String(); strings.Count(got, "level=WARN") != 1 || !strings.Contains(got, "keeping the book") || !strings.Contains(got, "no such file") {
		t.Errorf("log = %s", got)
	}

	e.s.FakeFS(nil, nil, nil)
	if res := e.scan(false); res.Removed != 0 || res.Added != 0 || res.Updated != 0 || res.Unchanged != 2 {
		t.Fatalf("next scan: %+v", res)
	}
	e.kept(id, two)
}

func TestScanCapsKeptWarnings(t *testing.T) {
	e := newEnv(t, library.KindManga)
	var names []string
	for i := 1; i <= 25; i++ {
		name := fmt.Sprintf("Saga - %03d.cbz", i)
		names = append(names, name)
		e.write("Saga/"+name, volume(i))
	}
	e.scan(false)
	var log bytes.Buffer
	e.s.Log = slog.New(slog.NewTextHandler(&log, nil))

	e.failStat(names...)
	if res := e.scan(false); res.Removed != 0 {
		t.Fatalf("%+v", res)
	}
	got := log.String()
	if strings.Count(got, "keeping the book\"") != 20 || !strings.Contains(got, "total=25 not_logged=5") {
		t.Errorf("log = %s", got)
	}
}

func TestScanKeepsBooksBelowUnreadableFolder(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.ENOENT, syscall.EIO} {
		t.Run(errno.Error(), func(t *testing.T) {
			e := newEnv(t, library.KindManga)
			one := e.write("Saga/Saga - 001.cbz", volume(1))
			deep := e.write("Saga/Extras/Saga - 002.cbz", volume(2))
			e.scan(false)
			id, deepID := e.read(one), e.read(deep)

			e.failFolder(filepath.Join(e.root, "Saga"), errno)
			if res := e.scan(false); res.Removed != 0 {
				t.Fatalf("%+v", res)
			}
			e.kept(id, one)
			e.kept(deepID, deep)
		})
	}
}

// The listing check must not keep what is really gone.
func TestScanStillRemovesAndMoves(t *testing.T) {
	e := newEnv(t, library.KindManga)
	deleted := e.write("Saga/Saga - 001.cbz", volume(1))
	folder := e.write("Gone/Gone - 001.cbz", volume(2))
	moved := e.write("Saga/Saga - 003.cbz", volume(3))
	cased := e.write("Berserk/Berserk - 001.cbz", volume(4))
	hidden := e.write("Saga/Saga - 005.cbz", volume(5))
	e.scan(false)
	movedID, casedID := e.read(moved), e.read(cased)

	if err := os.Remove(deleted); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(folder)); err != nil {
		t.Fatal(err)
	}
	movedTo := filepath.Join(e.root, "Other", "Saga - 003.cbz")
	casedTo := filepath.Join(e.root, "berserk", "Berserk - 001.cbz")
	e.rename(moved, movedTo)
	e.rename(filepath.Dir(cased), filepath.Dir(casedTo))
	e.rename(hidden, filepath.Join(e.root, ".trash", "Saga - 005.cbz"))

	if res := e.scan(false); res.Removed != 3 || res.Moved != 2 || res.Added != 0 {
		t.Fatalf("%+v", res)
	}
	e.kept(movedID, movedTo)
	e.kept(casedID, casedTo)
}

// A folder renamed with the paths in the database already updated (organising), and one file that cannot be
// stat'ed at its new place.
func TestScanKeepsUnstatableFileAfterOrganise(t *testing.T) {
	e := newEnv(t, library.KindManga)
	one := e.write("Saga/Saga - 001.cbz", volume(1))
	two := e.write("Saga/Saga - 002.cbz", volume(2))
	e.scan(false)
	oneID, twoID := e.read(one), e.read(two)

	dir := filepath.Join(e.root, "Saga (2012)")
	e.rename(filepath.Dir(one), dir)
	newOne, newTwo := filepath.Join(dir, filepath.Base(one)), filepath.Join(dir, filepath.Base(two))
	for id, p := range map[int64]string{oneID: newOne, twoID: newTwo} {
		if _, err := e.db.Exec(`UPDATE books SET path = ? WHERE id = ?`, p, id); err != nil {
			t.Fatal(err)
		}
	}
	e.failStat("Saga - 002.cbz")
	if res := e.scan(false); res.Removed != 0 || res.Added != 0 {
		t.Fatalf("%+v", res)
	}
	e.kept(oneID, newOne)
	e.kept(twoID, newTwo)
}

func TestSeriesScanDoesNotMoveListedUnstatableBook(t *testing.T) {
	e := newEnv(t, library.KindManga)
	old := e.write("Saga/Saga - 001.cbz", volume(1))
	e.scan(false)
	id := e.read(old)
	series := e.seriesID("Saga")

	twin := e.write("Saga/Saga - 001 copy.cbz", volume(1))
	e.failStat("Saga - 001.cbz")
	if res := e.scanSeries(series); res.Moved != 0 || res.Added != 1 {
		t.Fatalf("%+v", res)
	}
	e.kept(id, old)
	if !e.has(twin) {
		t.Error("the copy was not added")
	}
}

func TestSeriesScanCountsUnreadableNewFile(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("Saga/Saga - 001.cbz", volume(1))
	e.scan(false)
	series := e.seriesID("Saga")
	two := e.write("Saga/Saga - 002.cbz", volume(2))
	var log bytes.Buffer
	e.s.Log = slog.New(slog.NewTextHandler(&log, nil))

	e.failStat("Saga - 002.cbz")
	if res := e.scanSeries(series); res.Unreadable != 1 || res.Added != 0 || res.Failed != 0 {
		t.Fatalf("scan with failing stat: %+v", res)
	}
	if got := log.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, "skipping unreadable file") {
		t.Errorf("log = %s", got)
	}

	e.s.FakeFS(nil, nil, nil)
	if res := e.scanSeries(series); res.Unreadable != 0 || res.Added != 1 {
		t.Fatalf("next scan: %+v", res)
	}
	if !e.has(two) {
		t.Error("the new volume was not added")
	}
}

func (e *env) rename(from, to string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Rename(from, to); err != nil {
		e.t.Fatal(err)
	}
}
