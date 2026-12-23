package pagecache

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

// The cache format on disk: caches written earlier have to stay valid.
func TestCacheFormat(t *testing.T) {
	dir := t.TempDir()
	p := mediatest.Write(t, dir, "a.cbr", mediatest.RAR(mediatest.File{Name: "a.png", Data: mediatest.PNG(10, 20, color.Black)}))
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	api := New(data)
	if _, err := api.Meta(Book{ID: 7, Path: p, Format: media.CBR}, st); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(data, "cache", "pages", "7", "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`{"size":%d,"mtime":%d,"pages":[{"w":10,"h":20}],"extracted":true}`, st.Size(), st.ModTime().UnixNano())
	if string(got) != want {
		t.Errorf("meta.json: %s, want %s", got, want)
	}
}

func TestExtractLimits(t *testing.T) {
	page := mediatest.PNG(10, 20, color.Black)
	p := mediatest.Write(t, t.TempDir(), "a.cbr", mediatest.RAR(
		mediatest.File{Name: "1.png", Data: page}, mediatest.File{Name: "2.png", Data: page}))
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	b := Book{ID: 1, Path: p, Format: media.CBR}
	defer func(pages int, size int64) { extractMaxPages, extractMaxBytes = pages, size }(extractMaxPages, extractMaxBytes)

	check := func(want string) {
		t.Helper()
		data := t.TempDir()
		if _, err := New(data).Meta(b, st); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error: %v, want %q", err, want)
		}
		if left, _ := os.ReadDir(filepath.Join(data, "cache", "pages")); len(left) != 0 {
			t.Errorf("left behind: %v", left)
		}
	}
	extractMaxPages = 1
	check("too many pages")
	extractMaxPages, extractMaxBytes = 10, int64(len(page))
	check("unpacks to more than")
}

func TestCacheTrim(t *testing.T) {
	dir := t.TempDir()
	page := mediatest.File{Name: "p1.png", Data: mediatest.PNG(10, 20, color.Black)}
	books := []Book{
		{ID: 1, Path: mediatest.Write(t, dir, "a.cbz", mediatest.Zip(page)), Format: media.CBZ},
		{ID: 2, Path: mediatest.Write(t, dir, "b.cbr", mediatest.RAR(page)), Format: media.CBR},
	}
	c := New(t.TempDir())
	c.cacheLimit = 1
	for _, b := range books {
		st, err := os.Stat(b.Path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Meta(b, st); err != nil {
			t.Fatal(err)
		}
	}
	// Limit 1 byte: everything but the newest book is gone.
	if _, err := os.Stat(c.bookDir(1)); !os.IsNotExist(err) {
		t.Errorf("book 1 should be evicted: %v", err)
	}
	if _, err := os.Stat(c.bookDir(2)); err != nil {
		t.Errorf("book 2 should stay: %v", err)
	}
}
