package requests

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// dune is an import environment with a book library and a finished download of one book.
func dune(t *testing.T) (e *importEnv, r *Request, libID int64, dest string) {
	t.Helper()
	e = newImportEnv(t)
	libID, root := e.lib("Books", "book", "managed")
	src := mediatest.Write(t, e.dl, "dune.epub", epub("Dune"))
	r = e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "torrent")
	return e, r, libID, filepath.Join(root, "Frank Herbert", "Dune.epub")
}

// postponed runs the import and checks that it is to be tried again for the given reason, with the
// file left in the library.
func (e *importEnv) postponed(r *Request, dest, why string) {
	e.t.Helper()
	e.svc.ImportDue(ctx(e.t))
	r = e.get(r.ID)
	if r.Status != StatusImporting || !strings.HasPrefix(r.StatusDetail, DetailImportRetry+": "+why) {
		e.t.Fatalf("%+v", r)
	}
	if !exists(e.t, dest) {
		e.t.Fatal("the placed file is gone")
	}
}

func TestImportPostponedWithoutScanner(t *testing.T) {
	e, r, _, dest := dune(t)
	e.svc.Scans = nil
	e.postponed(r, dest, "scanning the library is not available")
}

func TestImportPostponedWhenTheScanFails(t *testing.T) {
	e, r, _, dest := dune(t)
	if _, err := e.store.DB.Exec(`CREATE TRIGGER test_fail BEFORE INSERT ON books BEGIN SELECT RAISE(ABORT, 'boom'); END`); err != nil {
		t.Fatal(err)
	}
	e.svc.Scans.RetryDelay = time.Millisecond
	e.postponed(r, dest, "scanning the library failed: ")
}

func TestImportPostponedWhenTheScanDoesNotListTheFile(t *testing.T) {
	e, r, libID, dest := dune(t)
	if _, err := e.store.DB.Exec(`INSERT INTO book_exclusions (library_id, path, file_hash) VALUES (?, ?, '')`, libID, dest); err != nil {
		t.Fatal(err)
	}
	e.postponed(r, dest, "the file "+dest+" is in the library folder but the scan did not list it")
}

func TestImportCancelledWhileScanning(t *testing.T) {
	e, r, libID, dest := dune(t)
	gate := &library.Gate{}
	scans := library.NewManager(context.Background(), &library.Scanner{DB: e.store.DB, DataDir: t.TempDir(), Gate: gate}, 0)
	e.svc.Scans = scans
	mu := gate.For(libID)
	mu.Lock() // holds the scan back

	cctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := e.svc.doImport(cctx, r)
		done <- err
	}()
	for deadline := time.Now().Add(5 * time.Second); !scans.Status(libID).Running; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the scan did not start")
		}
	}
	cancel()
	err := <-done
	mu.Unlock()
	var ie *importError
	if !errors.Is(err, context.Canceled) || errors.As(err, &ie) {
		t.Fatalf("err = %#v", err)
	}
	if !exists(t, dest) {
		t.Fatal("the placed file is gone")
	}
	scans.Wait() // the scan goes on without the importer
}

func TestImportFailsWhenTheFolderCannotBeMade(t *testing.T) {
	e := newImportEnv(t)
	_, root := e.lib("Books", "book", "managed")
	mediatest.Write(t, root, "Frank Herbert", []byte("a file where the author folder goes"))
	src := mediatest.Write(t, e.dl, "dune.epub", epub("Dune"))
	r := e.importing(metadata.MediaBook, "Dune", "Frank Herbert", nil, src, "usenet")
	e.svc.ImportDue(ctx(t))
	if got := e.get(r.ID); got.Status == StatusAvailable || got.BookID != nil {
		t.Fatalf("%+v", got)
	}
	if !exists(t, src) {
		t.Fatal("the download is gone")
	}
}
