package library_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

var blue = color.RGBA{30, 60, 200, 255}

type env struct {
	t    testing.TB
	db   *sql.DB
	data string
	root string
	lib  library.Library
	s    *library.Scanner
}

func newEnv(t testing.TB, kind library.Kind) *env {
	t.Helper()
	data := t.TempDir()
	conn, err := db.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	root := t.TempDir()
	var id int64
	if err := conn.QueryRow(`INSERT INTO libraries (name, root_path, kind) VALUES ('Test', ?, ?) RETURNING id`,
		root, string(kind)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, db: conn, data: data, root: root,
		lib: library.Library{ID: id, Root: root, Kind: kind},
		s:   &library.Scanner{DB: conn, DataDir: data, Workers: 3}}
}

func (e *env) write(rel string, data []byte) string { return mediatest.Write(e.t, e.root, rel, data) }

func (e *env) scan(force bool) library.Result {
	e.t.Helper()
	res, err := e.s.Scan(context.Background(), e.lib, library.Options{Force: force})
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *env) str(q string, args ...any) string {
	e.t.Helper()
	var s sql.NullString
	if err := e.db.QueryRow(q, args...).Scan(&s); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
	return s.String
}

func (e *env) count(q string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(q, args...).Scan(&n); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
	return n
}

// touch changes a file's modification time so the scanner notices the change even on
// filesystems with coarse timestamps.
func touch(t *testing.T, p string) {
	t.Helper()
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
}

func TestScanBookLibrary(t *testing.T) {
	e := newEnv(t, library.KindBook)
	cover := mediatest.PNG(200, 300, blue)
	e.write("Terry Pratchett/author.nfo", []byte(`<author><name>Terry Pratchett</name><biography>Wrote Discworld.</biography></author>`))
	e.write("Terry Pratchett/Discworld/series.nfo", []byte(`<series><title>Discworld</title><status>ended</status><genre>Fantasy</genre><uniqueid type="openlibrary">OL1</uniqueid></series>`))
	e.write("Terry Pratchett/Discworld/01 - The Colour of Magic.epub", mediatest.EPUB(mediatest.EPUBOptions{
		Title: "The Colour of Magic", Authors: []string{"Terry Pratchett"}, Cover: cover}))
	e.write("Terry Pratchett/Discworld/04 - Mort.azw3", mediatest.MOBI("Mort", "Terry Pratchett", cover))
	e.write("Terry Pratchett/Good Omens (1990).epub", mediatest.EPUB(mediatest.EPUBOptions{
		Authors: []string{"Terry Pratchett", "Neil Gaiman"}}))
	e.write("Andrzej Sapkowski/The Last Wish.epub", mediatest.EPUB(mediatest.EPUBOptions{
		Title: "The Last Wish", Authors: []string{"Andrzej Sapkowski"}, Series: "The Witcher", SeriesIndex: "1"}))
	e.write("Andrzej Sapkowski/notes.txt", []byte("ignored"))
	e.write(".hidden/secret.epub", []byte("ignored"))

	res := e.scan(false)
	if res.Added != 4 || res.Failed != 0 {
		t.Fatalf("first scan: %+v", res)
	}
	if n := e.count(`SELECT COUNT(*) FROM series`); n != 2 {
		t.Errorf("series = %d, want Discworld and The Witcher", n)
	}
	if got := e.str(`SELECT s.title || '|' || s.status || '|' || a.name FROM series s JOIN authors a ON a.id = s.author_id WHERE s.scan_key = 'Terry Pratchett/Discworld'`); got != "Discworld|ended|Terry Pratchett" {
		t.Errorf("Discworld = %q", got)
	}
	if got := e.str(`SELECT group_concat(number || ':' || title, ', ') FROM (SELECT b.number, b.title FROM books b JOIN series s ON s.id = b.series_id WHERE s.title = 'Discworld' ORDER BY b.number)`); got != "1.0:The Colour of Magic, 4.0:Mort" {
		t.Errorf("Discworld books = %q", got)
	}
	if got := e.str(`SELECT title || '|' || year || '|' || (series_id IS NULL) FROM books WHERE path LIKE '%Good Omens%'`); got != "Good Omens|1990|1" {
		t.Errorf("Good Omens = %q", got)
	}
	if n := e.count(`SELECT COUNT(*) FROM book_authors ba JOIN books b ON b.id = ba.book_id WHERE b.title = 'Good Omens'`); n != 2 {
		t.Errorf("Good Omens authors = %d", n)
	}
	if got := e.str(`SELECT s.title || '|' || b.number FROM books b JOIN series s ON s.id = b.series_id WHERE b.title = 'The Last Wish'`); got != "The Witcher|1.0" {
		t.Errorf("The Last Wish = %q", got)
	}
	if got := e.str(`SELECT biography || '|' || sort_name FROM authors WHERE name = 'Terry Pratchett'`); got != "Wrote Discworld.|Pratchett, Terry" {
		t.Errorf("author = %q", got)
	}
	if got := e.str(`SELECT value FROM series_tags WHERE kind = 'genre'`); got != "Fantasy" {
		t.Errorf("genre = %q", got)
	}
	var colourID int64
	e.db.QueryRow(`SELECT id FROM books WHERE title = 'The Colour of Magic'`).Scan(&colourID)
	if _, err := os.Stat(library.BookCoverPath(e.data, colourID)); err != nil {
		t.Errorf("thumbnail missing: %v", err)
	}

	// Nothing changed: nothing is read again.
	if res := e.scan(false); res.Unchanged != 4 || res.Added+res.Updated+res.Removed+res.Moved != 0 {
		t.Errorf("rescan: %+v", res)
	}

	// Rename a file, delete another, change the series NFO.
	if err := os.Rename(filepath.Join(e.root, "Terry Pratchett/Discworld/01 - The Colour of Magic.epub"),
		filepath.Join(e.root, "Terry Pratchett/Discworld/01 - Colour of Magic.epub")); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(e.root, "Terry Pratchett/Good Omens (1990).epub"))
	nfo := e.write("Terry Pratchett/Discworld/series.nfo", []byte(`<series><title>Scheibenwelt</title></series>`))
	touch(t, nfo)

	res = e.scan(false)
	if res.Moved != 1 || res.Removed != 1 || res.Unchanged != 2 {
		t.Errorf("after changes: %+v", res)
	}
	if n := e.count(`SELECT COUNT(*) FROM books WHERE id = ? AND path LIKE '%01 - Colour of Magic.epub'`, colourID); n != 1 {
		t.Error("moved file did not keep its id")
	}
	if got := e.str(`SELECT title FROM series WHERE scan_key = 'Terry Pratchett/Discworld'`); got != "Scheibenwelt" {
		t.Errorf("series title after NFO change = %q", got)
	}
	if n := e.count(`SELECT COUNT(*) FROM authors WHERE name = 'Neil Gaiman'`); n != 0 {
		t.Error("orphaned author was not removed")
	}

	// A forced scan reads everything again.
	if res := e.scan(true); res.Updated != 3 {
		t.Errorf("forced scan: %+v", res)
	}
}

