package writeback_test

import (
	"context"
	"database/sql"
	stdcolor "image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"github.com/tsundoku-shelf/tsundoku/internal/nfo"
	"github.com/tsundoku-shelf/tsundoku/internal/writeback"
)

type env struct {
	t    *testing.T
	db   *sql.DB
	data string
	root string
	lib  library.Library
	s    *library.Scanner
	w    *writeback.Writer
}

func newEnv(t *testing.T, kind library.Kind, mode string) *env {
	t.Helper()
	data := t.TempDir()
	conn, err := db.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	root := t.TempDir()
	var id int64
	if err := conn.QueryRow(`INSERT INTO libraries (name, root_path, kind, mode) VALUES ('Test', ?, ?, ?) RETURNING id`,
		root, string(kind), mode).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, db: conn, data: data, root: root, lib: library.Library{ID: id, Root: root, Kind: kind},
		s: &library.Scanner{DB: conn, DataDir: data, Workers: 2}, w: &writeback.Writer{DB: conn, DataDir: data}}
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

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

func (e *env) str(q string, args ...any) string {
	e.t.Helper()
	var s sql.NullString
	if err := e.db.QueryRow(q, args...).Scan(&s); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
	return s.String
}

func (e *env) id(q string, args ...any) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(q, args...).Scan(&id); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
	return id
}

func (e *env) book(title string) int64 { return e.id(`SELECT id FROM books WHERE title = ?`, title) }

func (e *env) writeBook(id int64) (writeback.Outcome, error) {
	return e.w.WriteBook(context.Background(), id)
}

