package library_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

func (e *env) books() *library.BookService {
	return &library.BookService{DB: e.db, DataDir: e.data}
}

func (e *env) bookID(title string) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM books WHERE title = ?`, title).Scan(&id); err != nil {
		e.t.Fatalf("book %q: %v", title, err)
	}
	return id
}

func cbz(pages int) []byte {
	var files []mediatest.File
	for i := range pages {
		files = append(files, mediatest.File{Name: string(rune('a'+i)) + ".png", Data: mediatest.PNG(8, 8, blue)})
	}
	return mediatest.Zip(files...)
}

func fileExists(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestSetSeriesSurvivesForcedRescan(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("Terry Pratchett/Discworld/01 - The Colour of Magic.epub", mediatest.EPUB(mediatest.EPUBOptions{
		Title: "The Colour of Magic", Authors: []string{"Terry Pratchett"}}))
	e.write("Terry Pratchett/Good Omens (1990).epub", mediatest.EPUB(mediatest.EPUBOptions{
		Authors: []string{"Terry Pratchett", "Neil Gaiman"}}))
	e.write("Terry Pratchett/Mort.epub", mediatest.EPUB(mediatest.EPUBOptions{
		Title: "Mort", Authors: []string{"Terry Pratchett"}}))
	e.scan(false)
	ctx := context.Background()
	svc := e.books()

	var discworld int64
	if err := e.db.QueryRow(`SELECT id FROM series WHERE title = 'Discworld'`).Scan(&discworld); err != nil {
		t.Fatal(err)
	}
	two := 2.0
	omens, mort := e.bookID("Good Omens"), e.bookID("Mort")
	if _, err := svc.SetSeries(ctx, omens, library.SeriesChange{SeriesID: &discworld, Number: &two}); err != nil {
		t.Fatal(err)
	}
	// A new series by name; the book's first author becomes its author.
	three := 3.0
	res, err := svc.SetSeries(ctx, mort, library.SeriesChange{NewTitle: " Death ", Number: &three})
	if err != nil || res.SeriesID == nil || res.Title != "Death" {
		t.Fatalf("new series: %+v %v", res, err)
	}
	// The same title again joins the series instead of making a second one.
	again, err := svc.SetSeries(ctx, mort, library.SeriesChange{NewTitle: "death", Number: &three})
	if err != nil || *again.SeriesID != *res.SeriesID {
		t.Fatalf("same title: %+v %v", again, err)
	}

	check := func(when string) {
		t.Helper()
		if got := e.count(`SELECT COUNT(*) FROM books WHERE id = ? AND series_id = ? AND number = 2 AND series_manual = 1`, omens, discworld); got != 1 {
			t.Errorf("%s: Good Omens is not volume 2 of Discworld", when)
		}
		if got := e.count(`SELECT COUNT(*) FROM books b JOIN series s ON s.id = b.series_id WHERE b.id = ? AND s.title = 'Death' AND b.number = 3`, mort); got != 1 {
			t.Errorf("%s: Mort is not volume 3 of Death", when)
		}
		if got := e.count(`SELECT COUNT(*) FROM metadata_field_sources WHERE target_type = 'book' AND target_id = ? AND field = 'number' AND kind = 'manual'`, omens); got != 1 {
			t.Errorf("%s: the number has no manual origin", when)
		}
		if got := e.count(`SELECT COUNT(*) FROM series WHERE title = 'Death'`); got != 1 {
			t.Errorf("%s: series Death = %d", when, got)
		}
	}
	check("after the change")
	if got := e.count(`SELECT COUNT(*) FROM search_fts WHERE search_fts MATCH 'alt:discworld'`); got != 2 {
		t.Errorf("search entries of Discworld books = %d, want 2", got)
	}

	e.scan(false)
	check("after a scan")
	// Changed files are read again, as is everything on a forced scan.
	for _, rel := range []string{"Terry Pratchett/Good Omens (1990).epub", "Terry Pratchett/Mort.epub"} {
		touch(t, filepath.Join(e.root, rel))
	}
	e.scan(false)
	check("after a scan of changed files")
	if r := e.scan(true); r.Updated < 3 {
		t.Fatalf("forced scan did not read the files: %+v", r)
	}
	check("after a forced scan")

	// Take a book out of its series: the empty series goes, and the scanner keeps the book without one.
	r, err := svc.SetSeries(ctx, mort, library.SeriesChange{})
	if err != nil || r.SeriesID != nil || !r.OldRemoved {
		t.Fatalf("remove: %+v %v", r, err)
	}
	e.scan(true)
	if got := e.count(`SELECT COUNT(*) FROM books WHERE id = ? AND series_id IS NULL AND number IS NULL`, mort); got != 1 {
		t.Error("Mort got a series back")
	}
	if got := e.count(`SELECT COUNT(*) FROM series WHERE title = 'Death'`); got != 0 {
		t.Error("the empty series stayed")
	}

	// Another library's series cannot be chosen.
	var other int64
	if err := e.db.QueryRow(`INSERT INTO libraries (name, root_path, kind) VALUES ('Other', ?, 'book') RETURNING id`, t.TempDir()).Scan(&other); err != nil {
		t.Fatal(err)
	}
	var foreign int64
	if err := e.db.QueryRow(`INSERT INTO series (library_id, scan_key, title) VALUES (?, 'x', 'Foreign') RETURNING id`, other).Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetSeries(ctx, mort, library.SeriesChange{SeriesID: &foreign}); !errors.Is(err, library.ErrSeriesNotFound) {
		t.Errorf("series of another library: %v", err)
	}
	if _, err := svc.SetSeries(ctx, 9999, library.SeriesChange{}); !errors.Is(err, library.ErrBookNotFound) {
		t.Errorf("unknown book: %v", err)
	}
}

func TestDeleteManagedBook(t *testing.T) {
	e := newEnv(t, library.KindManga)
	if _, err := e.db.Exec(`UPDATE libraries SET mode = 'managed' WHERE id = ?`, e.lib.ID); err != nil {
		t.Fatal(err)
	}
	a := e.write("Saga/Saga v01.cbz", cbz(1))
	e.write("Saga/Saga v02.cbz", cbz(2))
	e.write("Solo/Solo v01.cbz", cbz(1))
	e.scan(false)
	svc := e.books()
	ctx := context.Background()

	id := e.bookID("Saga v01")
	if _, err := e.db.Exec(`INSERT INTO users (id, username, password_hash) VALUES (1, 'u', 'x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO read_progress (user_id, book_id, locator, percent) VALUES (1, ?, '3', 0.5)`, id); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Delete(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if res.File != library.FileTrashed || fileExists(a) {
		t.Fatalf("file: %+v, still there: %v", res, fileExists(a))
	}
	if !fileExists(res.TrashPath) || !strings.HasPrefix(res.TrashPath, library.TrashDir(e.data)) {
		t.Errorf("trash path %q", res.TrashPath)
	}
	if e.count(`SELECT COUNT(*) FROM books WHERE id = ?`, id) != 0 || e.count(`SELECT COUNT(*) FROM read_progress WHERE book_id = ?`, id) != 0 {
		t.Error("the row or its progress is still there")
	}
	if got := e.count(`SELECT COUNT(*) FROM search_fts WHERE rowid = ?`, id*2+1); got != 0 {
		t.Errorf("the search entry of the book is still there")
	}
	if got := e.count(`SELECT COUNT(*) FROM search_fts WHERE search_fts MATCH 'title:saga'`); got != 2 {
		t.Errorf("search entries named Saga = %d, want the series and the other volume", got)
	}
	if res.SeriesRemoved || e.count(`SELECT COUNT(*) FROM series WHERE title = 'Saga'`) != 1 {
		t.Error("the series with another volume must stay")
	}
	// A scan does not bring it back: the file is gone from the library.
	e.scan(true)
	if e.count(`SELECT COUNT(*) FROM books`) != 2 {
		t.Error("the deleted book came back")
	}

	// The last volume takes its series and folder with it.
	solo := e.bookID("Solo v01")
	res, err = svc.Delete(ctx, solo)
	if err != nil || !res.SeriesRemoved {
		t.Fatalf("last volume: %+v %v", res, err)
	}
	if fileExists(filepath.Join(e.root, "Solo")) {
		t.Error("the empty series folder stayed")
	}
	if _, err := svc.Delete(ctx, solo); !errors.Is(err, library.ErrBookNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

func TestDeleteOutsideLibraryIsRefused(t *testing.T) {
	e := newEnv(t, library.KindBook)
	if _, err := e.db.Exec(`UPDATE libraries SET mode = 'managed' WHERE id = ?`, e.lib.ID); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "elsewhere.epub")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := e.db.QueryRow(`INSERT INTO books (library_id, path, format, title, size_bytes) VALUES (?, ?, 'epub', 'Outside', 1) RETURNING id`,
		e.lib.ID, outside).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.books().Delete(context.Background(), id); !errors.Is(err, library.ErrFileOutside) {
		t.Fatalf("delete: %v", err)
	}
	if !fileExists(outside) || e.count(`SELECT COUNT(*) FROM books WHERE id = ?`, id) != 1 {
		t.Error("something outside the library was touched")
	}
}

