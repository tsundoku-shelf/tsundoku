package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// ---- KEPUB cache ----

// kepubCacheMax caps the converted files kept on disk; the least recently used go first.
const kepubCacheMax = 2 << 30

// kepubCache holds EPUBs converted to Kobo EPUBs, so that the conversion runs once per book version.
// An entry is named after the book id and the size and modification time of its source file: when the
// source changes, the old entry is simply not found any more and gets cleaned up.
type kepubCache struct {
	dir string
	max int64

	mu       sync.Mutex
	inflight map[string]*kepubFlight
}

type kepubFlight struct {
	done chan struct{}
	err  error
}

func newKepubCache(dataDir string) *kepubCache {
	return &kepubCache{dir: filepath.Join(dataDir, "cache", "kepub"), max: kepubCacheMax, inflight: map[string]*kepubFlight{}}
}

// get returns the path of the Kobo EPUB for the book file src, converting it if needed. Concurrent
// calls for the same version share one conversion.
func (c *kepubCache) get(ctx context.Context, bookID int64, src string, st os.FileInfo) (string, error) {
	name := fmt.Sprintf("%d-%d-%d.kepub.epub", bookID, st.ModTime().UnixNano(), st.Size())
	dst := filepath.Join(c.dir, name)
	if fi, err := os.Stat(dst); err == nil && fi.Size() > 0 {
		now := time.Now()
		_ = os.Chtimes(dst, now, now) // recently used
		return dst, nil
	}
	c.mu.Lock()
	f, running := c.inflight[name]
	if !running {
		f = &kepubFlight{done: make(chan struct{})}
		c.inflight[name] = f
	}
	c.mu.Unlock()
	if running {
		select {
		case <-f.done:
			return dst, f.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	// The conversion outlives this request if another one is waiting for it.
	f.err = c.convert(context.WithoutCancel(ctx), bookID, src, dst)
	c.mu.Lock()
	delete(c.inflight, name)
	c.mu.Unlock()
	close(f.done)
	return dst, f.err
}

func (c *kepubCache) convert(ctx context.Context, bookID int64, src, dst string) error {
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	tmp, err := os.CreateTemp(c.dir, ".convert-*")
	if err != nil {
		return err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := convert.Kepubify(ctx, src, tmp.Name()); err != nil {
		return fmt.Errorf("converting book %d to KEPUB: %w", bookID, err)
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return err
	}
	c.trim(bookID, filepath.Base(dst))
	return nil
}

// trim removes older versions of the book and, beyond the size cap, the least recently used entries.
func (c *kepubCache) trim(bookID int64, keep string) {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	type file struct {
		path string
		size int64
		used time.Time
	}
	var files []file
	var total int64
	prefix := strconv.FormatInt(bookID, 10) + "-"
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".kepub.epub") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(c.dir, e.Name())
		if e.Name() != keep && strings.HasPrefix(e.Name(), prefix) {
			_ = os.Remove(p) // the source changed
			continue
		}
		files = append(files, file{p, fi.Size(), fi.ModTime()})
		total += fi.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].used.Before(files[j].used) })
	for _, f := range files {
		if total <= c.max {
			break
		}
		if filepath.Base(f.path) == keep {
			continue
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}

// ---- download ----

func isKepubPath(p string) bool {
	l := strings.ToLower(p)
	return strings.HasSuffix(l, ".kepub.epub") || strings.HasSuffix(l, ".kepub")
}

// download serves a book as KEPUB.
func (k *koboAPI) download(w http.ResponseWriter, r *http.Request) {
	b, ok, err := k.lookupEligible(r, chi.URLParam(r, "uuid"))
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	var path string
	if err := k.db.QueryRowContext(r.Context(), `SELECT path FROM books WHERE id = ?`, b.ID).Scan(&path); err != nil {
		serverError(w, err)
		return
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	file := path
	if !isKepubPath(path) {
		file, err = k.cache.get(r.Context(), b.ID, path, st)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			slog.Error("kobo: converting book", "book", b.ID, "err", err)
			http.Error(w, "conversion failed", http.StatusInternalServerError)
			return
		}
	}
	f, err := os.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/epub+zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+strconv.FormatInt(b.ID, 10)+`.kepub.epub"`)
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// ---- covers ----

// cover serves a book cover scaled to fit the requested size. Covers of books we do not have (the
// device also shows store books) are fetched from the store's image host, if allowed.
func (k *koboAPI) cover(w http.ResponseWriter, r *http.Request) {
	uuid := chi.URLParam(r, "uuid")
	width, err1 := strconv.Atoi(chi.URLParam(r, "width"))
	height, err2 := strconv.Atoi(chi.URLParam(r, "height"))
	if err1 != nil || err2 != nil || width <= 0 || height <= 0 {
		http.NotFound(w, r)
		return
	}
	b, ok, err := k.lookupEligible(r, uuid)
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		if _, ours := koboBookID(uuid); !ours && !k.DisableStoreProxy {
			http.Redirect(w, r, koboRedirectCover(uuid, chi.URLParam(r, "width"), chi.URLParam(r, "height")), http.StatusTemporaryRedirect)
			return
		}
		http.NotFound(w, r)
		return
	}
	dataDir := k.dataDir
	src := library.BookOriginalCoverPath(dataDir, b.ID)
	data, err := os.ReadFile(src)
	if err != nil {
		src = library.BookCoverPath(dataDir, b.ID)
		if data, err = os.ReadFile(src); err != nil {
			http.NotFound(w, r)
			return
		}
	}
	st, _ := os.Stat(src)
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		// Fit into width x height without enlarging.
		fit := min(width, height*cfg.Width/cfg.Height)
		if fit < cfg.Width {
			if out, err := media.ThumbnailAt(data, max(fit, 1)); err == nil {
				data = out
			}
		} else if !isJPEG(data) {
			if out, err := media.ThumbnailAt(data, cfg.Width); err == nil {
				data = out
			}
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	mod := time.Time{}
	if st != nil {
		mod = st.ModTime()
	}
	http.ServeContent(w, r, "", mod, bytes.NewReader(data))
}

func isJPEG(b []byte) bool { return len(b) > 2 && b[0] == 0xff && b[1] == 0xd8 }
