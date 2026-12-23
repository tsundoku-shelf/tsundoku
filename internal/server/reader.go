package server

import (
	"bytes"
	"container/list"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	_ "golang.org/x/image/webp"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

const (
	maxLocatorBytes  = 2048
	maxSettingsBytes = 16 << 10
	maxPageBytes     = media.MaxPageBytes // larger page images are skipped
	// pageCacheLimit bounds <dataDir>/cache/pages; least recently used books go first.
	pageCacheLimit = 2 << 30
	// openArchives is how many CBZ files stay open for fast page turning.
	openArchives = 8
	// extractBatch is how many pages of a RAR/7z are held in memory at once while extracting, at most.
	extractBatch = 48
	// pageThumbWidth is the width of the thumbnails for the reader's page strip.
	pageThumbWidth = 160
)

// Limits for extracting a RAR/7z into the page cache. Variables so tests can lower them.
var (
	// extractBatchBytes bounds the page bytes held in memory at once.
	extractBatchBytes int64 = media.DefaultBatchBytes
	// extractMaxBytes and extractMaxPages bound what one book may unpack to on disk.
	extractMaxBytes int64 = 2 << 30
	extractMaxPages       = 10000
)

// readerAPI serves book files, comic pages, reading progress, bookmarks and notes, and reader settings.
type readerAPI struct {
	db         *sql.DB
	pagesDir   string // <dataDir>/cache/pages
	cacheLimit int64
	zips       *archiveLRU
	locks      sync.Map   // book id -> *sync.Mutex, serialises building one book's page cache
	trimMu     sync.Mutex // one cache cleanup at a time
	thumbsMade atomic.Int64
}

func newReaderAPI(db *sql.DB, dataDir string) *readerAPI {
	return &readerAPI{db: db, pagesDir: filepath.Join(dataDir, "cache", "pages"),
		cacheLimit: pageCacheLimit, zips: newArchiveLRU(openArchives)}
}

func (a *readerAPI) routes(r chi.Router) {
	r.Get("/books/{id}/file", a.file)
	r.Get("/books/{id}/pages", a.pages)
	r.Get("/books/{id}/pages/{n}", a.page)
	r.Get("/books/{id}/pages/{n}/thumb", a.thumb)
	r.Get("/books/{id}/progress", a.getProgress)
	r.Put("/books/{id}/progress", a.putProgress)
	r.Delete("/books/{id}/progress", a.deleteProgress)
	r.Put("/books/{id}/read", a.putRead)
	r.Get("/reading/year", a.readingYear)
	r.Put("/progress/restore", a.restoreProgress)
	r.Get("/books/{id}/marks", a.getMarks)
	r.Put("/books/{id}/marks/{markId}", a.putMark)
	r.Delete("/books/{id}/marks/{markId}", a.deleteMark)
	r.Get("/reader/settings", a.getSettings)
	r.Put("/reader/settings/{scope}", a.putSettings)
	r.Delete("/reader/settings/{scope}", a.deleteSettings)
}

// ---- books ----

type readerBook struct {
	id       int64
	path     string
	format   media.Format
	kind     string // library kind: book, manga, comic
	seriesID *int64
}

// readerType maps a library kind to the reader type used in settings scopes.
func readerType(kind string) string {
	switch kind {
	case "manga":
		return "manga"
	case "comic":
		return "comics"
	}
	return "books"
}

// lookupBook loads the book {id} if the user may see it; otherwise it answers 404.
func (a *readerAPI) lookupBook(w http.ResponseWriter, r *http.Request) (readerBook, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return readerBook{}, false
	}
	return a.bookByID(w, r, id)
}

func (a *readerAPI) bookByID(w http.ResponseWriter, r *http.Request, id int64) (readerBook, bool) {
	bv, bargs := bookVisible(currentUser(r))
	b := readerBook{id: id}
	var format string
	err := a.db.QueryRowContext(r.Context(), `SELECT b.path, b.format, lb.kind, b.series_id
		FROM books b JOIN libraries lb ON lb.id = b.library_id WHERE b.id = ? AND `+bv,
		append([]any{id}, bargs...)...).Scan(&b.path, &format, &b.kind, &b.seriesID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "book not found")
		return b, false
	}
	if err != nil {
		serverError(w, err)
		return b, false
	}
	b.format = media.Format(format)
	return b, true
}

