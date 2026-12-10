package metadata_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

// portraitFake is a provider that knows a portrait for one author name.
type portraitFake struct {
	*metadatatest.Fake
	name, url string
	asked     atomic.Int32
}

func (f *portraitFake) FindPortrait(_ context.Context, q metadata.AuthorQuery) (*metadata.Portrait, error) {
	f.asked.Add(1)
	if q.Name != f.name {
		return nil, metadata.ErrNotFound
	}
	return &metadata.Portrait{URL: f.url, ExternalID: "X1"}, nil
}

func (e *env) enablePortrait(id string, media metadata.MediaType, name, url string) *portraitFake {
	e.t.Helper()
	f := &portraitFake{Fake: &metadatatest.Fake{ID: id, Name: id, Media: []metadata.MediaType{media}, Caps: metadata.Capabilities{SeriesSearch: true, BookSearch: true}}, name: name, url: url}
	e.svc.Registry.Register(metadata.Factory{Info: f.Info(), New: func(metadata.Env) (metadata.Provider, error) { return f, nil }})
	on := true
	if err := e.svc.Registry.Update(context.Background(), id, metadata.ConfigUpdate{Enabled: &on}); err != nil {
		e.t.Fatal(err)
	}
	return f
}

func photo(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 800, 1000))
	for y := 0; y < 1000; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{uint8(x / 4), uint8(y / 5), 120, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func authorRow(t *testing.T, e *env, id int64) (source string, version int64, checked bool) {
	t.Helper()
	var c *string
	if err := e.db.QueryRow(`SELECT image_source, image_version, image_checked_at FROM authors WHERE id = ?`, id).Scan(&source, &version, &c); err != nil {
		t.Fatal(err)
	}
	return source, version, c != nil
}

// A provider's picture is downloaded once, scaled down and stored; the lookup is remembered.
func TestLookupPortraitStoresTheFirstHit(t *testing.T) {
	e := newEnv(t)
	e.svc.AllowPrivateHosts = true
	var downloads atomic.Int32
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloads.Add(1)
		_, _ = w.Write(photo(t))
	}))
	defer img.Close()
	exec(t, e.db, `INSERT INTO authors (id, name) VALUES (1, 'Terry Pratchett'), (2, 'Nobody Known')`)
	exec(t, e.db, `INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES (1, 2, '/b/1', 'epub', 'A', 1), (2, 2, '/b/2', 'epub', 'B', 1)`)
	exec(t, e.db, `INSERT INTO book_authors (book_id, author_id, role) VALUES (1, 1, 'author'), (2, 2, 'author')`)
	p := e.enablePortrait("pfake", metadata.MediaBook, "Terry Pratchett", img.URL+"/p.jpg")

	if err := e.svc.LookupPortrait(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	if src, v, checked := authorRow(t, e, 1); src != "pfake" || v == 0 || !checked {
		t.Fatalf("author 1: %q %d %v", src, v, checked)
	}
	data, err := os.ReadFile(library.AuthorPortraitPath(e.dir, 1))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != library.PortraitWidth {
		t.Fatalf("stored image %v %v", cfg, err)
	}
	// No hit: only remembered.
	if err := e.svc.LookupPortrait(context.Background(), 2, false); err != nil {
		t.Fatal(err)
	}
	if src, v, checked := authorRow(t, e, 2); src != "" || v != 0 || !checked {
		t.Fatalf("author 2: %q %d %v", src, v, checked)
	}
	// Not asked again for an author that has a portrait, unless forced.
	asked := p.asked.Load()
	if err := e.svc.LookupPortrait(context.Background(), 1, false); err != nil || p.asked.Load() != asked {
		t.Fatalf("asked again: %v", err)
	}
	if downloads.Load() != 1 {
		t.Errorf("downloads %d", downloads.Load())
	}
}

// A local file or an upload is never replaced by a lookup, and neither is a portrait a librarian removed.
func TestLookupPortraitLeavesFixedOnesAlone(t *testing.T) {
	e := newEnv(t)
	e.svc.AllowPrivateHosts = true
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(photo(t)) }))
	defer img.Close()
	exec(t, e.db, `INSERT INTO authors (id, name, image_source, image_version) VALUES (1, 'Terry Pratchett', 'upload', 5), (2, 'Terry Pratchett 2', 'local', 5), (3, 'Terry Pratchett 3', '', 0)`)
	exec(t, e.db, `UPDATE authors SET image_locked = 1 WHERE id = 3`)
	exec(t, e.db, `INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES (1, 2, '/b/1', 'epub', 'A', 1)`)
	exec(t, e.db, `INSERT INTO book_authors (book_id, author_id, role) VALUES (1, 1, 'author'), (1, 2, 'author'), (1, 3, 'author')`)
	for _, name := range []string{"Terry Pratchett", "Terry Pratchett 2", "Terry Pratchett 3"} {
		p := e.enablePortrait("pf"+name[len(name)-1:], metadata.MediaBook, name, img.URL)
		_ = p
	}
	for id := int64(1); id <= 3; id++ {
		if err := e.svc.LookupPortrait(context.Background(), id, true); err != nil {
			t.Fatal(err)
		}
	}
	if src, v, _ := authorRow(t, e, 1); src != "upload" || v != 5 {
		t.Errorf("upload replaced: %q %d", src, v)
	}
	if src, v, _ := authorRow(t, e, 2); src != "local" || v != 5 {
		t.Errorf("local replaced: %q %d", src, v)
	}
	if src, _, _ := authorRow(t, e, 3); src != "" {
		t.Errorf("removed portrait came back: %q", src)
	}
}

// A refresh of a library queues the authors without a portrait that were not looked up lately.
func TestQueueLibraryPortraits(t *testing.T) {
	e := newEnv(t)
	exec(t, e.db, `INSERT INTO authors (id, name, image_source) VALUES (1, 'A', ''), (2, 'B', 'upload'), (3, 'C', '')`)
	exec(t, e.db, `UPDATE authors SET image_checked_at = datetime('now') WHERE id = 3`)
	exec(t, e.db, `INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES (1, 2, '/b/1', 'epub', 'A', 1)`)
	exec(t, e.db, `INSERT INTO book_authors (book_id, author_id, role) VALUES (1, 1, 'author'), (1, 2, 'author'), (1, 3, 'author')`)
	n, err := e.svc.QueueLibraryPortraits(context.Background(), 2, false)
	if err != nil || n != 1 {
		t.Fatalf("queued %d, %v", n, err)
	}
}
