package server

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/pagecache"
)

// opdsPageSize is how many entries a feed page holds.
const opdsPageSize = 50

// maxOPDSPage bounds ?page= so absurd values cannot produce huge OFFSETs.
const maxOPDSPage = 1_000_000

// opdsAPI serves the OPDS 1.2 (Atom) and OPDS 2.0 (JSON) catalogs. It must run behind middleware
// that puts the user into the request context (the app-password auth for /opds). Everything it
// returns is filtered through access.go; hidden content answers 404.
type opdsAPI struct {
	db     *sql.DB
	reader *readerAPI
	libs   *libraryAPI // for the cover handlers
	now    func() time.Time
}

func newOPDSAPI(db *sql.DB, reader *readerAPI, dataDir string) *opdsAPI {
	return &opdsAPI{db: db, reader: reader, libs: &libraryAPI{db: db, dataDir: dataDir}, now: time.Now}
}

// opdsVer selects the flavour of a catalog.
type opdsVer int

const (
	opdsV1 opdsVer = 1 // OPDS 1.2, Atom
	opdsV2 opdsVer = 2 // OPDS 2.0, JSON
)

func (v opdsVer) base() string {
	if v == opdsV2 {
		return "/opds/v2"
	}
	return "/opds/v1.2"
}

// routes registers everything below /opds.
func (o *opdsAPI) routes(r chi.Router) {
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, opdsV1.base()+"/catalog", http.StatusFound)
	})
	for _, v := range []opdsVer{opdsV1, opdsV2} {
		r.Route(strings.TrimPrefix(v.base(), "/opds"), func(r chi.Router) {
			r.Get("/catalog", o.serve(v, o.catalog))
			r.Get("/libraries", o.serve(v, o.libraries))
			r.Get("/libraries/{id}", o.serve(v, o.library))
			r.Get("/libraries/{id}/standalone", o.serve(v, o.standalone))
			r.Get("/series/{id}", o.serve(v, o.seriesFeed))
			r.Get("/recent", o.serve(v, o.recent))
			r.Get("/continue", o.serve(v, o.continueFeed))
			r.Get("/search", o.serve(v, o.search))
			if v == opdsV1 {
				r.Get("/search.xml", o.openSearch)
			}

			r.Get("/books/{id}/file", o.file)
			r.Get("/books/{id}/cover", o.libs.bookCover)
			r.Get("/books/{id}/thumbnail", o.libs.bookCover)
			r.Get("/books/{id}/pages/{n}", o.page)
			r.Get("/series/{id}/cover", o.libs.seriesCover)
			r.Get("/series/{id}/thumbnail", o.libs.seriesCover)
		})
	}
}

// ---- feed model, shared by both flavours ----

type opdsFeed struct {
	id, title string
	path      string     // absolute path of the feed, without query
	query     url.Values // parameters kept in paging links (e.g. the search term)
	acq       bool       // acquisition feed (books); otherwise navigation
	up        string     // absolute path of the parent feed
	root      bool       // the catalog: carries the search links
	navs      []opdsNav
	books     []opdsBook
	groups    []opdsGroup // OPDS 2 catalog: publication groups
	paged     bool
	page      int
	total     int // all results of a paged feed
}

type opdsNav struct {
	id, title, href, summary, thumb string
	acq                             bool // the target is an acquisition feed
}

type opdsGroup struct {
	title, href string
	books       []opdsBook
}

func (f *opdsFeed) lastPage() int { return max(1, (f.total+opdsPageSize-1)/opdsPageSize) }

// pageHref is the address of page p of the feed.
func (f *opdsFeed) pageHref(p int) string {
	q := url.Values{}
	for k, v := range f.query {
		q[k] = v
	}
	if p > 1 {
		q.Set("page", strconv.Itoa(p))
	}
	if len(q) == 0 {
		return f.path
	}
	return f.path + "?" + q.Encode()
}

// opdsError is answered as is by serve.
type opdsError struct {
	status int
	msg    string
}

