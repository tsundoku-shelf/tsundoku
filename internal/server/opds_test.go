package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

type opdsEnv struct {
	t     *testing.T
	db    *sql.DB
	data  string
	h     http.Handler
	users map[string]*auth.User
}

// newOPDSEnv mounts the OPDS routes behind a middleware that signs in the user named by X-Test-User.
//
//	admin (1): sees everything; reader (2): library 1; kid (3): library 1, age limit 10, unrated allowed.
//	Library 1 (comic): series 1 "Saga" (books 1, 2: CBZ with 3 pages), series 2 "Adult Tales" (rated Adult, book 4),
//	book 3 (EPUB, no series). Library 2 (book): book 5 (no series).
func newOPDSEnv(t *testing.T) *opdsEnv {
	t.Helper()
	data := t.TempDir()
	conn, err := db.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	e := &opdsEnv{t: t, db: conn, data: data, users: map[string]*auth.User{}}
	age := 10
	e.users["admin"] = &auth.User{ID: 1, Username: "admin", Role: auth.RoleAdmin}
	e.users["reader"] = &auth.User{ID: 2, Username: "reader", Role: auth.RoleReader}
	e.users["kid"] = &auth.User{ID: 3, Username: "kid", Role: auth.RoleReader, MaxAgeRating: &age, AllowUnrated: true}
	for _, u := range e.users {
		e.exec(`INSERT INTO users (id, username, password_hash, role) VALUES (?, ?, 'x', ?)`, u.ID, u.Username, string(u.Role))
	}
	e.exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'Comics', '/lib/c', 'comic'), (2, 'Novels', '/lib/n', 'book')`)
	e.exec(`INSERT INTO user_libraries (user_id, library_id) VALUES (2, 1), (3, 1)`)
	e.exec(`INSERT INTO series (id, library_id, title, summary) VALUES (1, 1, 'Saga', 'Space opera')`)
	e.exec(`INSERT INTO series (id, library_id, title, age_rating) VALUES (2, 1, 'Adult Tales', 'Adult')`)

	dir := t.TempDir()
	n := 0
	page := func(w int) mediatest.File {
		n++
		return mediatest.File{Name: fmt.Sprintf("p%d.png", n), Data: mediatest.PNG(w, w*2, color.Black)}
	}
	cbz := mediatest.Write(t, dir, "saga1.cbz", mediatest.Zip(page(400), page(20), page(30)))
	cbz2 := mediatest.Write(t, dir, "saga2.cbz", mediatest.Zip(page(10)))
	epub := mediatest.Write(t, dir, "x.epub", []byte("0123456789"))
	adult := mediatest.Write(t, dir, "adult.epub", []byte("secret"))
	novel := mediatest.Write(t, dir, "novel.epub", []byte("novel"))
	ins := func(id int, series any, lib int, path, format, title string, number any, pages any, cover int) {
		e.exec(`INSERT INTO books (id, series_id, library_id, path, format, title, number, page_count, size_bytes, has_cover, language, publisher, year, summary)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, 'en', 'Image', 2012, 'A summary')`, id, series, lib, path, format, title, number, pages, cover)
	}
	ins(1, 1, 1, cbz, "cbz", "Saga Volume 1", 1, 3, 1)
	ins(2, 1, 1, cbz2, "cbz", "Saga Volume 2", 2, 1, 0)
	ins(3, nil, 1, epub, "epub", "Lonely Epub", nil, nil, 0)
	ins(4, 2, 1, adult, "epub", "Hidden Adult Book", nil, nil, 0)
	ins(5, nil, 2, novel, "epub", "Dune", nil, nil, 0)
	e.exec(`INSERT INTO authors (id, name) VALUES (1, 'Brian K. Vaughan'), (2, 'Fiona Staples')`)
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (1, 1, 'writer'), (1, 2, 'artist'), (2, 1, 'writer')`)
	if err := os.MkdirAll(filepath.Dir(library.BookCoverPath(data, 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(library.BookCoverPath(data, 1), []byte("JPEGDATA"), 0o644); err != nil {
		t.Fatal(err)
	}

	opds := newOPDSAPI(conn, newReaderAPI(conn, data), data)
	r := chi.NewRouter()
	r.Route("/opds", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				u := e.users[req.Header.Get("X-Test-User")]
				if u == nil {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				next.ServeHTTP(w, req.WithContext(withUser(req.Context(), u, nil)))
			})
		})
		opds.routes(r)
	})
	e.h = r
	return e
}