var contentTypes = map[media.Format]string{
	media.EPUB: "application/epub+zip",
	media.PDF:  "application/pdf",
	media.MOBI: "application/x-mobipocket-ebook",
	media.AZW3: "application/x-mobipocket-ebook",
	media.CBZ:  "application/vnd.comicbook+zip",
	media.CBR:  "application/vnd.comicbook-rar",
	media.CB7:  "application/x-7z-compressed",
}

// file serves the raw book file; http.ServeContent handles Range and conditional requests.
func (a *readerAPI) file(w http.ResponseWriter, r *http.Request) {
	b, ok := a.lookupBook(w, r)
	if !ok {
		return
	}
	ct := contentTypes[b.format]
	if ct == "" {
		ct = "application/octet-stream"
	}
	a.serveFile(w, r, b, ct, nil)
}

// serveFile sends the file of a book the caller has already checked access to. extra may add headers
// (e.g. Content-Disposition) once the file is known to exist.
func (a *readerAPI) serveFile(w http.ResponseWriter, r *http.Request, b readerBook, ct string, extra func(http.Header)) {
	f, err := os.Open(b.path)
	if err != nil {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	w.Header().Set("Content-Type", ct)
	// A file can be rewritten in place (a removed page), so the browser has to ask again every time.
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", fmt.Sprintf(`"%x-%x"`, st.Size(), st.ModTime().UnixNano()))
	if extra != nil {
		extra(w.Header())
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// ---- comic pages ----

type pageDim struct {
	W int `json:"w"`
	H int `json:"h"`
}

// pageMeta is meta.json in a book's cache folder. It is valid for exactly one version of the file.
type pageMeta struct {
	Size      int64     `json:"size"`
	MTime     int64     `json:"mtime"` // unix nanoseconds
	Pages     []pageDim `json:"pages"`
	Extracted bool      `json:"extracted"` // page images are on disk as 0001.img, 0002.img, ...
}

func (m *pageMeta) matches(st os.FileInfo) bool {
	return m != nil && m.Size == st.Size() && m.MTime == st.ModTime().UnixNano()
}

// comicBook checks that the book is a comic archive and returns its file info.
func (a *readerAPI) comicBook(w http.ResponseWriter, r *http.Request) (readerBook, os.FileInfo, bool) {
	b, ok := a.lookupBook(w, r)
	if !ok {
		return b, nil, false
	}
	if !b.format.IsComicArchive() {
		writeError(w, http.StatusBadRequest, "not a comic archive")
		return b, nil, false
	}
	st, err := os.Stat(b.path)
	if err != nil {
		writeError(w, http.StatusNotFound, "file not found")
		return b, nil, false
	}
	return b, st, true
}

func (a *readerAPI) bookDir(id int64) string {
	return filepath.Join(a.pagesDir, strconv.FormatInt(id, 10))
}

func (a *readerAPI) bookLock(id int64) *sync.Mutex {
	l, _ := a.locks.LoadOrStore(id, &sync.Mutex{})
	return l.(*sync.Mutex)
}

func readMeta(dir string) *pageMeta {
	data, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return nil
	}
	var m pageMeta
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	return &m
}

// touch marks the cache folder as recently used, at most once a minute to keep it cheap.
func touch(dir string) {
	p := filepath.Join(dir, "meta.json")
	if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > time.Minute {
		now := time.Now()
		_ = os.Chtimes(p, now, now)
	}
}

// ensureMeta returns the page list of the book, building the disk cache if it is missing or stale.
// For ZIPs the cache holds only the dimensions; for RAR and 7z, which cannot be read page by page,
// it also holds every page image (index-based names, never derived from archive entry names).
func (a *readerAPI) ensureMeta(b readerBook, st os.FileInfo) (*pageMeta, error) {
	dir := a.bookDir(b.id)
	if m := readMeta(dir); m.matches(st) {
		touch(dir)
		return m, nil
	}
	l := a.bookLock(b.id)
	l.Lock()
	defer l.Unlock()
	if m := readMeta(dir); m.matches(st) { // built by a concurrent request
		return m, nil
	}
	m, err := a.build(b, st)
	if err != nil {
		return nil, err
	}
	a.trim(b.id)
	return m, nil
}

func (a *readerAPI) build(b readerBook, st os.FileInfo) (*pageMeta, error) {
	if err := os.MkdirAll(a.pagesDir, 0o755); err != nil {
		return nil, err
	}
	arch, err := media.OpenArchive(b.path, b.format)
	if err != nil {
		return nil, err
	}
	defer arch.Close()
	names := media.PageNames(arch)
	m := &pageMeta{Size: st.Size(), MTime: st.ModTime().UnixNano(), Pages: make([]pageDim, len(names))}
	m.Extracted = media.ArchiveKind(b.path, b.format) != media.CBZ

	tmp := a.bookDir(b.id) + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmp)
		}
	}()

	if m.Extracted {
		if len(names) > extractMaxPages {
			return nil, fmt.Errorf("too many pages (%d, limit %d)", len(names), extractMaxPages)
		}
		index := make(map[string]int, len(names))
		for i, n := range names {
			index[n] = i
		}
		var total int64
		_, err := media.ReadEach(arch, names, maxPageBytes, extractBatchBytes, extractBatch, func(n string, data []byte) error {
			total += int64(len(data))
			if total > extractMaxBytes {
				return fmt.Errorf("archive unpacks to more than %d MiB", extractMaxBytes>>20)
			}
			i := index[n]
			m.Pages[i] = dimsOf(data)
			return os.WriteFile(filepath.Join(tmp, pageFile(i+1)), data, 0o644)
		})
		if err != nil {
			return nil, err
		}
	} else {
		// ZIP: read the page headers with a few workers.
		jobs := make(chan int)
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					if files, _ := arch.ReadFiles([]string{names[i]}, maxPageBytes); files != nil {
						m.Pages[i] = dimsOf(files[names[i]])
					}
				}
			}()
		}
		for i := range names {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	}

	// meta.json is written last; the folder only becomes visible under its final name afterwards.
	data, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(tmp, "meta.json"), data, 0o644); err != nil {
		return nil, err
	}
	dir := a.bookDir(b.id)
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return nil, err
	}
	ok = true
	return m, nil
}