func (e *opdsError) Error() string { return e.msg }

var (
	errOPDSNotFound = &opdsError{http.StatusNotFound, "not found"}
)

func (o *opdsAPI) serve(v opdsVer, build func(*http.Request, opdsVer) (*opdsFeed, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, err := build(r, v)
		var oe *opdsError
		switch {
		case errors.As(err, &oe):
			writeError(w, oe.status, oe.msg)
			return
		case err != nil:
			serverError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-cache")
		if v == opdsV2 {
			o.renderV2(w, r, f)
		} else {
			o.renderV1(w, r, f)
		}
	}
}

// pageParam reads ?page= (1-based).
func pageParam(r *http.Request) (int, error) {
	s := r.URL.Query().Get("page")
	if s == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > maxOPDSPage {
		return 0, &opdsError{http.StatusBadRequest, "invalid page"}
	}
	return n, nil
}

// idParam reads the {id} of the path; a bad id is just as missing as an unknown one.
func idParam(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errOPDSNotFound
	}
	return id, nil
}

// ---- feeds ----

func (o *opdsAPI) catalog(r *http.Request, v opdsVer) (*opdsFeed, error) {
	b := v.base()
	f := &opdsFeed{id: "urn:tsundoku:opds:catalog", title: "Tsundoku", path: b + "/catalog", root: true}
	f.navs = []opdsNav{
		{id: "urn:tsundoku:opds:continue", title: "Continue reading", href: b + "/continue", acq: true,
			summary: "Books you have started"},
		{id: "urn:tsundoku:opds:recent", title: "Recently added", href: b + "/recent", acq: true,
			summary: "The newest books"},
		{id: "urn:tsundoku:opds:libraries", title: "Libraries", href: b + "/libraries",
			summary: "Browse by library"},
	}
	if v == opdsV2 {
		u := currentUser(r)
		cont, _, err := o.bookPage(r.Context(), u, "rp.completed = 0 AND rp.percent > 0", nil, "rp.updated_at DESC, b.id DESC", 1, 6)
		if err != nil {
			return nil, err
		}
		recent, _, err := o.bookPage(r.Context(), u, "1", nil, "b.created_at DESC, b.id DESC", 1, 12)
		if err != nil {
			return nil, err
		}
		if len(cont) > 0 {
			f.groups = append(f.groups, opdsGroup{title: "Continue reading", href: b + "/continue", books: cont})
		}
		if len(recent) > 0 {
			f.groups = append(f.groups, opdsGroup{title: "Recently added", href: b + "/recent", books: recent})
		}
	}
	return f, nil
}

