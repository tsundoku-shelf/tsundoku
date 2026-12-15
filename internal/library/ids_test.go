package library_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/db"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// A deleted book's or series' id must not be handed to a later one: cover URLs and caches are keyed by it.
func TestIDsNotReused(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("Hobbit/Hobbit.epub", mediatestEPUB("Der kleine Hobbit", "J.R.R. Tolkien"))
	e.scan(false)
	oldBook := e.bookID("Der kleine Hobbit")
	var oldSeries int64
	if err := e.db.QueryRow(`INSERT INTO series (id, library_id, title) VALUES (`+db.NextSeriesID+`, ?, 'Old') RETURNING id`, e.lib.ID).Scan(&oldSeries); err != nil {
		t.Fatal(err)
	}

	if err := os.RemoveAll(filepath.Join(e.root, "Hobbit")); err != nil {
		t.Fatal(err)
	}
	// Remove the rows directly: the highest ids are the ones SQLite would reuse.
	for _, q := range []string{`DELETE FROM books`, `DELETE FROM series`} {
		if _, err := e.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	e.write("Asterix/Asterix 41.epub", mediatestEPUB("Asterix 41", "Goscinny"))
	e.scan(false)
	newBook := e.bookID("Asterix 41")
	var newSeries int64
	if err := e.db.QueryRow(`INSERT INTO series (id, library_id, title) VALUES (`+db.NextSeriesID+`, ?, 'New') RETURNING id`, e.lib.ID).Scan(&newSeries); err != nil {
		t.Fatal(err)
	}
	if newBook <= oldBook {
		t.Errorf("book id %d reused or lower than deleted %d", newBook, oldBook)
	}
	if newSeries <= oldSeries {
		t.Errorf("series id %d reused or lower than deleted %d", newSeries, oldSeries)
	}
}
