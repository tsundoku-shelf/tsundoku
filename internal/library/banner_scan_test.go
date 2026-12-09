package library_test

import (
	"image/color"
	"os"
	"strings"
	"testing"

	"github.com/Jeansy91/tsundoku/internal/library"
	"github.com/Jeansy91/tsundoku/internal/media/mediatest"
)

// A banner.* / fanart.* file in the series folder becomes the series picture, a gone file removes it again, and a
// scan stores the dominant colour of each cover.
func TestScanSeriesBannerAndCoverColor(t *testing.T) {
	e := newEnv(t, library.KindManga)
	red := mediatest.PNG(40, 60, color.RGBA{210, 30, 30, 255})
	e.write("Berserk/Berserk v01.cbz", mediatest.Zip(mediatest.File{Name: "01.png", Data: red}))
	e.scan(false)
	if got := e.str(`SELECT banner_version FROM series`); got != "0" {
		t.Fatalf("no picture expected, banner_version = %s", got)
	}
	if got := e.str(`SELECT cover_color FROM books`); !strings.HasPrefix(got, "#") || len(got) != 7 {
		t.Errorf("cover colour %q", got)
	}

	e.write("Berserk/fanart.png", mediatest.PNG(320, 60, color.RGBA{20, 20, 200, 255}))
	e.scan(false)
	var id int64
	e.db.QueryRow(`SELECT id FROM series`).Scan(&id)
	if got := e.str(`SELECT banner_source FROM series`); got != "file" {
		t.Fatalf("banner_source = %q", got)
	}
	if got := e.str(`SELECT banner_version > 0 FROM series`); got != "1" {
		t.Errorf("banner_version not set")
	}
	if _, err := os.Stat(library.SeriesBannerPath(e.data, id)); err != nil {
		t.Errorf("picture not stored: %v", err)
	}

	if err := os.Remove(e.root + "/Berserk/fanart.png"); err != nil {
		t.Fatal(err)
	}
	e.scan(false)
	if got := e.str(`SELECT banner_source || ':' || banner_version FROM series`); got != ":0" {
		t.Errorf("after removal: %q", got)
	}
	if _, err := os.Stat(library.SeriesBannerPath(e.data, id)); err == nil {
		t.Errorf("picture file still there")
	}
}

func TestBackfillCoverColors(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("Berserk/Berserk v01.cbz", mediatest.Zip(mediatest.File{Name: "01.png", Data: mediatest.PNG(40, 60, color.RGBA{30, 160, 40, 255})}))
	e.scan(false)
	e.db.Exec(`UPDATE books SET cover_color = NULL`)
	n, err := library.BackfillCoverColors(t.Context(), e.db, e.data)
	if err != nil || n != 1 {
		t.Fatalf("backfill: %d, %v", n, err)
	}
	if got := e.str(`SELECT cover_color FROM books`); !strings.HasPrefix(got, "#") {
		t.Errorf("colour %q", got)
	}
}
