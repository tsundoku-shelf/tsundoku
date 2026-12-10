package server

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

type searchEnv struct {
	t     *testing.T
	db    *sql.DB
	h     http.Handler
	users map[string]*auth.User
	data  string // data directory of the API (covers, banners)
}

type searchResult struct {
	Series struct {
		Total int          `json:"total"`
		Items []seriesJSON `json:"items"`
	} `json:"series"`
	Books struct {
		Total int        `json:"total"`
		Items []bookJSON `json:"items"`
	} `json:"books"`
}

// newSearchEnv: users admin (1), reader (2, library 1 only), kid (3, library 1, age limit 10, unrated allowed).
// Library 1 "Manga" (manga): series 1 "Drachenreiter" (author Cornelia Funke, tag "fantasy"), volumes 1 "Band 1"
// (isbn 978-3-423-07101-1) and 2 "Band 2"; series 2 "Tränen der Nacht" (rated Adult); standalone book 3 "Tränenmeer".
// Library 2 "Novels" (book): standalone book 4 "Dune" by Frank Herbert, series 3 "Dune Chronicles" with volume 5.
func newSearchEnv(t *testing.T) *searchEnv {
	t.Helper()
	conn, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	e := &searchEnv{t: t, db: conn, users: map[string]*auth.User{}}
	age := 10
	e.users["admin"] = &auth.User{ID: 1, Username: "admin", Role: auth.RoleAdmin}
	e.users["reader"] = &auth.User{ID: 2, Username: "reader", Role: auth.RoleReader}
	e.users["kid"] = &auth.User{ID: 3, Username: "kid", Role: auth.RoleReader, MaxAgeRating: &age, AllowUnrated: true}
	for _, u := range e.users {
		e.exec(`INSERT INTO users (id, username, password_hash, role) VALUES (?, ?, 'x', ?)`, u.ID, u.Username, string(u.Role))
	}
	e.exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'Manga', '/lib/m', 'manga'), (2, 'Novels', '/lib/n', 'book')`)
	e.exec(`INSERT INTO user_libraries (user_id, library_id) VALUES (2, 1), (3, 1)`)
	e.exec(`INSERT INTO authors (id, name) VALUES (1, 'Cornelia Funke'), (2, 'Frank Herbert')`)
	e.exec(`INSERT INTO series (id, library_id, title, original_title, alt_titles, publisher, author_id) VALUES
		(1, 1, 'Drachenreiter', 'Dragon Rider', '["Der Drachenreiter"]', 'Dressler', 1)`)
	e.exec(`INSERT INTO series (id, library_id, title, age_rating) VALUES (2, 1, 'Tränen der Nacht', 'Adult')`)
	e.exec(`INSERT INTO series (id, library_id, title) VALUES (3, 2, 'Dune Chronicles')`)
	e.exec(`INSERT INTO series_tags (series_id, kind, value) VALUES (1, 'genre', 'Fantasy')`)
	ins := func(id int, series any, lib int, title string, number any, isbn any) {
		e.exec(`INSERT INTO books (id, series_id, library_id, path, format, title, number, size_bytes, isbn)
			VALUES (?, ?, ?, ?, 'epub', ?, ?, 1, ?)`, id, series, lib, "/lib/"+title, title, number, isbn)
	}
	ins(1, 1, 1, "Band 1", 1, "978-3-423-07101-1")
	ins(2, 1, 1, "Band 2", 2, nil)
	ins(3, nil, 1, "Tränenmeer", nil, nil)
	ins(4, nil, 2, "Dune", nil, nil)
	ins(5, 3, 2, "Book One", 1, nil)
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (4, 2, 'author')`)

	e.data = t.TempDir()
	api := &libraryAPI{db: conn, dataDir: e.data}
	r := chi.NewRouter()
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
	api.routes(r)
	e.h = r
	return e
}

