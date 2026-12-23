package server

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/pagecache"
)

const (
	maxLocatorBytes  = 2048
	maxSettingsBytes = 16 << 10
)

// readerAPI serves book files, comic pages, reading progress, bookmarks and notes, and reader settings.
type readerAPI struct {
	db    *sql.DB
	cache *pagecache.Cache // comic pages
}

func newReaderAPI(db *sql.DB, dataDir string) *readerAPI {
	return &readerAPI{db: db, cache: pagecache.New(dataDir)}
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

// comic is the book as the page cache reads it.
func (b readerBook) comic() pagecache.Book {
	return pagecache.Book{ID: b.id, Path: b.path, Format: b.format}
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

// pages lists the pages of a comic archive with their dimensions.
func (a *readerAPI) pages(w http.ResponseWriter, r *http.Request) {
	b, st, ok := a.comicBook(w, r)
	if !ok {
		return
	}
	m, err := a.cache.Meta(b.comic(), st)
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
	content, name, err := a.cache.OpenPage(b.comic(), st, n)
	if errors.Is(err, pagecache.ErrNoPage) {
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
	m, err := a.cache.Meta(b.comic(), st)
	if err != nil {
		slog.Error("reading comic pages", "book", b.id, "err", err)
		writeError(w, http.StatusUnprocessableEntity, "cannot read the archive")
		return
	}
	if n > len(m.Pages) {
		writeError(w, http.StatusNotFound, "page not found")
		return
	}
	data, err := a.cache.Thumb(b.comic(), st, m, n)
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