func pageFile(n int) string { return fmt.Sprintf("%04d.img", n) }

// dimsOf reads the image size from the header; 0x0 if the format is unknown or the data broken.
func dimsOf(data []byte) pageDim {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return pageDim{}
	}
	return pageDim{W: cfg.Width, H: cfg.Height}
}

// trim deletes the least recently used book folders until the cache is below its limit.
// The folder of book keep (just built) is never removed.
func (a *readerAPI) trim(keep int64) {
	a.trimMu.Lock()
	defer a.trimMu.Unlock()
	entries, err := os.ReadDir(a.pagesDir)
	if err != nil {
		return
	}
	type dirInfo struct {
		path string
		size int64
		used time.Time
	}
	var dirs []dirInfo
	var total int64
	for _, e := range entries {
		p := filepath.Join(a.pagesDir, e.Name())
		if !e.IsDir() {
			continue
		}
		var size int64
		_ = filepath.WalkDir(p, func(_ string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if fi, err := d.Info(); err == nil {
					size += fi.Size()
				}
			}
			return nil
		})
		used := time.Time{} // no meta.json: leftover of a failed build, goes first
		if fi, err := os.Stat(filepath.Join(p, "meta.json")); err == nil {
			used = fi.ModTime()
		} else if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) < time.Hour {
			continue // a build may be in progress
		}
		total += size
		if e.Name() != strconv.FormatInt(keep, 10) {
			dirs = append(dirs, dirInfo{p, size, used})
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].used.Before(dirs[j].used) })
	for _, d := range dirs {
		if total <= a.cacheLimit {
			break
		}
		if os.RemoveAll(d.path) == nil {
			total -= d.size
		}
	}
}