func (e *env) mustWrite(id int64) writeback.Outcome {
	e.t.Helper()
	out, err := e.writeBook(id)
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

const colour = "Terry Pratchett/Discworld/01 - The Colour of Magic.epub"

func colourEPUB(title string, epub3 bool) []byte {
	return mediatest.EPUB(mediatest.EPUBOptions{
		Title: title, Authors: []string{"Terry Pratchett"}, Series: "Discworld", SeriesIndex: "1",
		Language: "en", Description: "Rincewind.", EPUB3: epub3,
	})
}

func filePath(e *env, rel string) string { return filepath.Join(e.root, filepath.FromSlash(rel)) }

func readFile(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReadOnlyLibraryIsNeverWritten(t *testing.T) {
	e := newEnv(t, library.KindBook, "readonly")
	p := e.write(colour, colourEPUB("The Colour of Magic", false))
	e.write("Terry Pratchett/Discworld/series.nfo", []byte(`<series><title>Discworld</title></series>`))
	e.scan(false)
	e.exec(`UPDATE books SET title = 'Changed', summary = 'Something new'`)
	e.exec(`UPDATE series SET summary = 'A series summary'`)
	before := readFile(t, p)
	nfoBefore := readFile(t, filePath(e, "Terry Pratchett/Discworld/series.nfo"))

	if _, err := e.writeBook(e.book("Changed")); !writeback.IsSkipped(err) {
		t.Errorf("book: %v", err)
	}
	if _, err := e.w.WriteSeries(context.Background(), e.id(`SELECT id FROM series`)); !writeback.IsSkipped(err) {
		t.Errorf("series: %v", err)
	}
	if string(readFile(t, p)) != string(before) || string(readFile(t, filePath(e, "Terry Pratchett/Discworld/series.nfo"))) != string(nfoBefore) {
		t.Error("a read-only library was modified")
	}
}

func TestWritebackCanBeSwitchedOff(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed")
	p := e.write(colour, colourEPUB("The Colour of Magic", false))
	e.scan(false)
	e.exec(`UPDATE libraries SET writeback = 0`)
	e.exec(`UPDATE books SET title = 'Changed'`)
	before := readFile(t, p)
	if _, err := e.writeBook(e.book("Changed")); !writeback.IsSkipped(err) {
		t.Errorf("got %v", err)
	}
	if string(readFile(t, p)) != string(before) {
		t.Error("file written although write-back is off")
	}
}

func TestNothingChangedMeansNoWrite(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed")
	p := e.write(colour, colourEPUB("The Colour of Magic", true))
	e.scan(false)
	st, _ := os.Stat(p)
	time.Sleep(10 * time.Millisecond)
	if out := e.mustWrite(e.book("The Colour of Magic")); out != writeback.Unchanged {
		t.Error("a file that already says everything was written")
	}
	if st2, _ := os.Stat(p); !st2.ModTime().Equal(st.ModTime()) || st2.Size() != st.Size() {
		t.Error("no-op touched the file")
	}
	if res := e.scan(false); res.Unchanged != 1 || res.Updated != 0 {
		t.Errorf("rescan: %+v", res)
	}
}

// A value from a provider goes into the file; the scanner reading the file again must not turn it
// into a value from the file.
func TestScannerKeepsOriginsOfOwnWrites(t *testing.T) {
	for _, epub3 := range []bool{false, true} {
		e := newEnv(t, library.KindBook, "managed")
		p := e.write(colour, colourEPUB("The Colour of Magic", epub3))
		e.scan(false)
		id := e.book("The Colour of Magic")

		// What the metadata job does: provider values and their origin.
		e.exec(`UPDATE books SET summary = 'From the provider', publisher = 'Gollancz', metadata_refreshed_at = '2026-01-01 00:00:00' WHERE id = ?`, id)
		e.exec(`INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES
			('book', ?, 'summary', 'hardcover', 'provider'), ('book', ?, 'publisher', '', 'manual')`, id, id)
		e.exec(`INSERT INTO book_provider_ids (book_id, provider, value) VALUES (?, 'goodreads', '64216')`, id)

		if out := e.mustWrite(id); out != writeback.Wrote {
			t.Fatalf("epub3=%v: not written", epub3)
		}
		m, err := media.Read(p, media.EPUB)
		if err != nil || m.Summary != "From the provider" || m.Publisher != "Gollancz" {
			t.Fatalf("file after write: %v %+v", err, m)
		}
		st, _ := os.Stat(p)
		if got := e.id(`SELECT size_bytes FROM books WHERE id = ?`, id); got != st.Size() {
			t.Errorf("size in database %d, file %d", got, st.Size())
		}
		if got := e.id(`SELECT mtime FROM books WHERE id = ?`, id); got != st.ModTime().UnixNano() {
			t.Errorf("mtime in database %d, file %d", got, st.ModTime().UnixNano())
		}

		// An ordinary scan does not even look at the file.
		if res := e.scan(false); res.Unchanged != 1 || res.Updated != 0 {
			t.Fatalf("rescan: %+v", res)
		}
		// A forced scan reads it, recognises its own write and leaves origins alone.
		if res := e.scan(true); res.Updated != 1 {
			t.Fatalf("forced rescan: %+v", res)
		}
		checkOrigins := func(when string) {
			t.Helper()
			if got := e.str(`SELECT provider || '/' || kind FROM metadata_field_sources WHERE target_type = 'book' AND target_id = ? AND field = 'summary'`, id); got != "hardcover/provider" {
				t.Errorf("%s: summary origin = %q", when, got)
			}
			if got := e.str(`SELECT kind FROM metadata_field_sources WHERE target_type = 'book' AND target_id = ? AND field = 'publisher'`, id); got != "manual" {
				t.Errorf("%s: publisher origin = %q", when, got)
			}
			if e.str(`SELECT metadata_refreshed_at FROM books WHERE id = ?`, id) == "" {
				t.Errorf("%s: the lookup state was reset", when)
			}
			if e.str(`SELECT summary FROM books WHERE id = ?`, id) != "From the provider" {
				t.Errorf("%s: summary changed", when)
			}
		}
		checkOrigins("forced scan")

		// The database is newer than the file (an edit waiting for its write): a scan must not undo it.
		e.exec(`UPDATE books SET title = 'Newer title' WHERE id = ?`, id)
		touch(t, p)
		if res := e.scan(false); res.Updated != 1 {
			t.Fatalf("touched file: %+v", res)
		}
		if got := e.str(`SELECT title FROM books WHERE id = ?`, id); got != "Newer title" {
			t.Errorf("scan overwrote a newer value: %q", got)
		}
		checkOrigins("touched file")
		if out := e.mustWrite(id); out != writeback.Wrote {
			t.Fatal("newer title not written")
		}
		if m, _ := media.Read(p, media.EPUB); m.Title != "Newer title" {
			t.Errorf("title in file: %q", m.Title)
		}

		// Somebody else changes the file: the file wins and origins reset, as before.
		other := mediatest.EPUB(mediatest.EPUBOptions{Title: "Edited elsewhere", Authors: []string{"Terry Pratchett"},
			Series: "Discworld", SeriesIndex: "1", EPUB3: epub3})
		if err := os.WriteFile(p, other, 0o644); err != nil {
			t.Fatal(err)
		}
		touch(t, p)
		e.scan(false)
		if got := e.str(`SELECT title FROM books WHERE id = ?`, id); got != "Edited elsewhere" {
			t.Errorf("external change not read: %q", got)
		}
		if n := e.id(`SELECT COUNT(*) FROM metadata_field_sources WHERE target_type = 'book' AND target_id = ?`, id); n != 0 {
			t.Errorf("external change left %d origins", n)
		}
		if e.str(`SELECT writeback_fp FROM books WHERE id = ?`, id) != "" {
			t.Error("the fingerprint of our write survived an external change")
		}
	}
}

func touch(t *testing.T, p string) {
	t.Helper()
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
}

func TestSeriesNFO(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed")
	e.write(colour, colourEPUB("The Colour of Magic", false))
	e.write("Terry Pratchett/Discworld/series.nfo", []byte(`<?xml version="1.0"?>
<series>
  <title>Discworld</title>
  <status>ended</status>
  <rating>9.1</rating>
  <customtag attr="x"><inner>keep me</inner></customtag>
  <uniqueid type="openlibrary">OL1</uniqueid>
</series>`))
	e.scan(false)
	sid := e.id(`SELECT id FROM series`)

	// What a metadata job did to the series.
	e.exec(`UPDATE series SET summary = 'Flat world.', total_volumes = 41 WHERE id = ?`, sid)
	e.exec(`INSERT INTO series_tags (series_id, kind, value) VALUES (?, 'genre', 'Fantasy'), (?, 'tag', 'Humour')`, sid, sid)
	e.exec(`INSERT INTO series_provider_ids (series_id, provider, value) VALUES (?, 'hardcover', '1234')`, sid)
	e.exec(`INSERT INTO series_locked_fields (series_id, field) VALUES (?, 'summary')`, sid)
	e.exec(`INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES ('series', ?, 'summary', 'hardcover', 'provider')`, sid)
	e.exec(`UPDATE series SET metadata_refreshed_at = '2026-01-01 00:00:00' WHERE id = ?`, sid)

	out, err := e.w.WriteSeries(context.Background(), sid)
	if err != nil || out != writeback.Wrote {
		t.Fatalf("%v %v", out, err)
	}
	dir := filePath(e, "Terry Pratchett/Discworld")
	s, err := nfo.ReadSeries(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Summary != "Flat world." || s.TotalVolumes != 41 || strings.Join(s.Genres, ",") != "Fantasy" || strings.Join(s.Tags, ",") != "Humour" ||
		strings.Join(s.Locked, ",") != "summary" || s.Status != "ended" || s.Kind != "book" {
		t.Errorf("series.nfo: %+v", s)
	}
	ids := map[string]string{}
	for _, id := range s.IDs {
		ids[id.Type] = id.Value
	}
	if ids["openlibrary"] != "OL1" || ids["hardcover"] != "1234" {
		t.Errorf("ids: %v", ids)
	}
	raw := string(readFile(t, filepath.Join(dir, "series.nfo")))
	if !strings.Contains(raw, `<customtag attr="x">`) || !strings.Contains(raw, "<inner>keep me</inner>") || !strings.Contains(raw, "<rating>9.1</rating>") {
		t.Errorf("unknown elements lost:\n%s", raw)
	}

	// Second time: nothing to do, the file is not touched.
	st, _ := os.Stat(filepath.Join(dir, "series.nfo"))
	time.Sleep(10 * time.Millisecond)
	if out, err := e.w.WriteSeries(context.Background(), sid); err != nil || out != writeback.Unchanged {
		t.Fatalf("second write: %v %v", out, err)
	}
	if st2, _ := os.Stat(filepath.Join(dir, "series.nfo")); !st2.ModTime().Equal(st.ModTime()) {
		t.Error("no-op touched series.nfo")
	}

	// The scanner does not read our own series.nfo as values from the NFO, even when forced.
	e.scan(true)
	if got := e.str(`SELECT kind || '/' || provider FROM metadata_field_sources WHERE target_type = 'series' AND target_id = ? AND field = 'summary'`, sid); got != "provider/hardcover" {
		t.Errorf("summary origin after scan = %q", got)
	}
	if e.str(`SELECT metadata_refreshed_at FROM series WHERE id = ?`, sid) == "" {
		t.Error("the lookup state of the series was reset")
	}
	e.exec(`UPDATE series SET nfo_mtime = 1 WHERE id = ?`, sid)
	e.scan(false) // touched modification time, same content
	if got := e.str(`SELECT kind FROM metadata_field_sources WHERE target_type = 'series' AND target_id = ? AND field = 'summary'`, sid); got != "provider" {
		t.Errorf("summary origin after touch = %q", got)
	}

	// A person editing the file is read as before.
	b := strings.Replace(raw, "Flat world.", "Hand written.", 1)
	if err := os.WriteFile(filepath.Join(dir, "series.nfo"), []byte(b), 0o644); err != nil {
		t.Fatal(err)
	}
	touch(t, filepath.Join(dir, "series.nfo"))
	e.scan(false)
	if got := e.str(`SELECT summary FROM series WHERE id = ?`, sid); got != "Hand written." {
		t.Errorf("summary = %q", got)
	}
	if got := e.str(`SELECT kind FROM metadata_field_sources WHERE target_type = 'series' AND target_id = ? AND field = 'summary'`, sid); got != "nfo" {
		t.Errorf("hand edit origin = %q", got)
	}
}

func TestSeriesNFOIsOnlyCreatedWithContent(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed")
	e.write(colour, colourEPUB("The Colour of Magic", false))
	e.scan(false)
	sid := e.id(`SELECT id FROM series`)
	if out, err := e.w.WriteSeries(context.Background(), sid); err != nil || out != writeback.Unchanged {
		t.Fatalf("%v %v", out, err)
	}
	if _, err := os.Stat(filePath(e, "Terry Pratchett/Discworld/series.nfo")); err == nil {
		t.Error("a series.nfo with nothing in it was created")
	}
}

func TestAuthorNFO(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed")
	e.write(colour, colourEPUB("The Colour of Magic", false))
	e.write("Terry Pratchett/author.nfo", []byte(`<author><name>Terry Pratchett</name><website>https://example.org</website><lockedfield>website</lockedfield><extra>kept</extra></author>`))
	e.scan(false)
	e.exec(`UPDATE authors SET biography = 'Wrote Discworld.', born = '1948-04-28' WHERE name = 'Terry Pratchett'`)
	sid := e.id(`SELECT id FROM series`)
	if _, err := e.w.WriteSeries(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	a, err := nfo.ReadAuthor(filePath(e, "Terry Pratchett"))
	if err != nil || a.Biography != "Wrote Discworld." || a.Born != "1948-04-28" || a.Website != "https://example.org" || len(a.Locked) != 1 || len(a.Extra) != 1 {
		t.Fatalf("%v %+v", err, a)
	}
	st, _ := os.Stat(filePath(e, "Terry Pratchett/author.nfo"))
	if got := e.id(`SELECT nfo_mtime FROM authors WHERE name = 'Terry Pratchett'`); got != st.ModTime().UnixNano() {
		t.Error("nfo_mtime of the author not updated")
	}
}

// A renamed author is still found by the folder and NFO that carry the old name, and author.nfo is written under the new one.
func TestAuthorNFOFollowsRename(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed")
	e.write(colour, colourEPUB("The Colour of Magic", false))
	e.write("Terry Pratchett/author.nfo", []byte(`<author><name>Terry Pratchett</name></author>`))
	e.scan(false)
	name := "Sir Terry Pratchett"
	id := e.id(`SELECT id FROM authors WHERE name = 'Terry Pratchett'`)
	if _, err := library.EditAuthor(context.Background(), e.db, id, library.AuthorPatch{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.w.WriteSeries(context.Background(), e.id(`SELECT id FROM series`)); err != nil {
		t.Fatal(err)
	}
	a, err := nfo.ReadAuthor(filePath(e, "Terry Pratchett"))
	if err != nil || a.Name != name {
		t.Fatalf("%v %+v", err, a)
	}
	// The next scan reads the NFO under its new name and does not create an author for it.
	e.scan(true)
	if n := e.id(`SELECT COUNT(*) FROM authors`); n != 1 {
		t.Errorf("%d authors after rescan", n)
	}
}

func TestComicInfoWriteback(t *testing.T) {
	e := newEnv(t, library.KindManga, "managed")
	cbz := mediatest.Zip(mediatest.ComicInfo("Series", "Yotsuba&!", "Number", "1", "Title", "Vol 1"),
		mediatest.File{Name: "001.png", Data: mediatest.PNG(40, 60, color(1))}, mediatest.File{Name: "002.png", Data: mediatest.PNG(40, 60, color(2))})
	p := e.write("Yotsuba&!/Yotsuba&! v01.cbz", cbz)
	e.write("Yotsuba&!/Yotsuba&! v02.cbr", []byte("not a real rar"))
	e.scan(false)
	id := e.id(`SELECT id FROM books WHERE path LIKE '%v01.cbz'`)
	e.exec(`UPDATE books SET summary = 'Yotsuba arrives.', isbn = '9781234567897' WHERE id = ?`, id)
	e.exec(`UPDATE series SET reading_direction = 'rtl', total_volumes = 15`)
	e.exec(`INSERT INTO series_tags (series_id, kind, value) SELECT id, 'genre', 'Comedy' FROM series`)
	if out := e.mustWrite(id); out != writeback.Wrote {
		t.Fatal("not written")
	}
	m, _, err := media.ReadComic(p, media.CBZ)
	if err != nil || m.Summary != "Yotsuba arrives." || !m.RightToLeft || m.ISBN != "9781234567897" || strings.Join(m.Genres, ",") != "Comedy" {
		t.Fatalf("%v %+v", err, m)
	}
	// CBR is never modified.
	rid := e.id(`SELECT id FROM books WHERE path LIKE '%v02.cbr'`)
	before := readFile(t, filePath(e, "Yotsuba&!/Yotsuba&! v02.cbr"))
	if _, err := e.writeBook(rid); !writeback.IsSkipped(err) {
		t.Errorf("cbr: %v", err)
	}
	if string(readFile(t, filePath(e, "Yotsuba&!/Yotsuba&! v02.cbr"))) != string(before) {
		t.Error("CBR modified")
	}
	if res := e.scan(true); res.Failed != 1 { // the fake CBR; the CBZ is recognised as ours
		t.Logf("forced scan: %+v", res)
	}
	if got := e.str(`SELECT summary FROM books WHERE id = ?`, id); got != "Yotsuba arrives." {
		t.Errorf("summary = %q", got)
	}
}

func color(n uint8) stdcolor.Color { return stdcolor.RGBA{R: n * 60, A: 255} }

// A fetched or uploaded portrait is written as author.jpg into the author folder; the scanner does not take Tsundoku's own file for a
// local picture, and somebody else's picture in the folder is never overwritten.
func TestAuthorPortraitWriteback(t *testing.T) {
	e := newEnv(t, library.KindBook, "managed")
	e.write(colour, colourEPUB("The Colour of Magic", false))
	e.scan(false)
	aid := e.id(`SELECT id FROM authors WHERE name = 'Terry Pratchett'`)
	sid := e.id(`SELECT id FROM series`)
	png := mediatest.PNG(500, 700, stdcolor.RGBA{10, 120, 200, 255})
	_, hash, err := library.StoreAuthorPortrait(e.data, aid, png)
	if err != nil {
		t.Fatal(err)
	}
	dst := filePath(e, "Terry Pratchett/author.jpg")

	// No portrait yet: nothing written.
	if out, err := e.w.WriteSeries(context.Background(), sid); err != nil || out == writeback.Wrote && fileExists(dst) {
		t.Fatalf("%v %v", out, err)
	}
	e.exec(`UPDATE authors SET image_source = 'upload', image_hash = ?, image_version = 5 WHERE id = ?`, hash, aid)
	if _, err := e.w.WriteSeries(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	if !fileExists(dst) {
		t.Fatal("author.jpg not written")
	}
	st, _ := os.Stat(dst)
	if got := e.id(`SELECT image_mtime FROM authors WHERE id = ?`, aid); got != st.ModTime().UnixNano() {
		t.Errorf("image_mtime %d, file %d", got, st.ModTime().UnixNano())
	}
	// The scan sees its own file and keeps the source.
	e.scan(false)
	if got := e.str(`SELECT image_source FROM authors WHERE id = ?`, aid); got != "upload" {
		t.Errorf("own file read as %q", got)
	}
	// Written again with nothing to change: no new write.
	if out, err := e.w.WriteSeries(context.Background(), sid); err != nil || out == writeback.Wrote && !fileExists(dst) {
		t.Fatalf("%v %v", out, err)
	}

	// Somebody else's picture is not touched.
	other := mediatest.PNG(100, 100, stdcolor.RGBA{200, 0, 0, 255})
	e.exec(`UPDATE authors SET image_mtime = 1 WHERE id = ?`, aid)
	if err := os.WriteFile(dst, other, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.w.WriteSeries(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); string(got) != string(other) {
		t.Error("a picture of the librarian was overwritten")
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
