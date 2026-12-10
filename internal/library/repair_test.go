package library_test

import (
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// oldSeries makes a series row the way earlier scans did and puts the books in it.
func (e *env) oldSeries(key, title string, bookLike ...string) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(`INSERT INTO series (library_id, scan_key, title, sort_title) VALUES (?, ?, ?, ?) RETURNING id`,
		e.lib.ID, key, title, title).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	for _, l := range bookLike {
		if _, err := e.db.Exec(`UPDATE books SET series_id = ?, number = 1 WHERE path LIKE ?`, id, "%"+l); err != nil {
			e.t.Fatal(err)
		}
	}
	return id
}

func TestScanRepairsAuthorNamedSeries(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("a/Come Up.epub", mediatestEPUB("On the Come Up", "Angie Thomas"))
	e.write("b/Hobbit.epub", mediatestEPUB("The Hobbit", "J.R.R. Tolkien"))
	e.write("c/Lightning.epub", mediatestEPUB("The Lightning Thief", "Rick Riordan"))
	e.write("d/Shared.epub", mediatestEPUB("Shared", "Other Person"))
	e.write("d/Shared2.epub", mediatestEPUB("Shared 2", "Angie Thomas"))
	e.write("e/Watched.epub", mediatestEPUB("Watched", "Watch Author"))
	e.scan(false)
	e.oldSeries("1", "Angie Thomas", "Come Up.epub")
	e.oldSeries("2", "Tolkien, J.R.R.", "Hobbit.epub")
	e.oldSeries("3", "Rick Riordan's Percy Jackson", "Lightning.epub")
	e.oldSeries("4", "Angie Thomas", "Shared.epub", "Shared2.epub") // not every book is by her
	watched := e.oldSeries("5", "Watch Author", "Watched.epub")
	e.db.Exec(`INSERT INTO series_watch (series_id) VALUES (?)`, watched)

	// Nothing changed on disk, so no file is read again; the repair still runs.
	e.scan(false)
	for _, name := range []string{"Come Up.epub", "Hobbit.epub"} {
		if n := e.count(`SELECT COUNT(*) FROM books WHERE path LIKE ? AND series_id IS NULL AND number IS NULL`, "%"+name); n != 1 {
			t.Errorf("%s still in a series", name)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM books WHERE path LIKE '%Lightning.epub' AND series_id IS NOT NULL`); n != 1 {
		t.Error("genuine series was detached")
	}
	if n := e.count(`SELECT COUNT(*) FROM books WHERE path LIKE '%Shared%' AND series_id IS NOT NULL`); n != 2 {
		t.Error("series of several authors was detached")
	}
	if n := e.count(`SELECT COUNT(*) FROM books WHERE path LIKE '%Watched.epub' AND series_id = ?`, watched); n != 1 {
		t.Error("watched series was touched")
	}
	if got := e.count(`SELECT COUNT(*) FROM series`); got != 3 {
		t.Errorf("%d series left, want genuine, mixed-author and watched", got)
	}
}

func mediatestEPUB(title, author string) []byte {
	return mediatest.EPUB(mediatest.EPUBOptions{Title: title, Authors: []string{author}})
}