func TestScanMangaAndComics(t *testing.T) {
	e := newEnv(t, library.KindManga)
	page := mediatest.PNG(100, 150, blue)
	e.write("Yotsuba&!/Yotsuba&! v01.cbz", mediatest.Zip(mediatest.File{Name: "001.png", Data: page}))
	e.write("Yotsuba&!/Yotsuba&! v02.cbr", mediatest.RAR(mediatest.File{Name: "001.png", Data: page}))
	e.write("Berserk v03.cb7", mediatest.SevenZip(mediatest.File{Name: "a.png", Data: page}))
	e.write("Yotsuba&!/cover.png", mediatest.PNG(100, 150, blue))
	e.scan(false)

	if got := e.str(`SELECT group_concat(title, ', ') FROM (SELECT title FROM series ORDER BY title)`); got != "Berserk, Yotsuba&!" {
		t.Errorf("series = %q", got)
	}
	if got := e.str(`SELECT group_concat(v, ', ') FROM (SELECT b.number || '/' || b.page_count || '/' || b.format AS v FROM books b JOIN series s ON s.id = b.series_id WHERE s.title = 'Yotsuba&!' ORDER BY b.number)`); got != "1.0/1/cbz, 2.0/1/cbr" {
		t.Errorf("volumes = %q", got)
	}
	var sid int64
	e.db.QueryRow(`SELECT id FROM series WHERE title = 'Yotsuba&!'`).Scan(&sid)
	if _, err := os.Stat(library.SeriesCoverPath(e.data, sid)); err != nil {
		t.Errorf("series cover missing: %v", err)
	}

	c := newEnv(t, library.KindComic)
	c.write("Image/Saga (2012)/Saga #001 (2012).cbz", mediatest.Zip(
		mediatest.File{Name: "01.png", Data: page},
		mediatest.ComicInfo("Title", "Chapter One", "Number", "1", "Writer", "Brian K. Vaughan")))
	c.write("Image/Saga (2012)/broken #002.cbz", []byte("not a zip"))
	res := c.scan(false)
	if res.Added != 2 || res.Failed != 1 {
		t.Errorf("comic scan: %+v", res)
	}
	if got := c.str(`SELECT title || '|' || publisher || '|' || year FROM series`); got != "Saga|Image|2012" {
		t.Errorf("comic series = %q", got)
	}
	if got := c.str(`SELECT b.title || '|' || a.name || '|' || ba.role FROM books b JOIN book_authors ba ON ba.book_id = b.id JOIN authors a ON a.id = ba.author_id`); got != "Chapter One|Brian K. Vaughan|writer" {
		t.Errorf("comic book = %q", got)
	}
	if got := c.str(`SELECT scan_error IS NOT NULL FROM books WHERE path LIKE '%broken%'`); got != "1" {
		t.Error("broken file has no scan_error")
	}
}