func TestDeleteSymlinkRemovesOnlyTheLink(t *testing.T) {
	e := newEnv(t, library.KindBook)
	if _, err := e.db.Exec(`UPDATE libraries SET mode = 'managed' WHERE id = ?`, e.lib.ID); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "real.epub")
	if err := os.WriteFile(target, mediatest.EPUB(mediatest.EPUBOptions{Title: "Linked", Authors: []string{"A B"}}), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(e.root, "A B", "Linked.epub")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks unavailable")
	}
	var id int64
	if err := e.db.QueryRow(`INSERT INTO books (library_id, path, format, title, size_bytes) VALUES (?, ?, 'epub', 'Linked', 1) RETURNING id`,
		e.lib.ID, link).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.books().Delete(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if fileExists(link) || !fileExists(target) {
		t.Errorf("link exists %v, target exists %v", fileExists(link), fileExists(target))
	}
}

func TestDeleteReadOnlyBookKeepsFileAndStaysHidden(t *testing.T) {
	e := newEnv(t, library.KindBook) // mode defaults to read-only
	a := e.write("Ann Author/Keep Me.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Keep Me", Authors: []string{"Ann Author"}}))
	e.write("Ann Author/Other.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Other", Authors: []string{"Ann Author"}}))
	e.scan(false)
	ctx := context.Background()

	res, err := e.books().Delete(ctx, e.bookID("Keep Me"))
	if err != nil {
		t.Fatal(err)
	}
	if res.File != library.FileKept || !fileExists(a) {
		t.Fatalf("a read-only library's file must stay: %+v", res)
	}
	if e.count(`SELECT COUNT(*) FROM books WHERE title = 'Keep Me'`) != 0 || e.count(`SELECT COUNT(*) FROM book_exclusions`) != 1 {
		t.Fatal("book not hidden")
	}
	for _, force := range []bool{false, true} {
		if r := e.scan(force); r.Added != 0 {
			t.Fatalf("scan (force=%v) added it again: %+v", force, r)
		}
		if e.count(`SELECT COUNT(*) FROM books WHERE title = 'Keep Me'`) != 0 {
			t.Fatalf("scan (force=%v) brought the book back", force)
		}
	}
	// Renamed on disk: found again by its fingerprint, and the new path is remembered.
	renamed := filepath.Join(e.root, "Ann Author", "Renamed.epub")
	if err := os.Rename(a, renamed); err != nil {
		t.Fatal(err)
	}
	if r := e.scan(false); r.Added != 0 || e.count(`SELECT COUNT(*) FROM books WHERE path = ?`, renamed) != 0 {
		t.Fatalf("a renamed hidden file was added: %+v", r)
	}
	if e.count(`SELECT COUNT(*) FROM book_exclusions WHERE path = ?`, renamed) != 1 {
		t.Error("the new path was not remembered")
	}
	if e.count(`SELECT COUNT(*) FROM books`) != 1 {
		t.Error("the other book is gone")
	}
}

