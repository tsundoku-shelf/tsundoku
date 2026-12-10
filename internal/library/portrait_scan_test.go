package library_test

import (
	"image/color"
	"os"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

// A portrait in the author folder (author.*, portrait.*, folder.*) becomes the author's portrait and is not read again while it
// does not change; it replaces a portrait from a provider; a gone file removes it again. author.nfo's <uniqueid> is kept.
func TestScanAuthorPortrait(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("Terry Pratchett/author.nfo", []byte(`<author><name>Terry Pratchett</name><uniqueid type="wikidata">Q46248</uniqueid></author>`))
	e.write("Terry Pratchett/Good Omens (1990).epub", mediatest.EPUB(mediatest.EPUBOptions{Authors: []string{"Terry Pratchett"}}))
	e.scan(false)
	if got := e.str(`SELECT image_source || ':' || image_version FROM authors WHERE name = 'Terry Pratchett'`); got != ":0" {
		t.Fatalf("no portrait expected: %q", got)
	}
	if got := e.str(`SELECT external_ids FROM authors WHERE name = 'Terry Pratchett'`); got != `{"wikidata":"Q46248"}` {
		t.Errorf("external_ids = %q", got)
	}

	// A portrait that came from a provider is replaced by the file.
	e.db.Exec(`UPDATE authors SET image_source = 'wikipedia', image_version = 1, image_hash = 'old'`)
	file := e.write("Terry Pratchett/portrait.png", mediatest.PNG(600, 800, color.RGBA{200, 120, 30, 255}))
	e.scan(false)
	var id int64
	e.db.QueryRow(`SELECT id FROM authors WHERE name = 'Terry Pratchett'`).Scan(&id)
	if got := e.str(`SELECT image_source FROM authors WHERE id = ?`, id); got != "local" {
		t.Fatalf("image_source = %q", got)
	}
	if got := e.str(`SELECT image_version > 1 AND image_mtime > 0 AND image_hash != 'old' FROM authors WHERE id = ?`, id); got != "1" {
		t.Errorf("state not updated")
	}
	if _, err := os.Stat(library.AuthorPortraitPath(e.data, id)); err != nil {
		t.Fatalf("not stored: %v", err)
	}

	// Unchanged: not read again (the version stays).
	e.db.Exec(`UPDATE authors SET image_version = 7 WHERE id = ?`, id)
	e.scan(false)
	if got := e.str(`SELECT image_version FROM authors WHERE id = ?`, id); got != "7" {
		t.Errorf("read again: version %s", got)
	}
	// Changed: read again.
	touch(t, file)
	e.scan(false)
	if got := e.str(`SELECT image_version FROM authors WHERE id = ?`, id); got == "7" {
		t.Errorf("change not noticed")
	}

	// A fetched portrait the file did not replace stays when no file is there; a local one goes with its file.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	e.scan(false)
	if got := e.str(`SELECT image_source || ':' || image_version FROM authors WHERE id = ?`, id); got != ":0" {
		t.Errorf("after removal: %q", got)
	}
	if _, err := os.Stat(library.AuthorPortraitPath(e.data, id)); err == nil {
		t.Errorf("portrait file still there")
	}
}

// A portrait from an upload or a provider survives scans without a file.
func TestScanKeepsFetchedPortrait(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("Terry Pratchett/Good Omens (1990).epub", mediatest.EPUB(mediatest.EPUBOptions{Authors: []string{"Terry Pratchett"}}))
	e.scan(false)
	e.db.Exec(`UPDATE authors SET image_source = 'upload', image_version = 3`)
	e.scan(true)
	if got := e.str(`SELECT image_source || ':' || image_version FROM authors`); got != "upload:3" {
		t.Errorf("%q", got)
	}
}
