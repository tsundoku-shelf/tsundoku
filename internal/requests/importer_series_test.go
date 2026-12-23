package requests

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// seriesEnv is an import env wired like production: the book service shares the scanner's gate.
type seriesEnv struct {
	*importEnv
	scans *library.Manager
}

func newSeriesEnv(t *testing.T) *seriesEnv {
	t.Helper()
	e := newImportEnv(t)
	gate := &library.Gate{}
	data := t.TempDir()
	scans := library.NewManager(context.Background(), &library.Scanner{DB: e.store.DB, DataDir: data, Gate: gate}, 0)
	e.svc.Scans = scans
	e.svc.Books = &library.BookService{DB: e.store.DB, DataDir: data, Gate: gate}
	return &seriesEnv{importEnv: e, scans: scans}
}

func (e *seriesEnv) scan(libID int64) {
	e.t.Helper()
	if err := e.scans.ScanNow(ctx(e.t), libID); err != nil {
		e.t.Fatal(err)
	}
}

func (e *seriesEnv) int(q string, args ...any) int64 {
	e.t.Helper()
	var n int64
	if err := e.store.DB.QueryRow(q, args...).Scan(&n); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
	return n
}

// seriesAt is the series of the one book whose path is p.
func (e *seriesEnv) seriesAt(p string) int64 {
	e.t.Helper()
	return e.int(`SELECT COALESCE(series_id, 0) FROM books WHERE path = ?`, p)
}

// run imports a download for the series and returns the request.
func (e *seriesEnv) run(series int64, mt metadata.MediaType, title, author string, vol float64, data []byte, file string) *Request {
	e.t.Helper()
	src := mediatest.Write(e.t, e.dl, file, data)
	r := e.importing(mt, title, author, &vol, src, "torrent")
	if _, err := e.store.DB.Exec(`UPDATE requests SET series_id = ? WHERE id = ?`, series, r.ID); err != nil {
		e.t.Fatal(err)
	}
	e.svc.ImportDue(ctx(e.t))
	r = e.get(r.ID)
	if r.Status != StatusAvailable {
		e.t.Fatalf("%+v", r)
	}
	return r
}

// check: the new book is in the requested series, the request still points at it, and a forced
// rescan changes nothing. With unique, there is exactly one series of that title.
func (e *seriesEnv) check(r *Request, series int64, dest string, libID int64, unique bool) {
	e.t.Helper()
	for _, when := range []string{"after the import", "after a forced rescan"} {
		if got := e.seriesAt(dest); got != series {
			e.t.Fatalf("%s: the new book is in series %d, want %d", when, got, series)
		}
		if r = e.get(r.ID); r.SeriesID == nil || *r.SeriesID != series {
			e.t.Fatalf("%s: request series %v, want %d", when, r.SeriesID, series)
		}
		if n := e.int(`SELECT COUNT(*) FROM series WHERE lower(title) = (SELECT lower(title) FROM series WHERE id = ?)`, series); unique && n != 1 {
			e.t.Fatalf("%s: %d series of the title", when, n)
		}
		if _, err := e.scans.Scanner.Scan(ctx(e.t), e.load(libID), library.Options{Force: true}); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *seriesEnv) load(libID int64) library.Library {
	e.t.Helper()
	l := library.Library{ID: libID}
	var kind string
	if err := e.store.DB.QueryRow(`SELECT root_path, kind FROM libraries WHERE id = ?`, libID).Scan(&l.Root, &kind); err != nil {
		e.t.Fatal(err)
	}
	l.Kind = library.Kind(kind)
	rows, err := e.store.DB.Query(`SELECT path FROM library_paths WHERE library_id = ?`, libID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			e.t.Fatal(err)
		}
		l.Roots = append(l.Roots, p)
	}
	return l
}

func sagaEPUB() []byte {
	return mediatest.EPUB(mediatest.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Series: "Dune Saga", SeriesIndex: "1"})
}

func TestImportIntoSeriesFromMetadata(t *testing.T) {
	e := newSeriesEnv(t)
	libID, root := e.lib("Books", "book", "managed")
	old := mediatest.Write(t, root, "Frank Herbert/Dune.epub", sagaEPUB())
	e.scan(libID)
	series := e.seriesAt(old)
	r := e.run(series, metadata.MediaBook, "Messiah", "Frank Herbert", 2, epub("Messiah"), "m.epub")
	e.check(r, series, filepath.Join(root, "Frank Herbert", "Dune Saga", "02 - Messiah.epub"), libID, true)
}

func TestImportIntoSeriesOfLooseFiles(t *testing.T) {
	e := newSeriesEnv(t)
	libID, root := e.lib("Manga", "manga", "managed")
	old := mediatest.Write(t, root, "Berserk v01.cbz", cbz("1"))
	e.scan(libID)
	series := e.seriesAt(old)
	r := e.run(series, metadata.MediaManga, "Berserk", "", 2, cbz("2"), "Berserk v02.cbz")
	e.check(r, series, filepath.Join(root, "Berserk", "Berserk v02.cbz"), libID, true)
}