func TestManualSeriesIsAdoptedByItsFolder(t *testing.T) {
	e := newEnv(t, library.KindManga)
	if _, err := e.db.Exec(`UPDATE libraries SET mode = 'managed' WHERE id = ?`, e.lib.ID); err != nil {
		t.Fatal(err)
	}
	old := e.write("Wolf/Lone Wolf v01.cbz", cbz(1))
	e.write("Wolf/Lone Wolf v02.cbz", cbz(2))
	e.scan(false)
	id := e.bookID("Lone Wolf v02")
	one := 2.0
	res, err := e.books().SetSeries(context.Background(), id, library.SeriesChange{NewTitle: "Cub Series", Number: &one})
	if err != nil || res.SeriesID == nil {
		t.Fatal(err)
	}
	// Organising moves the file into a folder named like the series.
	dst := filepath.Join(e.root, "Cub Series", "Cub Series v02.cbz")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(filepath.Dir(old), "Lone Wolf v02.cbz"), dst); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE books SET path = ? WHERE id = ?`, dst, id); err != nil {
		t.Fatal(err)
	}
	// A second volume of the folder, found by the scanner, joins the same series.
	e.write("Cub Series/Cub Series v01.cbz", cbz(1))
	e.scan(true)
	if n := e.count(`SELECT COUNT(*) FROM series WHERE lower(title) = 'cub series'`); n != 1 {
		t.Fatalf("series named Cub Series = %d, want 1", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM books b JOIN series s ON s.id = b.series_id WHERE s.id = ? AND s.scan_key = 'Cub Series'`, *res.SeriesID); n != 2 {
		t.Errorf("books in the adopted series = %d, want 2", n)
	}
}