func (e *searchEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *searchEnv) raw(user string, params url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/search?"+params.Encode(), nil)
	req.Header.Set("X-Test-User", user)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *searchEnv) search(user string, kv ...string) searchResult {
	e.t.Helper()
	p := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		p.Set(kv[i], kv[i+1])
	}
	rec := e.raw(user, p)
	if rec.Code != 200 {
		e.t.Fatalf("search %v = %d: %s", kv, rec.Code, rec.Body)
	}
	var res searchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		e.t.Fatal(err)
	}
	return res
}

func seriesTitles(r searchResult) []string {
	out := []string{}
	for _, s := range r.Series.Items {
		out = append(out, s.Title)
	}
	return out
}

func bookTitles(r searchResult) []string {
	out := []string{}
	for _, b := range r.Books.Items {
		out = append(out, b.Title)
	}
	return out
}

func wantTitles(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %q, want %q", what, got, want)
	}
	have := map[string]bool{}
	for _, g := range got {
		have[g] = true
	}
	for _, w := range want {
		if !have[w] {
			t.Fatalf("%s = %q, want %q", what, got, want)
		}
	}
}

func TestSearchPrefixAndOtherTitles(t *testing.T) {
	e := newSearchEnv(t)
	r := e.search("admin", "q", "dra")
	wantTitles(t, "series", seriesTitles(r), "Drachenreiter")
	if r.Series.Total != 1 {
		t.Errorf("total = %d", r.Series.Total)
	}
	// Original and alternative titles, tags and publisher.
	for _, q := range []string{"dragon rider", "Der Drachen", "fantasy", "dressler"} {
		wantTitles(t, q, seriesTitles(e.search("admin", "q", q)), "Drachenreiter")
	}
	// All words must match.
	wantTitles(t, "and", seriesTitles(e.search("admin", "q", "dragon nonsense")))
}

func TestSearchDiacritics(t *testing.T) {
	e := newSearchEnv(t)
	for _, q := range []string{"Tranen", "tränen", "TRANEN"} {
		r := e.search("admin", "q", q)
		wantTitles(t, q+" series", seriesTitles(r), "Tränen der Nacht")
		wantTitles(t, q+" books", bookTitles(r), "Tränenmeer")
	}
	if r := e.search("admin", "q", "Tranen"); len(r.Series.Items) != 1 || r.Series.Items[0].LibraryKind != "manga" {
		t.Errorf("search series library_kind: %+v", r.Series.Items)
	}
	wantTitles(t, "two words", seriesTitles(e.search("admin", "q", "TRANEN der")), "Tränen der Nacht")
	e.exec(`UPDATE series SET title = 'Tranen' WHERE id = 2`)
	wantTitles(t, "reverse", seriesTitles(e.search("admin", "q", "Tränen")), "Tranen")
}

func TestSearchAuthorAndSeriesVolumes(t *testing.T) {
	e := newSearchEnv(t)
	r := e.search("admin", "q", "herbert")
	wantTitles(t, "books by author", bookTitles(r), "Dune")
	wantTitles(t, "series by author", seriesTitles(r))
	// Series author (series.author_id) finds the series, not its untouched volumes.
	r = e.search("admin", "q", "funke")
	wantTitles(t, "series by author", seriesTitles(r), "Drachenreiter")
	// A series title finds its volumes among the books.
	r = e.search("admin", "q", "drachenreiter")
	wantTitles(t, "volumes", bookTitles(r), "Band 1", "Band 2")
	for _, b := range r.Books.Items {
		if b.SeriesID == nil || *b.SeriesID != 1 || b.SeriesTitle == nil || *b.SeriesTitle != "Drachenreiter" {
			t.Errorf("volume without series info: %+v", b)
		}
	}
	// Title weighs more than other fields: the series named "Dune Chronicles" and the book "Dune" rank first.
	r = e.search("admin", "q", "dune")
	if len(r.Books.Items) != 2 || r.Books.Items[0].Title != "Dune" {
		t.Errorf("books = %q", bookTitles(r))
	}
}

