package library_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

func seriesEPUB(title, author, series string) []byte {
	return mediatest.EPUB(mediatest.EPUBOptions{Title: title, Authors: []string{author}, Series: series, SeriesIndex: "1"})
}

func page(name string) []byte {
	return mediatest.Zip(mediatest.File{Name: "001.png", Data: mediatest.PNG(8, 8, blue)}, mediatest.File{Name: "x.txt", Data: []byte(name)})
}

// seriesOfBook returns the series ID of the book whose path ends in rel.
func (e *env) seriesOfBook(rel string) int {
	e.t.Helper()
	return e.count(`SELECT COALESCE(series_id, 0) FROM books WHERE path = ?`, filepath.Join(e.root, filepath.FromSlash(rel)))
}

func (e *env) seriesCount() int {
	e.t.Helper()
	return e.count(`SELECT COUNT(*) FROM series`)
}

// stable forces a rescan and checks that no book changed its series.
func (e *env) stable() {
	e.t.Helper()
	const q = `SELECT group_concat(x, ';') FROM (SELECT path || '=' || COALESCE(series_id, 0) AS x FROM books ORDER BY path)`
	before, n := e.str(q), e.seriesCount()
	e.scan(true)
	if after := e.str(q); after != before || e.seriesCount() != n {
		e.t.Fatalf("forced rescan changed series:\n%s\n%s (%d series, were %d)", before, after, e.seriesCount(), n)
	}
}

func TestSeriesFolderAdoptsSeriesWithoutFolder(t *testing.T) {
	t.Run("meta", func(t *testing.T) {
		e := newEnv(t, library.KindBook)
		e.write("Frank Herbert/Dune.epub", seriesEPUB("Dune", "Frank Herbert", "Dune Saga"))
		e.scan(false)
		id := e.seriesOfBook("Frank Herbert/Dune.epub")
		e.write("Frank Herbert/Dune Saga/02 - Messiah.epub", mediatestEPUB("Messiah", "Frank Herbert"))
		e.scan(false)
		if got := e.seriesOfBook("Frank Herbert/Dune Saga/02 - Messiah.epub"); got != id || e.seriesCount() != 1 {
			t.Fatalf("series %d, want %d; %d series", got, id, e.seriesCount())
		}
		if got := e.str(`SELECT scan_key || '|' || folder FROM series`); got != "Frank Herbert/Dune Saga|"+filepath.Join(e.root, "Frank Herbert", "Dune Saga") {
			t.Fatalf("series = %q", got)
		}
		e.stable()
	})
	t.Run("file", func(t *testing.T) {
		e := newEnv(t, library.KindManga)
		e.write("Berserk v01.cbz", page("1"))
		e.scan(false)
		id := e.seriesOfBook("Berserk v01.cbz")
		e.write("Berserk/Berserk v02.cbz", page("2"))
		e.scan(false)
		if got := e.seriesOfBook("Berserk/Berserk v02.cbz"); got != id || e.seriesCount() != 1 {
			t.Fatalf("series %d, want %d; %d series", got, id, e.seriesCount())
		}
		e.stable()
	})
	t.Run("in one scan", func(t *testing.T) {
		e := newEnv(t, library.KindManga)
		e.write("Berserk v01.cbz", page("1"))
		e.write("Berserk/Berserk v02.cbz", page("2"))
		e.scan(false)
		if e.seriesCount() != 1 {
			t.Fatalf("%d series", e.seriesCount())
		}
		e.stable()
	})
	t.Run("the series of the books moved into the folder", func(t *testing.T) {
		e := newEnv(t, library.KindBook)
		old := e.write("Frank Herbert/Dune.epub", seriesEPUB("Dune", "Frank Herbert", "Dune Saga"))
		e.scan(false)
		id := e.seriesOfBook("Frank Herbert/Dune.epub")
		// Moved as organising does it, into a folder of another name.
		dst := filepath.Join(e.root, "Frank Herbert", "Arrakis_100%", "01 - Dune.epub")
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(old, dst); err != nil {
			t.Fatal(err)
		}
		if _, err := e.db.Exec(`UPDATE books SET path = ? WHERE path = ?`, dst, old); err != nil {
			t.Fatal(err)
		}
		e.write("Frank Herbert/Arrakis_100%/02 - Messiah.epub", mediatestEPUB("Messiah", "Frank Herbert"))
		e.scan(false)
		if got := e.seriesOfBook("Frank Herbert/Arrakis_100%/02 - Messiah.epub"); got != id || e.seriesCount() != 1 {
			t.Fatalf("series %d, want %d; %d series", got, id, e.seriesCount())
		}
		e.stable()
	})
}