func (e *opdsEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *opdsEnv) get(user, path string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("X-Test-User", user)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *opdsEnv) must(user, path string, want int) *httptest.ResponseRecorder {
	e.t.Helper()
	rec := e.get(user, path)
	if rec.Code != want {
		e.t.Fatalf("GET %s as %s = %d, want %d: %.200s", path, user, rec.Code, want, rec.Body)
	}
	return rec
}

// ---- Atom helpers ----

type xLink struct {
	Rel          string `xml:"rel,attr"`
	Href         string `xml:"href,attr"`
	Type         string `xml:"type,attr"`
	Title        string `xml:"title,attr"`
	Count        string `xml:"http://vaemendis.net/opds-pse/1.0 count,attr"`
	LastRead     string `xml:"http://vaemendis.net/opds-pse/1.0 lastRead,attr"`
	LastReadDate string `xml:"http://vaemendis.net/opds-pse/1.0 lastReadDate,attr"`
}

type xEntry struct {
	ID       string   `xml:"id"`
	Title    string   `xml:"title"`
	Updated  string   `xml:"updated"`
	Authors  []string `xml:"author>name"`
	Language string   `xml:"http://purl.org/dc/terms/ language"`
	Issued   string   `xml:"http://purl.org/dc/terms/ issued"`
	Summary  string   `xml:"summary"`
	Content  string   `xml:"content"`
	Links    []xLink  `xml:"link"`
}

type xFeed struct {
	ID      string   `xml:"id"`
	Title   string   `xml:"title"`
	Total   string   `xml:"http://a9.com/-/spec/opensearch/1.1/ totalResults"`
	Links   []xLink  `xml:"link"`
	Entries []xEntry `xml:"entry"`
}

func (f xFeed) link(rel string) *xLink {
	for i := range f.Links {
		if f.Links[i].Rel == rel {
			return &f.Links[i]
		}
	}
	return nil
}

func (e xEntry) link(rel string) *xLink {
	for i := range e.Links {
		if e.Links[i].Rel == rel {
			return &e.Links[i]
		}
	}
	return nil
}

func (f xFeed) titles() []string {
	var out []string
	for _, e := range f.Entries {
		out = append(out, e.Title)
	}
	return out
}

func (e *opdsEnv) atom(user, path string) xFeed {
	e.t.Helper()
	rec := e.must(user, path, 200)
	var f xFeed
	if err := xml.Unmarshal(rec.Body.Bytes(), &f); err != nil {
		e.t.Fatalf("%s: invalid XML: %v\n%s", path, err, rec.Body)
	}
	return f
}

func hasTitle(f xFeed, title string) bool {
	for _, t := range f.titles() {
		if t == title {
			return true
		}
	}
	return false
}

