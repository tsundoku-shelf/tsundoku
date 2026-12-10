package library_test

import (
	"image/color"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

// A banner.* / fanart.* file in the series folder becomes the series picture, a gone file removes it again, and a
// scan stores the dominant colour of each cover.
func TestScanSeriesBannerAndCoverColor(t *testing.T) {
	e := newEnv(t, library.KindManga)
	red := mediatest.PNG(40, 60, color.RGBA{210, 30, 30, 255})
	e.write("Berserk/Berserk v01.cbz", mediatest.Zip(mediatest.File{Name: "01.png", Data: red}))
	e.scan(false)
	// No picture file: a manga series gets one cut from its first cover.
	if got := e.str(`SELECT banner_source FROM series`); got != "generated" {
		t.Fatalf("banner_source = %q, want generated", got)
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
	// The scan also worked out the picture's aspect (a flat picture has its focus at the centre).
	if got := e.str(`SELECT banner_aspect || ':' || banner_focus_x || ':' || (banner_focus_version = banner_version) FROM series`); got == "" || !strings.HasSuffix(got, ":0.5:1") {
		t.Errorf("focus = %q", got)
	}

	if err := os.Remove(e.root + "/Berserk/fanart.png"); err != nil {
		t.Fatal(err)
	}
	e.scan(false)
	// The file is gone: the picture made from the cover is back.
	if got := e.str(`SELECT banner_source FROM series`); got != "generated" {
		t.Errorf("after removal: %q", got)
	}
	if _, err := os.Stat(library.SeriesBannerPath(e.data, id)); err != nil {
		t.Errorf("generated picture missing: %v", err)
	}
}

// Books keep the cover-colour fallback: no picture is made for them.
func TestNoGeneratedBannerForBooks(t *testing.T) {
	e := newEnv(t, library.KindBook)
	e.write("Author/Series/Book 1.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Book 1", Cover: mediatest.PNG(40, 60, color.RGBA{200, 30, 30, 255})}))
	e.scan(false)
	if got := e.str(`SELECT banner_source || ':' || banner_version FROM series`); got != ":0" {
		t.Errorf("book series: %q", got)
	}
}

// A generated picture follows the cover, keeps the volume that was picked, and never replaces an upload or a provider picture.
func TestGeneratedBannerPriorities(t *testing.T) {
	e := newEnv(t, library.KindManga)
	e.write("Berserk/Berserk v01.cbz", mediatest.Zip(mediatest.File{Name: "01.png", Data: mediatest.PNG(40, 60, color.RGBA{210, 30, 30, 255})}))
	e.write("Berserk/Berserk v02.cbz", mediatest.Zip(mediatest.File{Name: "01.png", Data: mediatest.PNG(40, 60, color.RGBA{30, 30, 210, 255})}))
	e.scan(false)
	var id, v2 int64
	e.db.QueryRow(`SELECT id FROM series`).Scan(&id)
	e.db.QueryRow(`SELECT id FROM books WHERE number = 2`).Scan(&v2)
	if got := e.str(`SELECT banner_url LIKE 'gen:%' FROM series`); got != "1" {
		t.Fatalf("banner_url %q", e.str(`SELECT banner_url FROM series`))
	}
	first := e.str(`SELECT banner_version FROM series`)
	e.scan(false)
	if got := e.str(`SELECT banner_version FROM series`); got != first {
		t.Errorf("unchanged cover: picture made again (%s -> %s)", first, got)
	}

	// Picked volume 2: it stays through scans.
	if err := library.GenerateBanner(t.Context(), e.db, e.data, id, v2); err != nil {
		t.Fatal(err)
	}
	want := e.str(`SELECT banner_url FROM series`)
	if !strings.HasPrefix(want, "gen:"+strconv.FormatInt(v2, 10)+":") {
		t.Fatalf("banner_url %q", want)
	}
	e.scan(true)
	if got := e.str(`SELECT banner_url FROM series`); !strings.HasPrefix(got, "gen:"+strconv.FormatInt(v2, 10)+":") {
		t.Errorf("scan changed the picked volume: %q -> %q", want, got)
	}
	if err := library.GenerateBanner(t.Context(), e.db, e.data, id, 99999); err == nil {
		t.Error("a volume of nowhere accepted")
	}

	// An upload is not replaced by scans or by a new file in the folder.
	if err := library.SetUploadedBanner(t.Context(), e.db, e.data, id, mediatest.PNG(30, 10, color.RGBA{1, 2, 3, 255})); err != nil {
		t.Fatal(err)
	}
	e.write("Berserk/fanart.png", mediatest.PNG(320, 60, color.RGBA{20, 20, 200, 255}))
	e.scan(true)
	if got := e.str(`SELECT banner_source FROM series`); got != "upload" {
		t.Errorf("after scan: %q, want upload", got)
	}
	// Removing it falls back to the file in the folder at once.
	if err := library.RemoveBanner(t.Context(), e.db, e.data, id, slog.Default()); err != nil {
		t.Fatal(err)
	}
	if got := e.str(`SELECT banner_source FROM series`); got != "file" {
		t.Errorf("after removal: %q, want file", got)
	}
	os.Remove(e.root + "/Berserk/fanart.png")
	if err := library.RemoveBanner(t.Context(), e.db, e.data, id, slog.Default()); err != nil {
		t.Fatal(err)
	}
	if got := e.str(`SELECT banner_source FROM series`); got != "generated" {
		t.Errorf("after removal without a file: %q, want generated", got)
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

// In a managed library with write-back an upload is also written into the series folder (and our own file goes away
// with the upload); in a read-only library it stays inside Tsundoku.
func TestUploadedBannerWriteback(t *testing.T) {
	for _, managed := range []bool{false, true} {
		e := newEnv(t, library.KindManga)
		e.write("Berserk/Berserk v01.cbz", mediatest.Zip(mediatest.File{Name: "01.png", Data: mediatest.PNG(40, 60, color.RGBA{210, 30, 30, 255})}))
		e.scan(false)
		if managed {
			e.db.Exec(`UPDATE libraries SET mode = 'managed', writeback = 1`)
		}
		var id int64
		e.db.QueryRow(`SELECT id FROM series`).Scan(&id)
		jpg := mediatest.PNG(30, 10, color.RGBA{1, 2, 3, 255})
		if err := library.SetUploadedBanner(t.Context(), e.db, e.data, id, jpg); err != nil {
			t.Fatal(err)
		}
		_, err := os.Stat(e.root + "/Berserk/banner.jpg")
		if (err == nil) != managed {
			t.Errorf("managed=%v: banner.jpg in the folder: %v", managed, err)
		}
		e.scan(true) // the written file is not mistaken for a picture file
		if got := e.str(`SELECT banner_source FROM series`); got != "upload" {
			t.Errorf("managed=%v: source %q", managed, got)
		}
		if err := library.RemoveBanner(t.Context(), e.db, e.data, id, slog.Default()); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(e.root + "/Berserk/banner.jpg"); err == nil {
			t.Errorf("managed=%v: banner.jpg left behind", managed)
		}
		if got := e.str(`SELECT banner_source FROM series`); got != "generated" {
			t.Errorf("managed=%v: after removal %q", managed, got)
		}
	}
}