func TestSearchISBN(t *testing.T) {
	e := newSearchEnv(t)
	for _, q := range []string{"978-3-423-07101-1", "9783423071011", "978 3 423 07101 1"} {
		wantTitles(t, q, bookTitles(e.search("admin", "q", q)), "Band 1")
	}
	wantTitles(t, "other isbn", bookTitles(e.search("admin", "q", "978-3-423-99999-9")))
}

func TestSearchFilters(t *testing.T) {
	e := newSearchEnv(t)
	r := e.search("admin", "q", "dune")
	wantTitles(t, "all", seriesTitles(r), "Dune Chronicles")
	wantTitles(t, "library 1", seriesTitles(e.search("admin", "q", "dune", "library", "1")))
	wantTitles(t, "library 2", seriesTitles(e.search("admin", "q", "dune", "library", "2")), "Dune Chronicles")
	wantTitles(t, "kind manga", bookTitles(e.search("admin", "q", "dune", "kind", "manga")))
	wantTitles(t, "kind book", bookTitles(e.search("admin", "q", "dune", "kind", "book")), "Dune", "Book One")
	// Unknown library, bad parameters.
	for _, p := range []url.Values{
		{"q": {"dune"}, "library": {"99"}}, {"q": {"dune"}, "library": {"x"}}, {"q": {"dune"}, "kind": {"zine"}},
		{"q": {""}}, {"q": {"  "}}, {"q": {"-*"}}, {},
	} {
		code := e.raw("admin", p).Code
		if code != 404 && code != 400 {
			t.Errorf("%v = %d", p, code)
		}
	}
	if code := e.raw("admin", url.Values{"q": {"dune"}, "library": {"99"}}).Code; code != 404 {
		t.Errorf("unknown library = %d", code)
	}
	// Syntax characters are harmless.
	e.search("admin", "q", `"dune" OR (title:*`)
}

func TestSearchPaging(t *testing.T) {
	e := newSearchEnv(t)
	r := e.search("admin", "q", "band", "limit", "1")
	if r.Books.Total != 2 || len(r.Books.Items) != 1 {
		t.Fatalf("books = %+v", r.Books)
	}
	first := r.Books.Items[0].ID
	r = e.search("admin", "q", "band", "limit", "1", "offset", "1")
	if len(r.Books.Items) != 1 || r.Books.Items[0].ID == first {
		t.Errorf("page 2 repeats page 1: %+v", r.Books.Items)
	}
}

func TestSearchVisibility(t *testing.T) {
	e := newSearchEnv(t)
	// The reader has no access to library 2.
	r := e.search("reader", "q", "dune")
	if r.Series.Total != 0 || r.Books.Total != 0 || len(r.Series.Items)+len(r.Books.Items) != 0 {
		t.Errorf("reader sees library 2: %+v", r)
	}
	if code := e.raw("reader", url.Values{"q": {"dune"}, "library": {"2"}}).Code; code != 404 {
		t.Errorf("library 2 for reader = %d", code)
	}
	// The age limit hides the rated series; unrated content stays visible for the kid.
	wantTitles(t, "reader", seriesTitles(e.search("reader", "q", "tranen")), "Tränen der Nacht")
	wantTitles(t, "kid", seriesTitles(e.search("kid", "q", "tranen")))
	wantTitles(t, "kid books", bookTitles(e.search("kid", "q", "tranen")), "Tränenmeer")
	// An adult-rated series hides its volumes (rated by series) too.
	e.exec(`UPDATE books SET series_id = 2 WHERE id = 3`)
	wantTitles(t, "kid volume", bookTitles(e.search("kid", "q", "tranen")))
	if e.raw("nobody", url.Values{"q": {"dune"}}).Code != 401 {
		t.Error("anonymous search allowed")
	}
}