func TestOPDSRedirect(t *testing.T) {
	e := newOPDSEnv(t)
	for _, p := range []string{"/opds", "/opds/"} {
		rec := e.get("reader", p)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/opds/v1.2/catalog" {
			t.Errorf("%s: %d %q", p, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestOPDSCatalogV1(t *testing.T) {
	e := newOPDSEnv(t)
	rec := e.must("reader", "/opds/v1.2/catalog", 200)
	if ct := rec.Header().Get("Content-Type"); ct != "application/atom+xml;profile=opds-catalog;kind=navigation; charset=utf-8" {
		t.Errorf("content type %q", ct)
	}
	f := e.atom("reader", "/opds/v1.2/catalog")
	if got := strings.Join(f.titles(), ","); got != "Continue reading,Recently added,Libraries" {
		t.Errorf("entries: %s", got)
	}
	var searches []string
	for _, l := range f.Links {
		if l.Rel == "search" {
			searches = append(searches, l.Type+" "+l.Href)
		}
	}
	if len(searches) != 2 || !strings.Contains(searches[0], "application/opensearchdescription+xml /opds/v1.2/search.xml") ||
		!strings.Contains(searches[1], "/opds/v1.2/search?q={searchTerms}") {
		t.Errorf("search links: %v", searches)
	}

	os := e.must("reader", "/opds/v1.2/search.xml", 200)
	if ct := os.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/opensearchdescription+xml") ||
		!strings.Contains(os.Body.String(), "{searchTerms}") {
		t.Errorf("opensearch: %q %s", ct, os.Body)
	}
	if rec := e.get("nobody", "/opds/v1.2/catalog"); rec.Code != 401 {
		t.Errorf("unauthenticated: %d", rec.Code)
	}
}

func TestOPDSLibrariesVisibility(t *testing.T) {
	e := newOPDSEnv(t)
	if got := e.atom("reader", "/opds/v1.2/libraries").titles(); strings.Join(got, ",") != "Comics" {
		t.Errorf("reader libraries: %v", got)
	}
	if got := e.atom("admin", "/opds/v1.2/libraries").titles(); strings.Join(got, ",") != "Comics,Novels" {
		t.Errorf("admin libraries: %v", got)
	}
	e.must("reader", "/opds/v1.2/libraries/2", 404)
	e.must("reader", "/opds/v1.2/libraries/2/standalone", 404)
	e.must("reader", "/opds/v1.2/libraries/99", 404)
	e.must("reader", "/opds/v1.2/libraries/abc", 404)
	e.must("admin", "/opds/v2/libraries/2", 200)

	// Library 1: the series the reader may see (Adult Tales is visible to a reader without age limit), plus
	// an entry for the book outside any series.
	f := e.atom("reader", "/opds/v1.2/libraries/1")
	if got := strings.Join(f.titles(), ","); got != "Books without series,Adult Tales,Saga" {
		t.Errorf("library 1: %s", got)
	}
	// The age-limited kid does not see the adult series.
	f = e.atom("kid", "/opds/v1.2/libraries/1")
	if got := strings.Join(f.titles(), ","); got != "Books without series,Saga" {
		t.Errorf("kid library 1: %s", got)
	}
	sa := e.atom("reader", "/opds/v1.2/libraries/1/standalone")
	if got := strings.Join(sa.titles(), ","); got != "Lonely Epub" {
		t.Errorf("standalone: %s", got)
	}
}

func TestOPDSAgeLimit(t *testing.T) {
	e := newOPDSEnv(t)
	e.must("kid", "/opds/v1.2/series/2", 404)
	e.must("kid", "/opds/v1.2/books/4/file", 404)
	e.must("kid", "/opds/v1.2/books/4/cover", 404)
	e.must("kid", "/opds/v1.2/books/4/pages/0", 404)
	e.must("kid", "/opds/v2/series/2", 404)
	e.must("reader", "/opds/v1.2/series/2", 200)
	if f := e.atom("kid", "/opds/v1.2/recent"); hasTitle(f, "Hidden Adult Book") {
		t.Errorf("recent shows hidden book: %v", f.titles())
	}
	if f := e.atom("kid", "/opds/v1.2/search?q=adult"); len(f.Entries) != 0 {
		t.Errorf("search shows hidden content: %v", f.titles())
	}
	if f := e.atom("reader", "/opds/v1.2/search?q=adult"); !hasTitle(f, "Adult Tales") || !hasTitle(f, "Hidden Adult Book") {
		t.Errorf("search without limit: %v", f.titles())
	}
	// A reader without library 2 neither sees nor downloads its books.
	e.must("reader", "/opds/v1.2/books/5/file", 404)
	if f := e.atom("reader", "/opds/v1.2/recent"); hasTitle(f, "Dune") {
		t.Errorf("recent shows book of another library: %v", f.titles())
	}
	if f := e.atom("admin", "/opds/v1.2/recent"); !hasTitle(f, "Dune") {
		t.Errorf("admin recent: %v", f.titles())
	}
}

func TestOPDSLibraryPagination(t *testing.T) {
	e := newOPDSEnv(t)
	for i := 0; i < 120; i++ {
		e.exec(`INSERT INTO series (library_id, title) VALUES (2, ?)`, fmt.Sprintf("S%03d", i))
		// Series without books are not listed.
		e.exec(`INSERT INTO books (library_id, series_id, path, format, title, size_bytes)
			SELECT 2, id, ?, 'epub', title, 1 FROM series WHERE title = ?`, fmt.Sprintf("/s/%d.epub", i), fmt.Sprintf("S%03d", i))
	}
	f := e.atom("admin", "/opds/v1.2/libraries/2")
	if len(f.Entries) != 51 || f.Entries[0].Title != "Books without series" || f.Entries[1].Title != "S000" {
		t.Fatalf("page 1: %d entries, %v", len(f.Entries), f.titles()[:2])
	}
	if f.Total != "120" {
		t.Errorf("total %q", f.Total)
	}
	if n := f.link("next"); n == nil || n.Href != "/opds/v1.2/libraries/2?page=2" || f.link("previous") != nil {
		t.Errorf("page 1 links: %+v", f.Links)
	}
	if f.link("first").Href != "/opds/v1.2/libraries/2" || f.link("last").Href != "/opds/v1.2/libraries/2?page=3" {
		t.Errorf("first/last: %+v", f.Links)
	}
	f = e.atom("admin", "/opds/v1.2/libraries/2?page=3")
	if len(f.Entries) != 20 || f.Entries[0].Title != "S100" || f.link("next") != nil || f.link("previous").Href != "/opds/v1.2/libraries/2?page=2" {
		t.Errorf("page 3: %d entries, links %+v", len(f.Entries), f.Links)
	}
	for _, bad := range []string{"0", "-1", "x", "99999999999"} {
		e.must("admin", "/opds/v1.2/libraries/2?page="+bad, 400)
	}
	// OPDS 2 pagination metadata
	var j struct {
		Metadata   struct{ NumberOfItems, ItemsPerPage, CurrentPage int }
		Links      []struct{ Rel, Href string }
		Navigation []struct{ Title, Href string }
	}
	rec := e.must("admin", "/opds/v2/libraries/2?page=2", 200)
	if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil {
		t.Fatal(err)
	}
	if j.Metadata.NumberOfItems != 120 || j.Metadata.ItemsPerPage != 50 || j.Metadata.CurrentPage != 2 || len(j.Navigation) != 50 {
		t.Errorf("v2 meta: %+v (%d items)", j.Metadata, len(j.Navigation))
	}
	rels := map[string]string{}
	for _, l := range j.Links {
		rels[l.Rel] = l.Href
	}
	if rels["next"] != "/opds/v2/libraries/2?page=3" || rels["previous"] != "/opds/v2/libraries/2" || rels["last"] != "/opds/v2/libraries/2?page=3" {
		t.Errorf("v2 links: %v", rels)
	}
}

func TestOPDSSeriesAndPSE(t *testing.T) {
	e := newOPDSEnv(t)
	e.exec(`INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at) VALUES (2, 1, '2', 0.5, 0, '2024-05-06 07:08:09')`)
	rec := e.must("reader", "/opds/v1.2/series/1", 200)
	if ct := rec.Header().Get("Content-Type"); ct != "application/atom+xml;profile=opds-catalog;kind=acquisition; charset=utf-8" {
		t.Errorf("content type %q", ct)
	}
	f := e.atom("reader", "/opds/v1.2/series/1")
	if got := strings.Join(f.titles(), ","); got != "Saga Volume 1,Saga Volume 2" {
		t.Fatalf("series entries: %s", got)
	}
	b := f.Entries[0]
	if b.ID != "urn:tsundoku:book:1" || strings.Join(b.Authors, ",") != "Brian K. Vaughan,Fiona Staples" ||
		b.Language != "en" || b.Issued != "2012" || b.Summary != "A summary" {
		t.Errorf("entry: %+v", b)
	}
	if l := b.link("http://opds-spec.org/acquisition"); l == nil || l.Href != "/opds/v1.2/books/1/file" || l.Type != "application/vnd.comicbook+zip" {
		t.Errorf("acquisition link: %+v", l)
	}
	if l := b.link("http://opds-spec.org/image"); l == nil || l.Href != "/opds/v1.2/books/1/cover" {
		t.Errorf("image link: %+v", l)
	}
	if b.link("http://opds-spec.org/image/thumbnail") == nil {
		t.Error("thumbnail link missing")
	}
	pse := b.link("http://vaemendis.net/opds-pse/stream")
	if pse == nil || pse.Count != "3" || pse.LastRead != "2" || pse.LastReadDate != "2024-05-06T07:08:09Z" ||
		pse.Href != "/opds/v1.2/books/1/pages/{pageNumber}?maxWidth={maxWidth}" || pse.Type != "image/jpeg" {
		t.Errorf("pse link: %+v", pse)
	}
	b2 := f.Entries[1]
	if p := b2.link("http://vaemendis.net/opds-pse/stream"); p == nil || p.Count != "1" || p.LastRead != "" {
		t.Errorf("pse link of book 2: %+v", p)
	}
	if b2.link("http://opds-spec.org/image") != nil {
		t.Error("book without cover must not link an image")
	}

	// EPUB: no streaming.
	sa := e.atom("reader", "/opds/v1.2/libraries/1/standalone")
	if sa.Entries[0].link("http://vaemendis.net/opds-pse/stream") != nil ||
		sa.Entries[0].link("http://opds-spec.org/acquisition").Type != "application/epub+zip" {
		t.Errorf("epub entry: %+v", sa.Entries[0].Links)
	}

	// Series in OPDS 2 with PSE properties and belongsTo.
	var j struct {
		Publications []struct {
			Metadata struct {
				Title      string
				Identifier string
				Author     []struct{ Name string }
				BelongsTo  struct {
					Series []struct {
						Name     string
						Position float64
					}
				}
			}
			Links []struct {
				Rel        string
				Href, Type string
				Templated  bool
				Properties map[string]any
			}
			Images []struct{ Href string }
		}
	}
	rec = e.must("reader", "/opds/v2/series/1", 200)
	if rec.Header().Get("Content-Type") != "application/opds+json" {
		t.Errorf("v2 content type %q", rec.Header().Get("Content-Type"))
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil {
		t.Fatal(err)
	}
	if len(j.Publications) != 2 {
		t.Fatalf("publications: %s", rec.Body)
	}
	p := j.Publications[0]
	if p.Metadata.Title != "Saga Volume 1" || p.Metadata.Identifier != "urn:tsundoku:book:1" || len(p.Metadata.Author) != 2 ||
		p.Metadata.BelongsTo.Series[0].Name != "Saga" || p.Metadata.BelongsTo.Series[0].Position != 1 || len(p.Images) != 2 {
		t.Errorf("publication: %+v", p)
	}
	if p.Links[0].Rel != "http://opds-spec.org/acquisition" || p.Links[0].Type != "application/vnd.comicbook+zip" ||
		p.Links[0].Href != "/opds/v2/books/1/file" {
		t.Errorf("v2 acquisition: %+v", p.Links[0])
	}
	if l := p.Links[1]; l.Rel != "http://vaemendis.net/opds-pse/stream" || !l.Templated || l.Properties["numberOfItems"] != float64(3) ||
		l.Properties["lastRead"] != float64(2) {
		t.Errorf("v2 stream link: %+v", l)
	}
}

func TestOPDSContinueAndRecent(t *testing.T) {
	e := newOPDSEnv(t)
	e.exec(`INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at) VALUES
		(2, 1, '2', 0.5, 0, '2024-05-06 07:08:09'), (2, 3, 'epubcfi(/6)', 0.9, 0, '2024-06-01 00:00:00'),
		(2, 2, '1', 1, 1, '2024-07-01 00:00:00'), (1, 5, 'x', 0.1, 0, '2024-07-01 00:00:00')`)
	if got := strings.Join(e.atom("reader", "/opds/v1.2/continue").titles(), ","); got != "Lonely Epub,Saga Volume 1" {
		t.Errorf("continue: %s", got)
	}
	if got := e.atom("kid", "/opds/v1.2/continue").titles(); len(got) != 0 {
		t.Errorf("kid continue: %v", got)
	}
	e.exec(`UPDATE books SET created_at = '2020-01-01 00:00:00'`)
	e.exec(`UPDATE books SET created_at = '2024-01-01 00:00:00' WHERE id = 3`)
	if got := e.atom("reader", "/opds/v1.2/recent").titles(); got[0] != "Lonely Epub" || len(got) != 4 {
		t.Errorf("recent: %v", got)
	}
	// OPDS 2 catalog: navigation plus groups with publications.
	var j struct {
		Links []struct {
			Rel, Href, Type string
			Templated       bool
		}
		Navigation []struct{ Title, Href string }
		Groups     []struct {
			Metadata     struct{ Title string }
			Publications []struct{ Metadata struct{ Title string } }
		}
	}
	rec := e.must("reader", "/opds/v2/catalog", 200)
	if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil {
		t.Fatal(err)
	}
	var search bool
	for _, l := range j.Links {
		if l.Rel == "search" && l.Href == "/opds/v2/search{?query}" && l.Templated && l.Type == "application/opds+json" {
			search = true
		}
	}
	if !search || len(j.Navigation) != 3 || len(j.Groups) != 2 || j.Groups[0].Metadata.Title != "Continue reading" ||
		len(j.Groups[0].Publications) != 2 || j.Groups[1].Publications[0].Metadata.Title != "Lonely Epub" {
		t.Errorf("v2 catalog: %s", rec.Body)
	}
}

func TestOPDSSearch(t *testing.T) {
	e := newOPDSEnv(t)
	f := e.atom("reader", "/opds/v1.2/search?q=saga")
	if got := strings.Join(f.titles(), ","); got != "Saga,Saga Volume 1,Saga Volume 2" {
		t.Errorf("q=saga: %s", got)
	}
	if got := strings.Join(e.atom("reader", "/opds/v1.2/search?q=VOLUME+2").titles(), ","); got != "Saga Volume 2" {
		t.Errorf("q=volume 2: %s", got)
	}
	// word order and prefix come from the full text index
	if got := strings.Join(e.atom("reader", "/opds/v1.2/search?q=2+vol").titles(), ","); got != "Saga Volume 2" {
		t.Errorf("q=2 vol: %s", got)
	}
	if got := strings.Join(e.atom("reader", "/opds/v1.2/search?q=staples").titles(), ","); got != "Saga Volume 1" {
		t.Errorf("author search: %s", got)
	}
	// LIKE wildcards and FTS syntax are inert
	for _, q := range []string{"%25", "_", `%22`, "saga+OR+*", "NEAR(", `"`} {
		rec := e.get("reader", "/opds/v1.2/search?q="+q)
		if rec.Code != 200 {
			t.Errorf("q=%s: %d %s", q, rec.Code, rec.Body)
		}
	}
	if f := e.atom("reader", "/opds/v1.2/search?q=%25"); len(f.Entries) != 0 {
		t.Errorf("wildcard matched: %v", f.titles())
	}
	if f := e.atom("reader", "/opds/v1.2/search"); len(f.Entries) != 0 {
		t.Errorf("empty search: %v", f.titles())
	}
	if f := e.atom("reader", "/opds/v1.2/search?q=dune"); len(f.Entries) != 0 {
		t.Errorf("search leaks other library: %v", f.titles())
	}
	if f := e.atom("admin", "/opds/v1.2/search?q=dune"); !hasTitle(f, "Dune") {
		t.Errorf("admin search: %v", f.titles())
	}
	// paging links keep the search term
	if l := f.link("self"); l == nil || l.Href != "/opds/v1.2/search?q=saga" {
		t.Errorf("self link: %+v", l)
	}

	var j struct {
		Navigation   []struct{ Title string }
		Publications []struct{ Metadata struct{ Title string } }
	}
	rec := e.must("reader", "/opds/v2/search?query=saga", 200)
	if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil {
		t.Fatal(err)
	}
	if len(j.Navigation) != 1 || j.Navigation[0].Title != "Saga" || len(j.Publications) != 2 {
		t.Errorf("v2 search: %s", rec.Body)
	}
}

func TestOPDSDownload(t *testing.T) {
	e := newOPDSEnv(t)
	rec := e.must("reader", "/opds/v1.2/books/3/file", 200)
	if rec.Body.String() != "0123456789" || rec.Header().Get("Content-Type") != "application/epub+zip" {
		t.Errorf("file: %q %v", rec.Body, rec.Header())
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, `filename="Lonely Epub.epub"`) || !strings.Contains(cd, "filename*=UTF-8''Lonely%20Epub.epub") {
		t.Errorf("disposition %q", cd)
	}
	rec = e.get("reader", "/opds/v1.2/books/3/file", "Range", "bytes=2-4")
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "234" {
		t.Errorf("range: %d %q", rec.Code, rec.Body)
	}
	if ct := e.must("reader", "/opds/v2/books/1/file", 200).Header().Get("Content-Type"); ct != "application/vnd.comicbook+zip" {
		t.Errorf("cbz type %q", ct)
	}
	e.must("kid", "/opds/v1.2/books/99/file", 404)
	e.must("reader", "/opds/v1.2/books/x/file", 400)

	// file names
	got := contentDisposition(downloadName(`Ä/ö: "q"?`, "epub"))
	if !strings.Contains(got, `filename="_ - _ - 'q'_.epub"`) || !strings.Contains(got, "filename*=UTF-8''%C3%84%20%E2%88%95%20") {
		t.Errorf("name: %q", got)
	}
	if got := downloadName("CON", "epub"); got != "CON_.epub" {
		t.Errorf("name %q", got)
	}
	if got := downloadName("../..", "pdf"); got != "∕.pdf" {
		t.Errorf("name %q", got)
	}
}

func TestOPDSCovers(t *testing.T) {
	e := newOPDSEnv(t)
	for _, p := range []string{"/opds/v1.2/books/1/cover", "/opds/v1.2/books/1/thumbnail", "/opds/v2/books/1/cover", "/opds/v1.2/series/1/cover"} {
		rec := e.must("reader", p, 200)
		if rec.Body.String() != "JPEGDATA" || rec.Header().Get("Content-Type") != "image/jpeg" {
			t.Errorf("%s: %q %v", p, rec.Body, rec.Header())
		}
	}
	e.must("reader", "/opds/v1.2/books/2/cover", 404)
	e.must("reader", "/opds/v1.2/books/5/cover", 404)
	e.must("kid", "/opds/v1.2/series/2/cover", 404)
}

func TestOPDSPages(t *testing.T) {
	e := newOPDSEnv(t)
	// Page 0 is the first page (400 px wide PNG).
	rec := e.must("reader", "/opds/v1.2/books/1/pages/0", 200)
	cfg, format, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || format != "png" || cfg.Width != 400 {
		t.Errorf("page 0: %v %q %+v", err, format, cfg)
	}
	// Scaled down.
	rec = e.must("reader", "/opds/v1.2/books/1/pages/0?maxWidth=100", 200)
	cfg, format, err = image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || format != "jpeg" || cfg.Width != 100 || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("scaled: %v %q %+v %v", err, format, cfg, rec.Header())
	}
	etag := rec.Header().Get("ETag")
	if etag == "" || !strings.Contains(etag, "w100") {
		t.Errorf("etag %q", etag)
	}
	if again := e.get("reader", "/opds/v1.2/books/1/pages/0?maxWidth=100", "If-None-Match", etag); again.Code != http.StatusNotModified {
		t.Errorf("revalidation: %d", again.Code)
	}
	// Smaller than maxWidth: passed through unchanged.
	rec = e.must("reader", "/opds/v1.2/books/1/pages/1?maxWidth=100", 200)
	if _, format, _ := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes())); format != "png" {
		t.Errorf("small page converted: %q", format)
	}
	e.must("reader", "/opds/v1.2/books/1/pages/3", 404)
	e.must("reader", "/opds/v1.2/books/1/pages/-1", 404)
	e.must("reader", "/opds/v1.2/books/1/pages/x", 404)
	e.must("reader", "/opds/v1.2/books/1/pages/0?maxWidth=abc", 400)
	e.must("reader", "/opds/v1.2/books/5/pages/0", 404)

	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM read_progress`).Scan(&n); err != nil || n != 0 {
		t.Errorf("fetching pages wrote progress: %d %v", n, err)
	}
}

func TestContentDispositionLookalikeFallbacks(t *testing.T) {
	for in, want := range map[string]string{
		"a*b": "a_b", "a:b": "a -b", "a<b>c": "a_b_c", "a?b": "a_b", "a|b": "a-b", `a"b`: "a'b",
		"a/b": "a - b", `a\b`: "a-b", "AC/DC": "AC - DC",
		// Names made by older versions.
		"a／b": "a-b", "a：b": "a -b", "a＊b": "a_b", "a｜b": "a-b", "a＂b": "a'b", "a＼b": "a-b",
	} {
		got := contentDisposition(downloadName(in, "epub"))
		if !strings.HasPrefix(got, `attachment; filename="`+want+`.epub"`) {
			t.Errorf("%q: %s, want fallback %q", in, got, want)
		}
	}
}