// pages lists the pages of a comic archive with their dimensions.
func (a *readerAPI) pages(w http.ResponseWriter, r *http.Request) {
	b, st, ok := a.comicBook(w, r)
	if !ok {
		return
	}
	m, err := a.ensureMeta(b, st)
	if err != nil {
		slog.Error("reading comic pages", "book", b.id, "err", err)
		writeError(w, http.StatusUnprocessableEntity, "cannot read the archive")
		return
	}
	type pj struct {
		N      int `json:"n"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	out := make([]pj, len(m.Pages))
	for i, p := range m.Pages {
		out[i] = pj{i + 1, p.W, p.H}
	}
	writeJSON(w, http.StatusOK, map[string]any{"pages": out, "version": fmt.Sprintf("%x-%x", m.Size, m.MTime)})
}

// page serves page image n (1-based).
func (a *readerAPI) page(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(chi.URLParam(r, "n"))
	if err != nil || n < 1 {
		writeError(w, http.StatusNotFound, "page not found")
		return
	}
	a.servePage(w, r, n)
}

// errNoPage says that the book has no page with that number, or that the page cannot be read.
var errNoPage = errors.New("page not found")

// memPage is a page held in memory.
type memPage struct{ *bytes.Reader }

func (memPage) Close() error { return nil }

// openPage opens the image of page n (1-based); name is its name in a ZIP, for the content type.
func (a *readerAPI) openPage(b readerBook, st os.FileInfo, n int) (content io.ReadSeekCloser, name string, err error) {
	if media.ArchiveKind(b.path, b.format) == media.CBZ {
		e, err := a.zips.get(b, st)
		if err != nil {
			return nil, "", err
		}
		defer e.release()
		if n > len(e.pages) {
			return nil, "", errNoPage
		}
		name = e.pages[n-1]
		files, err := e.arch.ReadFiles([]string{name}, maxPageBytes)
		data, have := files[name]
		if err != nil || !have {
			return nil, "", errNoPage
		}
		return memPage{bytes.NewReader(data)}, name, nil
	}
	m, err := a.ensureMeta(b, st)
	if err != nil {
		return nil, "", err
	}
	if n > len(m.Pages) {
		return nil, "", errNoPage
	}
	f, err := os.Open(filepath.Join(a.bookDir(b.id), pageFile(n)))
	if err != nil {
		return nil, "", errNoPage
	}
	return f, "", nil
}

// servePage serves page n (1-based) of the book in the URL; it checks access itself.
func (a *readerAPI) servePage(w http.ResponseWriter, r *http.Request, n int) {
	b, st, ok := a.comicBook(w, r)
	if !ok {
		return
	}
	etag := fmt.Sprintf(`"%x-%x-%d"`, st.Size(), st.ModTime().UnixNano(), n)
	if r.Header.Get("If-None-Match") == etag {
		// Revalidation: skip decompressing the page.
		w.Header().Set("ETag", etag)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	content, name, err := a.openPage(b, st, n)
	if errors.Is(err, errNoPage) {
		writeError(w, http.StatusNotFound, "page not found")
		return
	}
	if err != nil {
		msg := "extracting comic"
		if media.ArchiveKind(b.path, b.format) == media.CBZ {
			msg = "opening comic"
		}
		slog.Error(msg, "book", b.id, "err", err)
		writeError(w, http.StatusUnprocessableEntity, "cannot read the archive")
		return
	}
	defer content.Close()
	head := make([]byte, 512)
	k, _ := io.ReadFull(content, head)
	_, _ = content.Seek(0, io.SeekStart)
	w.Header().Set("Content-Type", imageType(head[:k], name))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("ETag", etag)
	http.ServeContent(w, r, "", st.ModTime(), content)
}

func thumbFile(n int) string { return fmt.Sprintf("%04d.jpg", n) }

// thumb serves a small JPEG of page n (1-based). Thumbnails are created on first use and kept in
// <book cache folder>/thumbs, so they vanish together with the folder when the file changes.
func (a *readerAPI) thumb(w http.ResponseWriter, r *http.Request) {
	b, st, ok := a.comicBook(w, r)
	if !ok {
		return
	}
	n, err := strconv.Atoi(chi.URLParam(r, "n"))
	if err != nil || n < 1 {
		writeError(w, http.StatusNotFound, "page not found")
		return
	}
	etag := fmt.Sprintf(`"%x-%x-%d-thumb"`, st.Size(), st.ModTime().UnixNano(), n)
	if r.Header.Get("If-None-Match") == etag {
		w.Header().Set("ETag", etag)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	m, err := a.ensureMeta(b, st)
	if err != nil {
		slog.Error("reading comic pages", "book", b.id, "err", err)
		writeError(w, http.StatusUnprocessableEntity, "cannot read the archive")
		return
	}
	if n > len(m.Pages) {
		writeError(w, http.StatusNotFound, "page not found")
		return
	}
	data, err := a.pageThumb(b, st, m, n)
	if err != nil {
		slog.Warn("creating page thumbnail", "book", b.id, "page", n, "err", err)
		writeError(w, http.StatusNotFound, "page not found")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("ETag", etag)
	http.ServeContent(w, r, "", st.ModTime(), bytes.NewReader(data))
}

// pageThumb returns thumbnail n from the cache, creating it on first use.
func (a *readerAPI) pageThumb(b readerBook, st os.FileInfo, m *pageMeta, n int) ([]byte, error) {
	if data, err := os.ReadFile(filepath.Join(a.bookDir(b.id), "thumbs", thumbFile(n))); err == nil {
		return data, nil
	}
	return a.makeThumb(b, st, m, n)
}

// makeThumb renders thumbnail n and stores it, unless the cache folder was rebuilt meanwhile.
func (a *readerAPI) makeThumb(b readerBook, st os.FileInfo, m *pageMeta, n int) ([]byte, error) {
	var src []byte
	if m.Extracted {
		var err error
		if src, err = os.ReadFile(filepath.Join(a.bookDir(b.id), pageFile(n))); err != nil {
			return nil, err
		}
	} else {
		e, err := a.zips.get(b, st)
		if err != nil {
			return nil, err
		}
		defer e.release()
		if n > len(e.pages) {
			return nil, errors.New("page out of range")
		}
		name := e.pages[n-1]
		files, err := e.arch.ReadFiles([]string{name}, maxPageBytes)
		if err != nil || files[name] == nil {
			return nil, fmt.Errorf("reading page: %v", err)
		}
		src = files[name]
	}
	data, err := media.ThumbnailAt(src, pageThumbWidth)
	if err != nil {
		return nil, err
	}
	// Store only if the folder still belongs to this version of the file; a rebuild holds the same lock.
	l := a.bookLock(b.id)
	l.Lock()
	if readMeta(a.bookDir(b.id)).matches(st) {
		_ = media.WriteFileAtomic(filepath.Join(a.bookDir(b.id), "thumbs", thumbFile(n)), data)
	}
	l.Unlock()
	if a.thumbsMade.Add(1)%64 == 0 {
		a.trim(b.id)
	}
	return data, nil
}

var extTypes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif", ".jxl": "image/jxl", ".bmp": "image/bmp",
}

func imageType(head []byte, name string) string {
	if t := http.DetectContentType(head); strings.HasPrefix(t, "image/") {
		return t
	}
	if t := extTypes[strings.ToLower(path.Ext(name))]; t != "" {
		return t
	}
	return "application/octet-stream"
}

// ---- open ZIP cache ----

// archiveLRU keeps a few CBZ files open so page turns do not reopen and relist the archive.
// Entries are keyed by book id, size and mtime, so a changed file is reopened. It is safe for
// concurrent use; an evicted archive is closed once the last request using it is done.
type archiveLRU struct {
	mu    sync.Mutex
	max   int
	order *list.List // front = most recently used
	items map[string]*list.Element
}

type zipEntry struct {
	key     string
	id      int64
	arch    media.Archive
	pages   []string // in reading order
	refs    int
	evicted bool
	lru     *archiveLRU
}

func newArchiveLRU(max int) *archiveLRU {
	return &archiveLRU{max: max, order: list.New(), items: map[string]*list.Element{}}
}

// get returns the open archive of b; the caller must call release.
func (c *archiveLRU) get(b readerBook, st os.FileInfo) (*zipEntry, error) {
	key := fmt.Sprintf("%d/%d/%d", b.id, st.Size(), st.ModTime().UnixNano())
	if e := c.lookup(key); e != nil {
		return e, nil
	}
	arch, err := media.OpenArchive(b.path, b.format) // outside the lock: this reads the file
	if err != nil {
		return nil, err
	}
	n := &zipEntry{key: key, id: b.id, arch: arch, pages: media.PageNames(arch), lru: c}

	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok { // a concurrent request was faster
		_ = arch.Close()
		e := el.Value.(*zipEntry)
		e.refs++
		c.order.MoveToFront(el)
		return e, nil
	}
	// Older versions of the same file are dead.
	for k, el := range c.items {
		if el.Value.(*zipEntry).id == b.id {
			c.remove(k, el)
		}
	}
	n.refs = 1
	c.items[key] = c.order.PushFront(n)
	for c.order.Len() > c.max {
		last := c.order.Back()
		c.remove(last.Value.(*zipEntry).key, last)
	}
	return n, nil
}

func (c *archiveLRU) lookup(key string) *zipEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil
	}
	c.order.MoveToFront(el)
	e := el.Value.(*zipEntry)
	e.refs++
	return e
}

// remove drops an entry; the caller holds c.mu.
func (c *archiveLRU) remove(key string, el *list.Element) {
	e := el.Value.(*zipEntry)
	c.order.Remove(el)
	delete(c.items, key)
	e.evicted = true
	if e.refs == 0 {
		_ = e.arch.Close()
	}
}

func (e *zipEntry) release() {
	e.lru.mu.Lock()
	defer e.lru.mu.Unlock()
	e.refs--
	if e.evicted && e.refs == 0 {
		_ = e.arch.Close()
	}
}