func TestScanRefusesEmptyOrMissingFolder(t *testing.T) {
	e := newEnv(t, library.KindManga)
	p := e.write("A/A v01.cbz", mediatest.Zip(mediatest.File{Name: "1.png", Data: mediatest.PNG(5, 5, blue)}))
	e.scan(false)

	// An unmounted drive shows up as an empty folder: keep the library as it is.
	os.RemoveAll(filepath.Dir(p))
	_, err := e.s.Scan(context.Background(), e.lib, library.Options{})
	if !errors.Is(err, library.ErrLibraryUnavailable) {
		t.Fatalf("err = %v, want ErrLibraryUnavailable", err)
	}
	if n := e.count(`SELECT COUNT(*) FROM books`); n != 1 {
		t.Errorf("books = %d, want 1", n)
	}

	e.lib.Root = filepath.Join(e.root, "missing")
	if _, err := e.s.Scan(context.Background(), e.lib, library.Options{}); !errors.Is(err, library.ErrLibraryUnavailable) {
		t.Fatalf("err = %v, want ErrLibraryUnavailable", err)
	}
}

// BenchmarkRescan measures an incremental scan of an unchanged library of 5,000 volumes,
// the common case for periodic scans.
func BenchmarkRescan(b *testing.B) {
	e := newEnv(b, library.KindManga)
	page := mediatest.PNG(20, 30, blue)
	file := mediatest.Zip(mediatest.File{Name: "1.png", Data: page})
	for s := 0; s < 250; s++ {
		for v := 1; v <= 20; v++ {
			p := filepath.Join(e.root, fmt.Sprintf("Series %03d/Series %03d v%02d.cbz", s, s, v))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, file, 0o644)
		}
	}
	start := time.Now()
	if _, err := e.s.Scan(context.Background(), e.lib, library.Options{}); err != nil {
		b.Fatal(err)
	}
	b.Logf("initial scan of 5000 files: %v", time.Since(start))
	b.ResetTimer()
	for b.Loop() {
		if _, err := e.s.Scan(context.Background(), e.lib, library.Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

// Values a metadata provider wrote are replaced by what the files and series.nfo say, and the
// scanner removes the provider's claim so a later refresh does not take them back.
func TestScanTakesOverFromMetadataProviders(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("Berserk/Berserk v01.cbz", mediatest.Zip(mediatest.File{Name: "01.png", Data: mediatest.PNG(20, 30, blue)}, mediatest.ComicInfo("Series", "Berserk", "Number", "1")))
	e.scan(false)
	var seriesID, bookID int64
	e.db.QueryRow(`SELECT id FROM series`).Scan(&seriesID)
	e.db.QueryRow(`SELECT id FROM books`).Scan(&bookID)

	// A provider filled in the summary, the genres and a volume's summary; a cover came from a provider too.
	for _, q := range []string{
		`UPDATE series SET summary = 'from provider', metadata_refreshed_at = datetime('now') WHERE id = ` + fmt.Sprint(seriesID),
		`INSERT INTO metadata_field_sources (target_type, target_id, field, provider) VALUES ('series', ` + fmt.Sprint(seriesID) + `, 'summary', 'anilist'),
			('series', ` + fmt.Sprint(seriesID) + `, 'genres', 'anilist'), ('series', ` + fmt.Sprint(seriesID) + `, 'status', 'anilist'),
			('book', ` + fmt.Sprint(bookID) + `, 'summary', 'anilist')`,
		`UPDATE books SET summary = 'from provider', metadata_refreshed_at = datetime('now') WHERE id = ` + fmt.Sprint(bookID),
	} {
		if _, err := e.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// The provider cover of the series (no cover.jpg in the folder) survives forced scans.
	cover := library.SeriesCoverPath(e.data, seriesID)
	if err := os.MkdirAll(filepath.Dir(cover), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(cover, []byte("jpeg"), 0o644)

	nfo := e.write("Berserk/series.nfo", []byte(`<series><title>Berserk</title><summary>by hand</summary>
		<genre>Dark Fantasy</genre><originaltitle>ベルセルク</originaltitle><lockedfield>summary</lockedfield></series>`))
	touch(t, nfo)
	e.scan(true)

	if got := e.str(`SELECT summary FROM series`); got != "by hand" {
		t.Errorf("series summary %q", got)
	}
	if got := e.str(`SELECT original_title FROM series`); got != "ベルセルク" {
		t.Errorf("original title %q", got)
	}
	var fields string
	e.db.QueryRow(`SELECT group_concat(field) FROM (SELECT field FROM metadata_field_sources WHERE target_type = 'series' AND kind = 'provider' ORDER BY field)`).Scan(&fields)
	if fields != "status" {
		t.Errorf("series fields still attributed to a provider: %q (only status was not set by the NFO)", fields)
	}
	if got := e.str(`SELECT group_concat(field) FROM (SELECT field FROM metadata_field_sources WHERE target_type = 'series' AND kind = 'nfo' ORDER BY field)`); !strings.Contains(got, "summary") || !strings.Contains(got, "genres") {
		t.Errorf("fields read from series.nfo are not recorded as such: %q", got)
	}
	if got := e.str(`SELECT field FROM series_locked_fields`); got != "summary" {
		t.Errorf("locked fields %q", got)
	}
	if got := e.str(`SELECT metadata_refreshed_at IS NULL FROM series`); got != "1" {
		t.Error("the series was not marked for a new metadata lookup after its NFO changed")
	}
	// The file was re-read: its values replace the provider's, and the volume is looked up again.
	if n := e.count(`SELECT COUNT(*) FROM metadata_field_sources WHERE target_type = 'book'`); n != 0 {
		t.Errorf("%d volume fields still attributed to a provider", n)
	}
	if got := e.str(`SELECT metadata_refreshed_at IS NULL FROM books`); got != "1" {
		t.Error("volume not marked for a new lookup")
	}
	if _, err := os.Stat(cover); err != nil {
		t.Errorf("the provider's series cover was deleted by a forced scan: %v", err)
	}
}

func TestAfterScanHook(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("Berserk/Berserk v01.cbz", mediatest.Zip(mediatest.File{Name: "01.png", Data: mediatest.PNG(20, 30, blue)}, mediatest.ComicInfo("Series", "Berserk", "Number", "1")))
	m := library.NewManager(context.Background(), e.s, 0)
	got := make(chan int64, 1)
	m.AfterScan = func(_ context.Context, libID int64) { got <- libID }
	if err := m.Start(e.lib.ID, false); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	select {
	case id := <-got:
		if id != e.lib.ID {
			t.Errorf("library %d", id)
		}
	default:
		t.Error("AfterScan was not called")
	}
}

func TestScanSeveralRoots(t *testing.T) {
	e := newEnv(t, library.KindManga)
	second := t.TempDir()
	e.lib.Roots = []string{e.root, second}
	page := mediatest.Zip(mediatest.File{Name: "1.png", Data: mediatest.PNG(10, 10, blue)})
	e.write("Saga/Saga v01.cbz", page)
	mediatest.Write(t, second, "Saga/Saga v02.cbz", mediatest.Zip(mediatest.File{Name: "1.png", Data: mediatest.PNG(12, 12, blue)}))
	mediatest.Write(t, second, "Other/Other v01.cbz", page)

	res := e.scan(false)
	if res.Added != 3 {
		t.Fatalf("added %d, want 3", res.Added)
	}
	if n := e.count(`SELECT COUNT(*) FROM series`); n != 2 {
		t.Errorf("series: %d, want 2 (same-named folders are one series)", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM books WHERE series_id = (SELECT id FROM series WHERE title = 'Saga')`); n != 2 {
		t.Errorf("Saga volumes: %d, want 2", n)
	}
	if res := e.scan(false); res.Unchanged != 3 || res.Removed != 0 {
		t.Errorf("rescan: %+v", res)
	}

	// A file moving from one root to the other is the same book.
	if err := os.Rename(filepath.Join(second, "Other/Other v01.cbz"), filepath.Join(e.root, "Other-v01.cbz")); err != nil {
		t.Fatal(err)
	}
	if res := e.scan(false); res.Moved != 1 {
		t.Errorf("move between roots: %+v", res)
	}

	// An unmounted (here: missing) root aborts the scan without removing anything.
	if err := os.RemoveAll(second); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Scan(context.Background(), e.lib, library.Options{}); !errors.Is(err, library.ErrLibraryUnavailable) {
		t.Errorf("missing root: %v", err)
	}
	// So does an emptied one that held books.
	if err := os.Mkdir(second, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Scan(context.Background(), e.lib, library.Options{}); !errors.Is(err, library.ErrLibraryUnavailable) {
		t.Errorf("empty root: %v", err)
	}
	if n := e.count(`SELECT COUNT(*) FROM books`); n != 3 {
		t.Errorf("books after aborted scans: %d, want 3", n)
	}
}

// Scans of several libraries run at the same time at startup. Their transactions must take the write
// lock up front: a deferred transaction that upgrades from read to write fails at once with SQLITE_BUSY,
// busy_timeout does not apply.
func TestConcurrentScans(t *testing.T) {
	data := t.TempDir()
	conn, err := db.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	s := &library.Scanner{DB: conn, DataDir: data, Workers: 2}
	var libs []library.Library
	for i := range 6 {
		root := t.TempDir()
		for j := range 15 {
			mediatest.Write(t, root, fmt.Sprintf("S%d/S%d v%02d.cbz", j, j, j+1), mediatest.Zip(
				mediatest.File{Name: "1.png", Data: mediatest.PNG(10+i, 10+j, blue)}))
		}
		var id int64
		if err := conn.QueryRow(`INSERT INTO libraries (name, root_path, kind) VALUES (?, ?, 'manga') RETURNING id`,
			fmt.Sprintf("L%d", i), root).Scan(&id); err != nil {
			t.Fatal(err)
		}
		libs = append(libs, library.Library{ID: id, Root: root, Kind: library.KindManga})
	}
	errs := make(chan error, len(libs))
	for _, l := range libs {
		go func() {
			_, err := s.Scan(context.Background(), l, library.Options{})
			errs <- err
		}()
	}
	for range libs {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}

// Several big libraries scanning at once (all of them do at startup) must all complete: a scan used to keep
// its write transaction open while it read files, so another library's scan (or any other writer) waited
// out busy_timeout and failed with SQLITE_BUSY, leaving that library half scanned. While they scan, a
// bystander keeps writing small transactions, as metadata jobs and the UI do.
func TestConcurrentScansComplete(t *testing.T) {
	data := t.TempDir()
	conn, err := db.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	s := &library.Scanner{DB: conn, DataDir: data, Workers: 2}

	const nLibs, nSeries, nVols = 3, 120, 5
	var libs []library.Library
	for i := range nLibs {
		root := t.TempDir()
		for j := range nSeries {
			for v := 1; v <= nVols; v++ {
				mediatest.Write(t, root, fmt.Sprintf("S%03d/S%03d v%02d.cbz", j, j, v), mediatest.Zip(
					mediatest.File{Name: "1.png", Data: mediatest.PNG(8+i, 8+j%50, color.RGBA{uint8(j), uint8(v * 40), uint8(i * 80), 255})}))
			}
		}
		var id int64
		if err := conn.QueryRow(`INSERT INTO libraries (name, root_path, kind) VALUES (?, ?, 'manga') RETURNING id`,
			fmt.Sprintf("L%d", i), root).Scan(&id); err != nil {
			t.Fatal(err)
		}
		libs = append(libs, library.Library{ID: id, Root: root, Kind: library.KindManga})
	}

	stop := make(chan struct{})
	probeErr := make(chan error, 1)
	go func() {
		defer close(probeErr)
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
			}
			if _, err := conn.Exec(`UPDATE libraries SET name = name`); err != nil {
				probeErr <- err
				return
			}
		}
	}()

	type out struct {
		res library.Result
		err error
	}
	results := make(chan out, nLibs)
	for _, l := range libs {
		go func() {
			res, err := s.Scan(context.Background(), l, library.Options{})
			results <- out{res, err}
		}()
	}
	for range libs {
		o := <-results
		if o.err != nil {
			t.Error(o.err)
		} else if o.res.Added != nSeries*nVols {
			t.Errorf("added %d books, want %d", o.res.Added, nSeries*nVols)
		}
	}
	close(stop)
	if err := <-probeErr; err != nil {
		t.Errorf("a bystanding writer failed during the scans: %v", err)
	}

	for _, l := range libs {
		var books, series int
		var last sql.NullString
		conn.QueryRow(`SELECT COUNT(*) FROM books WHERE library_id = ?`, l.ID).Scan(&books)
		conn.QueryRow(`SELECT COUNT(*) FROM series WHERE library_id = ?`, l.ID).Scan(&series)
		conn.QueryRow(`SELECT last_scan_at FROM libraries WHERE id = ?`, l.ID).Scan(&last)
		if books != nSeries*nVols || series != nSeries || !last.Valid {
			t.Errorf("library %d: %d books, %d series, last_scan_at %v; want %d, %d, set", l.ID, books, series, last, nSeries*nVols, nSeries)
		}
	}
}

func TestScanReportsAddedBooksAndFirstScan(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("A/One (2000).epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "One"}))
	res := e.scan(false)
	if !res.Initial || len(res.AddedIDs) != 1 {
		t.Fatalf("first scan: %+v", res)
	}
	e.write("A/Two (2001).epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Two"}))
	res = e.scan(false)
	if res.Initial || res.Added != 1 || len(res.AddedIDs) != 1 {
		t.Fatalf("second scan: %+v", res)
	}
	var title string
	if err := e.db.QueryRow(`SELECT title FROM books WHERE id = ?`, res.AddedIDs[0]).Scan(&title); err != nil || title != "Two" {
		t.Errorf("added book: %q %v", title, err)
	}
	// A moved file is not new.
	if err := os.Rename(filepath.Join(e.root, "A", "Two (2001).epub"), filepath.Join(e.root, "A", "Two b (2001).epub")); err != nil {
		t.Fatal(err)
	}
	if res = e.scan(false); res.Moved != 1 || len(res.AddedIDs) != 0 {
		t.Errorf("moved: %+v", res)
	}
}

func TestManagerOnAddedSkipsTheFirstScan(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("A/One (2000).epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "One"}))
	m := library.NewManager(context.Background(), e.s, 0)
	var got [][]int64
	m.OnAdded = func(_ context.Context, _ int64, ids []int64) { got = append(got, ids) }
	scan := func() error {
		err := m.ScanNow(context.Background(), e.lib.ID)
		m.Wait() // the hooks run after the status says the scan is over
		return err
	}
	if err := scan(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("the first scan reported its existing files as new: %v", got)
	}
	e.write("A/Two (2001).epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Two"}))
	if err := scan(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0]) != 1 {
		t.Fatalf("OnAdded calls: %v", got)
	}
	if err := scan(); err != nil || len(got) != 1 {
		t.Errorf("an unchanged scan called OnAdded: %v %v", got, err)
	}
}

func TestKepubFilesAreNamedWithoutTheExtension(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("Frank Herbert/Dune (1965).kepub.epub", mediatest.EPUB(mediatest.EPUBOptions{}))
	e.write("Frank Herbert/Dune Messiah.kepub", mediatest.EPUB(mediatest.EPUBOptions{}))
	e.scan(false)
	rows, err := e.db.Query(`SELECT title, format, COALESCE(year, 0) FROM books ORDER BY title`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var title, format string
		var year int
		rows.Scan(&title, &format, &year)
		got = append(got, fmt.Sprintf("%s|%s|%d", title, format, year))
	}
	want := []string{"Dune|epub|1965", "Dune Messiah|epub|0"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("books %v, want %v", got, want)
	}
	if library.Stem("a/Title.KEPUB.epub") != "a/Title" || library.Stem("Title.epub") != "Title" {
		t.Error("Stem")
	}
}

func TestScanIgnoresTheConversionWorkingFolder(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("S/S v01.cbz", mediatest.Zip(mediatest.File{Name: "1.png", Data: mediatest.PNG(8, 8, blue)}))
	e.write(".tsundoku-tmp/job-1-x/out.cbz", mediatest.Zip(mediatest.File{Name: "1.png", Data: mediatest.PNG(8, 8, blue)}))
	res := e.scan(false)
	if res.Added != 1 {
		t.Errorf("scan: %+v", res)
	}
}

func TestFileNameNumberBeatsWrongComicInfo(t *testing.T) {
	e := newEnv(t, library.KindManga)
	png := mediatest.File{Name: "01.png", Data: mediatest.PNG(20, 30, color.RGBA{B: 255, A: 255})}
	e.write("One Piece (2001)/One Piece - 042 - Die Piraten vs. CP 9.cbz", mediatest.Zip(png,
		mediatest.ComicInfo("Series", "One Piece", "Number", "9", "Volume", "2001")))
	e.write("One Piece (2001)/One Piece - 064 - 100.000 vs. 10.cbz", mediatest.Zip(png,
		mediatest.ComicInfo("Series", "One Piece", "Number", "10", "Volume", "2001")))
	e.scan(false)
	q := `SELECT number FROM books WHERE path LIKE ?`
	if got := e.str(q, "% - 042 - %"); got != "42" {
		t.Errorf("042: number = %q, want 42", got)
	}
	if got := e.str(q, "% - 064 - %"); got != "64" {
		t.Errorf("064: number = %q, want 64", got)
	}

	// Numbers stored by an older version are corrected by a normal rescan of unchanged files,
	// unless they are locked.
	e.db.Exec(`UPDATE books SET number = 9 WHERE path LIKE '% - 042 - %'`)
	e.db.Exec(`UPDATE books SET number = 10 WHERE path LIKE '% - 064 - %'`)
	e.db.Exec(`INSERT INTO book_locked_fields SELECT id, 'number' FROM books WHERE path LIKE '% - 064 - %'`)
	if res := e.scan(false); res.Unchanged != 2 {
		t.Fatalf("unchanged = %d, want 2", res.Unchanged)
	}
	if got := e.str(q, "% - 042 - %"); got != "42" {
		t.Errorf("rescan 042: number = %q, want 42", got)
	}
	if got := e.str(q, "% - 064 - %"); got != "10" {
		t.Errorf("rescan 064 (locked): number = %q, want 10", got)
	}
}

func TestSeriesNameWithNumberIsNotTakenAsVolume(t *testing.T) {
	e := newEnv(t, library.KindManga)
	png := mediatest.File{Name: "01.png", Data: mediatest.PNG(20, 30, color.RGBA{B: 255, A: 255})}
	for _, n := range []string{"001 - Band 1", "002 - Band 2", "010 - Band 10"} {
		e.write("Kaiju No. 8 (2021)/Kaiju No. 8 - "+n+".cbz", mediatest.Zip(png))
	}
	e.scan(false)
	q := `SELECT number FROM books WHERE path LIKE ?`
	for _, c := range []struct{ file, want string }{{"%001 - Band 1.cbz", "1"}, {"%002 - Band 2.cbz", "2"}, {"%010 - Band 10.cbz", "10"}} {
		if got := e.str(q, c.file); got != c.want {
			t.Errorf("%s: number = %q, want %q", c.file, got, c.want)
		}
	}

	// A wrong number stored by the buggy parser (8 everywhere) is repaired by a normal rescan.
	e.db.Exec(`UPDATE books SET number = 8`)
	if res := e.scan(false); res.Unchanged != 3 {
		t.Fatalf("unchanged = %d, want 3", res.Unchanged)
	}
	for _, c := range []struct{ file, want string }{{"%001 - Band 1.cbz", "1"}, {"%002 - Band 2.cbz", "2"}, {"%010 - Band 10.cbz", "10"}} {
		if got := e.str(q, c.file); got != c.want {
			t.Errorf("rescan %s: number = %q, want %q", c.file, got, c.want)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM metadata_field_sources WHERE field = 'number'`); n != 0 {
		t.Errorf("the repair must not record a number origin, got %d", n)
	}
}
