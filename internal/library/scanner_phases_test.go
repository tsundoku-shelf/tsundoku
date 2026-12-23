package library_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

// failOn makes a statement on the database fail until the test ends.
func (e *env) failOn(event string) {
	e.t.Helper()
	if _, err := e.db.Exec(`CREATE TRIGGER test_fail BEFORE ` + event + ` BEGIN SELECT RAISE(ABORT, 'boom'); END`); err != nil {
		e.t.Fatal(err)
	}
}

func TestScanCancelledWritesNothing(t *testing.T) {
	for name, at := range map[string]func(library.Progress) bool{
		"walking": func(p library.Progress) bool { return p.Phase == "walking" },
		// Everything is read, but the last batch is not written yet.
		"reading": func(p library.Progress) bool { return p.Phase == "reading" && p.Done == p.Total },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, library.KindBook)
			e.write("Author/Title.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Title"}))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			res, err := e.s.Scan(ctx, e.lib, library.Options{Progress: func(p library.Progress) {
				if at(p) {
					cancel()
				}
			}})
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v", err)
			}
			if res.Added != 0 || e.count(`SELECT COUNT(*) FROM books`) != 0 {
				t.Errorf("books were written: %+v", res)
			}
			if got := e.str(`SELECT last_scan_at FROM libraries`); got != "" {
				t.Errorf("last_scan_at = %q", got)
			}
		})
	}
}

func TestScanFailingBatchIsNotCounted(t *testing.T) {
	e := newEnv(t, library.KindBook)
	p := e.write("Author/Title.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Title"}))
	e.failOn(`INSERT ON books`)
	res, err := e.s.Scan(context.Background(), e.lib, library.Options{})
	if err == nil || !strings.HasPrefix(err.Error(), "store "+p+": ") {
		t.Fatalf("err = %v", err)
	}
	if res.Added != 0 || len(res.AddedIDs) != 0 || !res.Initial {
		t.Errorf("result: %+v", res)
	}
}

func TestScanFailingBatchStopsTheReaders(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.s.Workers = 2
	// More than one batch (200) and the readers' buffer, so that readers are left with files to hand over.
	book := mediatest.EPUB(mediatest.EPUBOptions{Title: "Title"})
	for i := range 230 {
		e.write(fmt.Sprintf("Author/Title %d.epub", i), book)
	}
	e.failOn(`INSERT ON books`)
	before := runtime.NumGoroutine()
	if _, err := e.s.Scan(context.Background(), e.lib, library.Options{}); err == nil {
		t.Fatal("no error")
	}
	for deadline := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > before; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("goroutines: %d before the scan, %d after it", before, runtime.NumGoroutine())
		}
	}
}

func TestScanFailingRemovalKeepsBooks(t *testing.T) {
	e := newEnv(t, library.KindBook)
	p := e.write("Author/Title.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Title"}))
	e.write("Author/Other.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Other"}))
	e.scan(false)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	e.failOn(`DELETE ON books`)
	res, err := e.s.Scan(context.Background(), e.lib, library.Options{})
	if err == nil || res.Removed != 0 || res.Unchanged != 1 {
		t.Fatalf("result %+v, err %v", res, err)
	}
	if n := e.count(`SELECT COUNT(*) FROM books`); n != 2 {
		t.Errorf("books = %d", n)
	}
}

func TestScanFailingAtTheEndDoesNotCount(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("Author/Title.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Title"}))
	e.failOn(`UPDATE OF last_scan_at ON libraries`)
	res, err := e.s.Scan(context.Background(), e.lib, library.Options{})
	if err == nil || res.Added != 1 || res.Duration != 0 {
		t.Fatalf("result %+v, err %v", res, err)
	}
	if got := e.str(`SELECT last_scan_at FROM libraries`); got != "" {
		t.Errorf("last_scan_at = %q", got)
	}
}

func TestSeriesScanSkipsMissingFolders(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.lib.Roots = []string{e.root, t.TempDir()} // the series folder exists only in the first
	e.write("Berserk/Berserk v01.cbz", mediatest.Zip(mediatest.File{Name: "001.png", Data: mediatest.PNG(8, 8, blue)}))
	e.scan(false)
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM series`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	res, err := e.s.Scan(context.Background(), e.lib, library.Options{SeriesID: id})
	if err != nil || res.Unchanged != 1 || res.Removed != 0 {
		t.Fatalf("result %+v, err %v", res, err)
	}
}