func (o *opdsAPI) libraries(r *http.Request, v opdsVer) (*opdsFeed, error) {
	b := v.base()
	lv, args := libraryVisible(currentUser(r), "l.id")
	rows, err := o.db.QueryContext(r.Context(), `SELECT l.id, l.name, l.kind FROM libraries l WHERE `+lv+
		` ORDER BY l.name COLLATE NOCASE, l.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	f := &opdsFeed{id: "urn:tsundoku:opds:libraries", title: "Libraries", path: b + "/libraries", up: b + "/catalog"}
	for rows.Next() {
		var id int64
		var name, kind string
		if err := rows.Scan(&id, &name, &kind); err != nil {
			return nil, err
		}
		f.navs = append(f.navs, opdsNav{id: fmt.Sprintf("urn:tsundoku:library:%d", id), title: name,
			href: fmt.Sprintf("%s/libraries/%d", b, id), summary: kind + " library"})
	}
	return f, rows.Err()
}

// visibleLibrary returns the name of library id, or errOPDSNotFound.
func (o *opdsAPI) visibleLibrary(r *http.Request, id int64) (string, error) {
	lv, args := libraryVisible(currentUser(r), "l.id")
	var name string
	err := o.db.QueryRowContext(r.Context(), `SELECT l.name FROM libraries l WHERE l.id = ? AND `+lv,
		append([]any{id}, args...)...).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errOPDSNotFound
	}
	return name, err
}

// library lists the series of a library, preceded on the first page by an entry for the books
// outside any series (the web UI shows those as standalone books).
func (o *opdsAPI) library(r *http.Request, v opdsVer) (*opdsFeed, error) {
	id, err := idParam(r)
	if err != nil {
		return nil, err
	}
	page, err := pageParam(r)
	if err != nil {
		return nil, err
	}
	name, err := o.visibleLibrary(r, id)
	if err != nil {
		return nil, err
	}
	b := v.base()
	f := &opdsFeed{id: fmt.Sprintf("urn:tsundoku:library:%d", id), title: name,
		path: fmt.Sprintf("%s/libraries/%d", b, id), up: b + "/libraries", paged: true, page: page}
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	sv += opdsHasBooks
	if err := o.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM series s WHERE s.library_id = ? AND `+sv,
		append([]any{id}, sargs...)...).Scan(&f.total); err != nil {
		return nil, err
	}
	if page == 1 {
		bv, bargs := bookVisible(u)
		var has bool
		if err := o.db.QueryRowContext(r.Context(), `SELECT EXISTS (SELECT 1 FROM books b
			WHERE b.library_id = ? AND b.series_id IS NULL AND `+bv+`)`, append([]any{id}, bargs...)...).Scan(&has); err != nil {
			return nil, err
		}
		if has {
			f.navs = append(f.navs, opdsNav{id: fmt.Sprintf("urn:tsundoku:library:%d:standalone", id),
				title: "Books without series", href: fmt.Sprintf("%s/libraries/%d/standalone", b, id), acq: true})
		}
	}
	rows, err := o.db.QueryContext(r.Context(), `SELECT s.id, s.title, s.summary, a.name FROM series s
		LEFT JOIN authors a ON a.id = s.author_id WHERE s.library_id = ? AND `+sv+`
		ORDER BY COALESCE(s.sort_title, s.title) COLLATE NOCASE, s.id LIMIT ? OFFSET ?`,
		append(append([]any{id}, sargs...), opdsPageSize, (page-1)*opdsPageSize)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	navs, err := scanSeriesNavs(rows, b)
	if err != nil {
		return nil, err
	}
	f.navs = append(f.navs, navs...)
	return f, nil
}

// opdsHasBooks leaves series without books (wanted through the requests) out of the series lists.
const opdsHasBooks = ` AND EXISTS (SELECT 1 FROM books hb WHERE hb.series_id = s.id)`

func scanSeriesNavs(rows *sql.Rows, base string) ([]opdsNav, error) {
	var out []opdsNav
	for rows.Next() {
		var id int64
		var title string
		var summary, author *string
		if err := rows.Scan(&id, &title, &summary, &author); err != nil {
			return nil, err
		}
		n := opdsNav{id: fmt.Sprintf("urn:tsundoku:series:%d", id), title: title, acq: true,
			href: fmt.Sprintf("%s/series/%d", base, id), thumb: fmt.Sprintf("%s/series/%d/thumbnail", base, id)}
		if summary != nil {
			n.summary = *summary
		} else if author != nil {
			n.summary = *author
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (o *opdsAPI) standalone(r *http.Request, v opdsVer) (*opdsFeed, error) {
	id, err := idParam(r)
	if err != nil {
		return nil, err
	}
	page, err := pageParam(r)
	if err != nil {
		return nil, err
	}
	name, err := o.visibleLibrary(r, id)
	if err != nil {
		return nil, err
	}
	b := v.base()
	f := &opdsFeed{id: fmt.Sprintf("urn:tsundoku:library:%d:standalone", id), title: name + ": books without series",
		path: fmt.Sprintf("%s/libraries/%d/standalone", b, id), up: fmt.Sprintf("%s/libraries/%d", b, id),
		acq: true, paged: true, page: page}
	f.books, f.total, err = o.bookPage(r.Context(), currentUser(r), "b.library_id = ? AND b.series_id IS NULL",
		[]any{id}, "b.title COLLATE NOCASE, b.id", page, opdsPageSize)
	return f, err
}

func (o *opdsAPI) seriesFeed(r *http.Request, v opdsVer) (*opdsFeed, error) {
	id, err := idParam(r)
	if err != nil {
		return nil, err
	}
	page, err := pageParam(r)
	if err != nil {
		return nil, err
	}
	sv, sargs := seriesVisible(currentUser(r))
	var title string
	var lib int64
	err = o.db.QueryRowContext(r.Context(), `SELECT s.title, s.library_id FROM series s WHERE s.id = ? AND `+sv,
		append([]any{id}, sargs...)...).Scan(&title, &lib)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errOPDSNotFound
	}
	if err != nil {
		return nil, err
	}
	b := v.base()
	f := &opdsFeed{id: fmt.Sprintf("urn:tsundoku:series:%d", id), title: title, path: fmt.Sprintf("%s/series/%d", b, id),
		up: fmt.Sprintf("%s/libraries/%d", b, lib), acq: true, paged: true, page: page}
	f.books, f.total, err = o.bookPage(r.Context(), currentUser(r), "b.series_id = ?", []any{id},
		"b.number IS NULL, b.number, b.title COLLATE NOCASE, b.id", page, opdsPageSize)
	return f, err
}

func (o *opdsAPI) recent(r *http.Request, v opdsVer) (*opdsFeed, error) {
	page, err := pageParam(r)
	if err != nil {
		return nil, err
	}
	b := v.base()
	f := &opdsFeed{id: "urn:tsundoku:opds:recent", title: "Recently added", path: b + "/recent", up: b + "/catalog",
		acq: true, paged: true, page: page}
	f.books, f.total, err = o.bookPage(r.Context(), currentUser(r), "1", nil, "b.created_at DESC, b.id DESC", page, opdsPageSize)
	return f, err
}

func (o *opdsAPI) continueFeed(r *http.Request, v opdsVer) (*opdsFeed, error) {
	page, err := pageParam(r)
	if err != nil {
		return nil, err
	}
	b := v.base()
	f := &opdsFeed{id: "urn:tsundoku:opds:continue", title: "Continue reading", path: b + "/continue", up: b + "/catalog",
		acq: true, paged: true, page: page}
	f.books, f.total, err = o.bookPage(r.Context(), currentUser(r), "rp.completed = 0 AND rp.percent > 0", nil, "rp.updated_at DESC, b.id DESC", page, opdsPageSize)
	return f, err
}

// likeEscape escapes s for LIKE ... ESCAPE '\'.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ftsQuery turns free text into an FTS5 query: every word is a quoted prefix term (no operators).
func ftsQuery(q string) string {
	words := strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) > 8 {
		words = words[:8]
	}
	for i, w := range words {
		words[i] = `"` + w + `"*`
	}
	return strings.Join(words, " ")
}

// search finds series by title and books by title or author. Each page holds up to opdsPageSize series
// and up to opdsPageSize books.
func (o *opdsAPI) search(r *http.Request, v opdsVer) (*opdsFeed, error) {
	page, err := pageParam(r)
	if err != nil {
		return nil, err
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	key := "q"
	if v == opdsV2 {
		key = "query"
		if p := strings.TrimSpace(r.URL.Query().Get("query")); p != "" || q == "" {
			q = p
		}
	}
	if rs := []rune(q); len(rs) > 200 {
		q = string(rs[:200])
	}
	b := v.base()
	f := &opdsFeed{id: "urn:tsundoku:opds:search", title: "Search: " + q, path: b + "/search", up: b + "/catalog",
		query: url.Values{key: {q}}, acq: true, paged: true, page: page}
	if q == "" {
		return f, nil
	}
	u := currentUser(r)
	like := "%" + likeEscape(q) + "%"

	sv, sargs := seriesVisible(u)
	swhere := ` FROM series s LEFT JOIN authors a ON a.id = s.author_id
		WHERE (s.title LIKE ? ESCAPE '\' OR s.original_title LIKE ? ESCAPE '\') AND ` + sv + opdsHasBooks
	sa := append([]any{like, like}, sargs...)
	var nSeries int
	if err := o.db.QueryRowContext(r.Context(), `SELECT COUNT(*)`+swhere, sa...).Scan(&nSeries); err != nil {
		return nil, err
	}
	rows, err := o.db.QueryContext(r.Context(), `SELECT s.id, s.title, s.summary, a.name`+swhere+
		` ORDER BY COALESCE(s.sort_title, s.title) COLLATE NOCASE, s.id LIMIT ? OFFSET ?`,
		append(append([]any{}, sa...), opdsPageSize, (page-1)*opdsPageSize)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if f.navs, err = scanSeriesNavs(rows, b); err != nil {
		return nil, err
	}
	rows.Close()

	cond := `(b.title LIKE ? ESCAPE '\' OR b.id IN (SELECT ba.book_id FROM book_authors ba JOIN authors au ON au.id = ba.author_id
		WHERE au.name LIKE ? ESCAPE '\')`
	args := []any{like, like}
	if fq := ftsQuery(q); fq != "" {
		cond += ` OR b.id IN (SELECT rowid FROM books_fts WHERE books_fts MATCH ?)`
		args = append(args, fq)
	}
	cond += `)`
	var nBooks int
	f.books, nBooks, err = o.bookPage(r.Context(), u, cond, args, "b.title COLLATE NOCASE, b.id", page, opdsPageSize)
	if err != nil {
		return nil, err
	}
	f.total = max(nSeries, nBooks)
	return f, nil
}

// ---- books ----

type opdsBook struct {
	ID          int64
	Title       string
	Number      *float64
	Format      string
	PageCount   *int
	Summary     *string
	Publisher   *string
	Language    *string
	ReleaseDate *string
	Year        *int
	HasCover    bool
	UpdatedAt   string
	SeriesID    *int64
	SeriesTitle *string
	Kind        string
	Authors     []string
	// Reading progress of the current user.
	Locator    *string
	ProgressAt *string
}

const opdsBookFrom = `
	FROM books b
	LEFT JOIN series sr ON sr.id = b.series_id
	JOIN libraries lb ON lb.id = b.library_id
	LEFT JOIN read_progress rp ON rp.book_id = b.id AND rp.user_id = ?`

// bookPage loads one page of the visible books matching where (which may use b, sr, lb and rp) and
// the total number of matches. Authors are loaded for the whole page with one query.
func (o *opdsAPI) bookPage(ctx context.Context, u *auth.User, where string, args []any, order string, page, per int) ([]opdsBook, int, error) {
	bv, bargs := bookVisible(u)
	cond := ` WHERE (` + where + `) AND ` + bv
	all := append(append([]any{u.ID}, args...), bargs...)
	var total int
	if err := o.db.QueryRowContext(ctx, `SELECT COUNT(*)`+opdsBookFrom+cond, all...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := o.db.QueryContext(ctx, `SELECT b.id, b.title, b.number, b.format, b.page_count, b.summary, b.publisher,
		b.language, b.release_date, b.year, b.has_cover, b.updated_at, b.series_id, sr.title, lb.kind, rp.locator, rp.updated_at`+
		opdsBookFrom+cond+` ORDER BY `+order+` LIMIT ? OFFSET ?`, append(all, per, (page-1)*per)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var books []opdsBook
	for rows.Next() {
		var b opdsBook
		if err := rows.Scan(&b.ID, &b.Title, &b.Number, &b.Format, &b.PageCount, &b.Summary, &b.Publisher, &b.Language,
			&b.ReleaseDate, &b.Year, &b.HasCover, &b.UpdatedAt, &b.SeriesID, &b.SeriesTitle, &b.Kind, &b.Locator, &b.ProgressAt); err != nil {
			return nil, 0, err
		}
		books = append(books, b)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()
	return books, total, o.loadAuthors(ctx, books)
}

// loadAuthors fills the authors of all books with one query.
func (o *opdsAPI) loadAuthors(ctx context.Context, books []opdsBook) error {
	if len(books) == 0 {
		return nil
	}
	idx := make(map[int64]int, len(books))
	args := make([]any, len(books))
	for i, b := range books {
		idx[b.ID] = i
		args[i] = b.ID
	}
	rows, err := o.db.QueryContext(ctx, `SELECT ba.book_id, a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id
		WHERE ba.book_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(books)), ",")+`) ORDER BY ba.rowid`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		i := idx[id]
		if !containsString(books[i].Authors, name) {
			books[i].Authors = append(books[i].Authors, name)
		}
	}
	return rows.Err()
}

func containsString(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// opdsMimeTypes are the types of the acquisition links and downloads.
var opdsMimeTypes = map[media.Format]string{
	media.EPUB: "application/epub+zip",
	media.PDF:  "application/pdf",
	media.CBZ:  "application/vnd.comicbook+zip",
	media.CBR:  "application/vnd.comicbook-rar",
	media.CB7:  "application/x-cb7",
	media.MOBI: "application/x-mobipocket-ebook",
	media.AZW3: "application/vnd.amazon.ebook",
}

func opdsMime(format string) string {
	if t := opdsMimeTypes[media.Format(format)]; t != "" {
		return t
	}
	return "application/octet-stream"
}

// streamable reports whether the book has page images the PSE link can serve.
func (b opdsBook) streamable() bool {
	return media.Format(b.Format).IsComicArchive() && b.PageCount != nil && *b.PageCount > 0
}

// lastRead returns the 1-based page the user stopped at (the locator of comics is the page number).
func (b opdsBook) lastRead() (page int, at string, ok bool) {
	if b.Locator == nil || !b.streamable() {
		return 0, "", false
	}
	n, err := strconv.Atoi(*b.Locator)
	if err != nil || n < 1 {
		return 0, "", false
	}
	return n, rfc3339(derefString(b.ProgressAt), time.Time{}), true
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// issued is the publication date of the book as far as known.
func (b opdsBook) issued() string {
	if b.ReleaseDate != nil && *b.ReleaseDate != "" {
		return *b.ReleaseDate
	}
	if b.Year != nil && *b.Year > 0 {
		return strconv.Itoa(*b.Year)
	}
	return ""
}

// rfc3339 converts an SQLite timestamp (UTC, "2006-01-02 15:04:05") to RFC 3339; fallback if unparsable.
func rfc3339(s string, fallback time.Time) string {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	if fallback.IsZero() {
		return ""
	}
	return fallback.UTC().Format(time.RFC3339)
}

// ---- downloads, covers and pages ----

// file downloads a book with a readable file name; Range requests work.
func (o *opdsAPI) file(w http.ResponseWriter, r *http.Request) {
	b, ok := o.reader.lookupBook(w, r)
	if !ok {
		return
	}
	var title string
	if err := o.db.QueryRowContext(r.Context(), `SELECT title FROM books WHERE id = ?`, b.id).Scan(&title); err != nil {
		serverError(w, err)
		return
	}
	name := downloadName(title, string(b.format))
	o.reader.serveFile(w, r, b, opdsMime(string(b.format)), func(h http.Header) {
		h.Set("Content-Disposition", contentDisposition(name))
	})
}

// downloadName builds "<title>.<ext>" with a name that is valid on every file system, as the library
// names its files (Windows-forbidden characters become look-alikes).
func downloadName(title, format string) string {
	title = library.SafeName(title)
	if title == "" {
		title = "book"
	}
	return title + "." + format
}

// asciiLookalikes maps the look-alikes of SafeName to a sensible ASCII fallback. The fullwidth ones
// are what older versions made, files may still be named with them.
var asciiLookalikes = map[rune]string{
	'\uFE61': "_", '\uA789': " -", '\u01C0': "-", '\u2033': "'", '\u2215': "-", '\u29F5': "-",
	// ＜ ＞ ？ are the same in both generations.
	'＜': "_", '＞': "_", '？': "_",
	'／': "-", '＼': "-", '：': " -", '＊': "_", '＂': "'", '｜': "-",
}

// contentDisposition returns an attachment header with an ASCII fallback and the RFC 5987 name.
func contentDisposition(name string) string {
	var ab strings.Builder
	for _, r := range name {
		if m, ok := asciiLookalikes[r]; ok {
			ab.WriteString(m)
		} else if r < 0x20 || r > 0x7e || r == '"' || r == '\\' || r == '%' {
			ab.WriteByte('_')
		} else {
			ab.WriteRune(r)
		}
	}
	ascii := ab.String()
	var enc strings.Builder
	for _, c := range []byte(name) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte("!#$&+-.^_`|~", c) >= 0:
			enc.WriteByte(c)
		default:
			fmt.Fprintf(&enc, "%%%02X", c)
		}
	}
	return `attachment; filename="` + ascii + `"; filename*=UTF-8''` + enc.String()
}

// captureWriter buffers a response so that it can be examined and replayed.
type captureWriter struct {
	h      http.Header
	status int
	body   bytes.Buffer
}

func (c *captureWriter) Header() http.Header { return c.h }
func (c *captureWriter) WriteHeader(s int) {
	if c.status == 0 {
		c.status = s
	}
}
func (c *captureWriter) Write(p []byte) (int, error) {
	c.WriteHeader(http.StatusOK)
	return c.body.Write(p)
}

const maxPSEWidth = 16384

// page serves page n (0-based, as OPDS-PSE counts) of a comic. With ?maxWidth= larger pages are scaled
// down to JPEG. Reading a page never changes the reading progress; apps prefetch pages.
func (o *opdsAPI) page(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(chi.URLParam(r, "n"))
	if err != nil || n < 0 || n >= maxOPDSPage {
		writeError(w, http.StatusNotFound, "page not found")
		return
	}
	mw := 0
	if s := r.URL.Query().Get("maxWidth"); s != "" {
		if mw, err = strconv.Atoi(s); err != nil {
			writeError(w, http.StatusBadRequest, "invalid maxWidth")
			return
		}
	}
	if mw <= 0 || mw > maxPSEWidth {
		o.reader.servePage(w, r, n+1)
		return
	}

	// Scaling: fetch the original unconditionally, then decide on the ETag of what is sent.
	inm := r.Header.Get("If-None-Match")
	r2 := r.Clone(r.Context())
	r2.Header.Del("Range")
	r2.Header.Del("If-None-Match")
	r2.Header.Del("If-Modified-Since")
	cw := &captureWriter{h: http.Header{}}
	o.reader.servePage(cw, r2, n+1)
	if cw.status != http.StatusOK {
		copyHeader(w.Header(), cw.h)
		w.WriteHeader(cw.status)
		_, _ = w.Write(cw.body.Bytes())
		return
	}
	body, etag, ctype := cw.body.Bytes(), cw.h.Get("ETag"), cw.h.Get("Content-Type")
	if d := pagecache.DimsOf(body); d.W > mw {
		if small, err := media.ThumbnailAt(body, mw); err == nil {
			body, ctype = small, "image/jpeg"
			etag = strings.TrimSuffix(etag, `"`) + `-w` + strconv.Itoa(mw) + `"`
		}
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Cache-Control", "private, max-age=86400")
	if etag != "" {
		h.Set("ETag", etag)
		if inm == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}

func copyHeader(dst, src http.Header) {
	for k, v := range src {
		dst[k] = v
	}
}

// openSearch describes the search for clients that follow the OpenSearch link of the catalog.
func (o *opdsAPI) openSearch(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/opensearchdescription+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/">
<ShortName>Tsundoku</ShortName>
<Description>Search series and books in Tsundoku</Description>
<InputEncoding>UTF-8</InputEncoding>
<Url type="%s" template="%s/search?q={searchTerms}"/>
</OpenSearchDescription>
`, atomAcqType, opdsV1.base())
}