func TestImportIntoSeriesWhoseBooksWereMovedIntoTheFolder(t *testing.T) {
	e := newSeriesEnv(t)
	libID, root := e.lib("Books", "book", "managed")
	old := mediatest.Write(t, root, "Frank Herbert/Dune.epub", sagaEPUB())
	e.scan(libID)
	series := e.seriesAt(old)
	moved := filepath.Join(root, "Frank Herbert", "Dune Saga", "01 - Dune.epub")
	if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(old, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.DB.Exec(`UPDATE books SET path = ? WHERE path = ?`, moved, old); err != nil {
		t.Fatal(err)
	}
	r := e.run(series, metadata.MediaBook, "Messiah", "Frank Herbert", 2, epub("Messiah"), "m.epub")
	e.check(r, series, filepath.Join(root, "Frank Herbert", "Dune Saga", "02 - Messiah.epub"), libID, true)
}

func TestImportIntoSeriesOfAnotherManagedLibrary(t *testing.T) {
	for _, chosen := range []bool{true, false} {
		e := newSeriesEnv(t)
		libID, root := e.lib("Manga A", "manga", "managed")
		other, otherRoot := e.lib("Manga B", "manga", "managed")
		if chosen {
			if err := e.store.SetImportTargets(ctx(t), map[metadata.MediaType]*int64{metadata.MediaManga: &other}); err != nil {
				t.Fatal(err)
			}
		}
		old := mediatest.Write(t, root, "Berserk/Berserk v01.cbz", cbz("1"))
		e.scan(libID)
		series := e.seriesAt(old)
		r := e.run(series, metadata.MediaManga, "Berserk", "", 2, cbz("2"), "Berserk v02.cbz")
		e.check(r, series, filepath.Join(root, "Berserk", "Berserk v02.cbz"), libID, true)
		if exists(t, filepath.Join(otherRoot, "Berserk")) {
			t.Fatal("placed in the target library")
		}
	}
}

func TestImportIntoSeriesInAnAdditionalFolder(t *testing.T) {
	e := newSeriesEnv(t)
	libID, root := e.lib("Manga", "manga", "managed")
	extra := t.TempDir()
	mediatest.Write(t, root, "Akira/Akira v01.cbz", cbz("a"))
	if _, err := e.store.DB.Exec(`INSERT INTO library_paths (library_id, path, position) VALUES (?, ?, 0), (?, ?, 1)`, libID, root, libID, extra); err != nil {
		t.Fatal(err)
	}
	old := mediatest.Write(t, extra, "Seinen/Berserk/Berserk v01.cbz", cbz("1"))
	e.scan(libID)
	series := e.seriesAt(old)
	r := e.run(series, metadata.MediaManga, "Berserk", "", 2, cbz("2"), "Berserk v02.cbz")
	e.check(r, series, filepath.Join(extra, "Seinen", "Berserk", "Berserk v02.cbz"), libID, true)
}

func TestImportWithADuplicateSeriesOwningTheFolder(t *testing.T) {
	e := newSeriesEnv(t)
	libID, root := e.lib("Books", "book", "managed")
	old := mediatest.Write(t, root, "Frank Herbert/Dune Saga/01 - Dune.epub", epub("Dune"))
	e.scan(libID)
	dup := e.seriesAt(old)
	loose := mediatest.Write(t, root, "Frank Herbert/Children.epub", epub("Children"))
	e.scan(libID)
	// The requested series has the same name and no folder, as left behind by earlier versions.
	res, err := e.store.DB.Exec(`INSERT INTO series (id, library_id, scan_key, title, sort_title) VALUES (1000, ?, 'meta:Frank Herbert/dune saga', 'Dune Saga', 'dune saga')`, libID)
	if err != nil {
		t.Fatal(err)
	}
	series, _ := res.LastInsertId()
	if _, err := e.svc.Books.(*library.BookService).SetSeries(ctx(t), e.int(`SELECT id FROM books WHERE path = ?`, loose), library.SeriesChange{SeriesID: &series}); err != nil {
		t.Fatal(err)
	}
	r := e.run(series, metadata.MediaBook, "Messiah", "Frank Herbert", 2, epub("Messiah"), "m.epub")
	dest := filepath.Join(root, "Frank Herbert", "Dune Saga", "02 - Messiah.epub")
	e.check(r, series, dest, libID, false)
	if got := e.seriesAt(old); got != dup {
		t.Fatalf("the other series lost its book: %d", got)
	}
	if n := e.int(`SELECT number FROM books WHERE path = ?`, dest); n != 2 {
		t.Fatalf("number %d", n)
	}

	// A retry after a half-finished import: the file is there, in the duplicate, and not pinned.
	if _, err := e.store.DB.Exec(`UPDATE books SET series_id = ?, series_manual = 0 WHERE path = ?`, dup, dest); err != nil {
		t.Fatal(err)
	}
	r2 := e.run(series, metadata.MediaBook, "Messiah", "Frank Herbert", 2, epub("Messiah"), "m2.epub")
	if r2.StatusDetail != DetailAlreadyInLib {
		t.Fatalf("%+v", r2)
	}
	e.check(r2, series, dest, libID, false)
	// A book somebody put elsewhere stays there.
	if _, err := e.store.DB.Exec(`UPDATE books SET series_id = ?, series_manual = 1 WHERE path = ?`, dup, dest); err != nil {
		t.Fatal(err)
	}
	e.run(series, metadata.MediaBook, "Messiah", "Frank Herbert", 2, epub("Messiah"), "m3.epub")
	if got := e.seriesAt(dest); got != dup {
		t.Fatalf("a pinned book was moved: %d", got)
	}
}

func TestImportWithATemplateWithoutSeriesFolder(t *testing.T) {
	e := newSeriesEnv(t)
	libID, root := e.lib("Books", "book", "managed")
	if _, err := e.store.DB.Exec(`UPDATE libraries SET naming_template = '{author}/{title}' WHERE id = ?`, libID); err != nil {
		t.Fatal(err)
	}
	old := mediatest.Write(t, root, "Frank Herbert/Dune.epub", sagaEPUB())
	e.scan(libID)
	series := e.seriesAt(old)
	r := e.run(series, metadata.MediaBook, "Messiah", "Frank Herbert", 2, epub("Messiah"), "m.epub")
	dest := filepath.Join(root, "Frank Herbert", "Messiah.epub")
	e.check(r, series, dest, libID, true)
	if n := e.int(`SELECT number FROM books WHERE path = ?`, dest); n != 2 {
		t.Fatalf("number %d", n)
	}
}

func TestImportRemovesTheSeriesEmptiedByMovingTheBook(t *testing.T) {
	e := newSeriesEnv(t)
	libID, root := e.lib("Books", "book", "managed")
	if _, err := e.store.DB.Exec(`UPDATE libraries SET naming_template = '{author}/{title}' WHERE id = ?`, libID); err != nil {
		t.Fatal(err)
	}
	old := mediatest.Write(t, root, "Frank Herbert/Dune.epub", sagaEPUB())
	e.scan(libID)
	series := e.seriesAt(old)
	// The download names another series, so the scan makes one.
	data := mediatest.EPUB(mediatest.EPUBOptions{Title: "Messiah", Authors: []string{"Frank Herbert"}, Series: "Other Name", SeriesIndex: "9"})
	r := e.run(series, metadata.MediaBook, "Messiah", "Frank Herbert", 2, data, "m.epub")
	e.check(r, series, filepath.Join(root, "Frank Herbert", "Messiah.epub"), libID, true)
	if n := e.int(`SELECT COUNT(*) FROM series`); n != 1 {
		t.Fatalf("%d series, the emptied one must be gone", n)
	}
}

// failingEditor fails the next SetSeries calls.
type failingEditor struct {
	BookEditor
	fail int
}

func (f *failingEditor) SetSeries(ctx context.Context, id int64, in library.SeriesChange) (*library.SeriesResult, error) {
	if f.fail > 0 {
		f.fail--
		return nil, errors.New("database is locked")
	}
	return f.BookEditor.SetSeries(ctx, id, in)
}

func TestImportRetryPutsABookWithoutSeriesIntoTheSeries(t *testing.T) {
	e := newSeriesEnv(t)
	libID, root := e.lib("Books", "book", "managed")
	if _, err := e.store.DB.Exec(`UPDATE libraries SET naming_template = '{author}/{title}' WHERE id = ?`, libID); err != nil {
		t.Fatal(err)
	}
	old := mediatest.Write(t, root, "Frank Herbert/Dune.epub", sagaEPUB())
	e.scan(libID)
	series := e.seriesAt(old)
	e.svc.Books = &failingEditor{BookEditor: e.svc.Books, fail: 1}
	src := mediatest.Write(t, e.dl, "m.epub", epub("Messiah"))
	r := e.importing(metadata.MediaBook, "Messiah", "Frank Herbert", f64(2), src, "torrent")
	if _, err := e.store.DB.Exec(`UPDATE requests SET series_id = ? WHERE id = ?`, series, r.ID); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(root, "Frank Herbert", "Messiah.epub")

	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusImporting || e.seriesAt(dest) != 0 {
		t.Fatalf("after the failed attempt: %+v", r)
	}
	*e.clock = e.clock.Add(2 * importRetryWait)
	e.svc.ImportDue(ctx(t))
	if r = e.get(r.ID); r.Status != StatusAvailable {
		t.Fatalf("%+v", r)
	}
	e.check(r, series, dest, libID, true)
	if n := e.int(`SELECT number FROM books WHERE path = ?`, dest); n != 2 {
		t.Fatalf("number %d", n)
	}
}