func TestSearchIndexStaysInSync(t *testing.T) {
	e := newSearchEnv(t)
	has := func(q string) searchResult { return e.search("admin", "q", q) }

	// Rename a series: old title gone, new title found, its volumes follow.
	e.exec(`UPDATE series SET title = 'Dragonheart' WHERE id = 1`)
	wantTitles(t, "old volumes", bookTitles(has("drachenreiter")))
	r := has("dragonheart")
	wantTitles(t, "new", seriesTitles(r), "Dragonheart")
	wantTitles(t, "new volumes", bookTitles(r), "Band 1", "Band 2")

	// Rename a book, change its ISBN.
	e.exec(`UPDATE books SET title = 'Vol Eins', isbn = '1234567890' WHERE id = 1`)
	wantTitles(t, "renamed book", bookTitles(has("eins")), "Vol Eins")
	wantTitles(t, "old isbn", bookTitles(has("9783423071011")))
	wantTitles(t, "new isbn", bookTitles(has("1234567890")), "Vol Eins")

	// Rename an author, add and drop credits.
	e.exec(`UPDATE authors SET name = 'Frank Albert' WHERE id = 2`)
	wantTitles(t, "old author", bookTitles(has("herbert")))
	wantTitles(t, "new author", bookTitles(has("albert")), "Dune")
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (2, 1, 'author')`)
	wantTitles(t, "added credit", bookTitles(has("funke")), "Band 2")
	e.exec(`DELETE FROM book_authors WHERE book_id = 2`)
	wantTitles(t, "removed credit", bookTitles(has("funke")))
	e.exec(`UPDATE authors SET name = 'Cornelia Fink' WHERE id = 1`)
	wantTitles(t, "series author renamed", seriesTitles(has("fink")), "Dragonheart")

	// Series metadata.
	e.exec(`UPDATE series SET alt_titles = '["Sky Rider"]' WHERE id = 1`)
	wantTitles(t, "alt", seriesTitles(has("sky")), "Dragonheart")
	wantTitles(t, "alt old", seriesTitles(has("Der Drachenreiter")))
	e.exec(`DELETE FROM series_tags WHERE series_id = 1`)
	wantTitles(t, "tag gone", seriesTitles(has("fantasy")))
	e.exec(`UPDATE series SET alt_titles = 'not json' WHERE id = 1`) // must not break writes

	// Deleting: a series leaves its volumes standalone; a book disappears.
	e.exec(`DELETE FROM series WHERE id = 1`)
	r = has("dragonheart")
	wantTitles(t, "deleted series", seriesTitles(r))
	wantTitles(t, "volumes of deleted series", bookTitles(r))
	wantTitles(t, "volume survives", bookTitles(has("band")), "Band 2")
	e.exec(`DELETE FROM books WHERE id = 2`)
	wantTitles(t, "deleted book", bookTitles(has("band")))
	// Library deletion cascades.
	e.exec(`DELETE FROM libraries WHERE id = 2`)
	r = has("dune")
	if r.Series.Total+r.Books.Total != 0 {
		t.Errorf("deleted library still found: %+v", r)
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM search_fts`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	// Left: series 2, books 1 and 3.
	if n != 3 {
		t.Errorf("index rows = %d, want 3", n)
	}
}

func TestSearchMatch(t *testing.T) {
	for in, want := range map[string]string{
		"":                      "",
		"  ":                    "",
		"-*":                    "",
		"Dra gon":               `"Dra"* "gon"*`,
		`a"b`:                   `"a"* "b"*`,
		"978-3-423-07101-1":     `extra : "9783423071011"`,
		"3-423-07101-X":         `extra : "342307101X"`,
		"12345":                 `"12345"*`,
		"Vol 1 2 3 4 5 6 7 8 9": `"Vol"* "1"* "2"* "3"* "4"* "5"* "6"* "7"*`,
	} {
		if got := searchMatch(in); got != want {
			t.Errorf("searchMatch(%q) = %q, want %q", in, got, want)
		}
	}
}