func TestSeriesWithoutFolderJoinsSeriesOfTheSameName(t *testing.T) {
	t.Run("meta", func(t *testing.T) {
		e := newEnv(t, library.KindBook)
		e.write("Frank Herbert/Dune Saga/01 - Dune.epub", mediatestEPUB("Dune", "Frank Herbert"))
		e.scan(false)
		e.write("Frank Herbert/Messiah.epub", seriesEPUB("Messiah", "Frank Herbert", "dune saga"))
		e.scan(false)
		if e.seriesCount() != 1 {
			t.Fatalf("%d series", e.seriesCount())
		}
		if got := e.str(`SELECT scan_key FROM series`); got != "Frank Herbert/Dune Saga" {
			t.Fatalf("key = %q", got)
		}
		e.stable()
	})
	t.Run("file", func(t *testing.T) {
		e := newEnv(t, library.KindManga)
		e.write("Berserk/Berserk v01.cbz", page("1"))
		e.scan(false)
		e.write("Berserk v02.cbz", page("2"))
		e.scan(false)
		if e.seriesCount() != 1 {
			t.Fatalf("%d series", e.seriesCount())
		}
		e.stable()
	})
}

func TestSeriesOfOtherAuthorsStaySeparate(t *testing.T) {
	// Adoption: the series without folder is another author's.
	e := newEnv(t, library.KindBook)
	e.write("Ann Ames/One.epub", seriesEPUB("One", "Ann Ames", "Chronicles"))
	e.scan(false)
	e.write("Bob Bell/Chronicles/01 - Two.epub", mediatestEPUB("Two", "Bob Bell"))
	e.scan(false)
	if e.seriesCount() != 2 {
		t.Fatalf("adopt: %d series", e.seriesCount())
	}
	e.stable()
	// Joining: the series of the same name is another author's.
	e = newEnv(t, library.KindBook)
	e.write("Bob Bell/Chronicles/01 - Two.epub", mediatestEPUB("Two", "Bob Bell"))
	e.scan(false)
	e.write("Ann Ames/One.epub", seriesEPUB("One", "Ann Ames", "Chronicles"))
	e.scan(false)
	if e.seriesCount() != 2 {
		t.Fatalf("join: %d series", e.seriesCount())
	}
	e.stable()
}

func TestSeriesOfOtherYearsStaySeparate(t *testing.T) {
	e := newEnv(t, library.KindComic)
	e.write("Batman #001.cbz", page("old"))
	e.scan(false)
	if _, err := e.db.Exec(`UPDATE series SET year = 2011`); err != nil {
		t.Fatal(err)
	}
	e.write("Batman (2016)/Batman #002.cbz", page("new"))
	e.scan(false)
	if e.seriesCount() != 2 {
		t.Fatalf("%d series", e.seriesCount())
	}
	e.stable()
}

func TestSeriesWithSeveralCandidatesStaysSeparate(t *testing.T) {
	e := newEnv(t, library.KindComic)
	e.write("Marvel/Thor (1998)/Thor #001.cbz", page("a"))
	e.write("Other/Thor (2007)/Thor #001.cbz", page("b"))
	e.scan(false)
	e.write("Thor #005.cbz", page("c"))
	e.scan(false)
	if e.seriesCount() != 3 {
		t.Fatalf("%d series", e.seriesCount())
	}
	if got := e.str(`SELECT scan_key FROM series WHERE folder IS NULL`); !strings.HasPrefix(got, "file:") {
		t.Fatalf("key = %q", got)
	}
	e.stable()
}

// An author who was renamed or merged is still the same author under the old spelling.
func TestSeriesOfAnAuthorUnderAnotherSpelling(t *testing.T) {
	rename := func(e *env) {
		e.t.Helper()
		if _, err := e.db.Exec(`UPDATE authors SET name = 'Hans Müller' WHERE name = 'Hans Mueller'`); err != nil {
			e.t.Fatal(err)
		}
		if _, err := e.db.Exec(`INSERT INTO author_aliases (name, author_id) SELECT 'Hans Mueller', id FROM authors WHERE name = 'Hans Müller'`); err != nil {
			e.t.Fatal(err)
		}
	}
	t.Run("adopt", func(t *testing.T) {
		e := newEnv(t, library.KindBook)
		e.write("Hans Mueller/One.epub", seriesEPUB("One", "Hans Mueller", "Saga"))
		e.scan(false)
		id := e.seriesOfBook("Hans Mueller/One.epub")
		rename(e)
		e.write("Hans Mueller/Saga/02 - Two.epub", mediatestEPUB("Two", "Hans Mueller"))
		e.scan(false)
		if got := e.seriesOfBook("Hans Mueller/Saga/02 - Two.epub"); got != id || e.seriesCount() != 1 {
			t.Fatalf("series %d, want %d; %d series", got, id, e.seriesCount())
		}
		e.stable()
	})
	t.Run("join", func(t *testing.T) {
		e := newEnv(t, library.KindBook)
		e.write("Hans Mueller/Saga/01 - One.epub", mediatestEPUB("One", "Hans Mueller"))
		e.scan(false)
		rename(e)
		e.write("Hans Mueller/Two.epub", seriesEPUB("Two", "Hans Mueller", "Saga"))
		e.scan(false)
		if e.seriesCount() != 1 {
			t.Fatalf("%d series", e.seriesCount())
		}
		e.stable()
	})
}
