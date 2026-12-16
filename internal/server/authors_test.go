package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

type authorsResponse struct {
	Total int `json:"total"`
	Items []struct {
		ID          int64    `json:"id"`
		Name        string   `json:"name"`
		SortName    string   `json:"sort_name"`
		Born        *string  `json:"born"`
		Roles       []string `json:"roles"`
		SeriesCount int      `json:"series_count"`
		BookCount   int      `json:"book_count"`
		Covers      []struct {
			Title      string `json:"title"`
			CoverURL   string `json:"cover_url"`
			CoverColor string `json:"cover_color"`
		} `json:"covers"`
	} `json:"items"`
}

func (e *searchEnv) get(user, path string, out any) int {
	e.t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code == 200 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			e.t.Fatal(err)
		}
	}
	return rec.Code
}

func (r authorsResponse) names() []string {
	var out []string
	for _, a := range r.Items {
		out = append(out, a.Name)
	}
	return out
}

func sameList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The authors of a library: counted, with roles and covers, sorted by sort name without case and accents, hidden
// where the user sees none of their works.
func TestLibraryAuthors(t *testing.T) {
	e := newSearchEnv(t)
	e.exec(`INSERT INTO authors (id, name, sort_name, born) VALUES (3, 'Ärztin Zora', NULL, '1948-05-01'), (4, 'eiichiro oda', 'Oda, Eiichiro', NULL), (5, 'Adult Writer', NULL, NULL)`)
	// Funke (1) owns series 1 (2 volumes, has_cover on one). Zora is writer of series 1 as well and has two standalone volumes.
	e.exec(`UPDATE books SET has_cover = 1, cover_color = '#445566' WHERE id = 1`)
	e.exec(`INSERT INTO series_authors (series_id, author_id, role) VALUES (1, 3, 'writer'), (1, 4, 'artist')`)
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (3, 3, 'writer')`)
	// An adult series with its own author: hidden from the kid, visible to the reader.
	e.exec(`INSERT INTO books (id, series_id, library_id, path, format, title, number, size_bytes) VALUES (6, 2, 1, '/lib/adult1', 'epub', 'Adult 1', 1, 1)`)
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (6, 5, 'author')`)

	var out authorsResponse
	if code := e.get("admin", "/libraries/1/authors", &out); code != 200 {
		t.Fatalf("status %d", code)
	}
	// Sort names: Funke, Cornelia / Oda, Eiichiro / Writer, Adult ("Adult Writer" derived) / Zora, Ärztin.
	want := []string{"Cornelia Funke", "eiichiro oda", "Adult Writer", "Ärztin Zora"}
	if got := out.names(); !sameList(got, want) {
		t.Fatalf("authors %v, want %v (%+v)", got, want, out.Items)
	}
	by := map[string]int{}
	for i, a := range out.Items {
		by[a.Name] = i
	}
	f := out.Items[by["Cornelia Funke"]]
	if f.SeriesCount != 1 || f.BookCount != 2 || len(f.Roles) != 1 || f.Roles[0] != "author" || f.SortName != "Funke, Cornelia" {
		t.Errorf("Funke: %+v", f)
	}
	if len(f.Covers) != 1 || f.Covers[0].Title != "Drachenreiter" || !strings.HasPrefix(f.Covers[0].CoverURL, "/api/v1/books/1/cover?v=") || f.Covers[0].CoverColor != "#445566" {
		t.Errorf("Funke covers: %+v", f.Covers)
	}
	z := out.Items[by["Ärztin Zora"]]
	// One series (2 volumes, credited as writer through the series and one volume) plus one standalone volume.
	if z.SeriesCount != 1 || z.BookCount != 3 || len(z.Roles) != 1 || z.Roles[0] != "writer" || z.Born == nil || *z.Born != "1948-05-01" || len(z.Covers) != 2 {
		t.Errorf("Zora: %+v", z)
	}
	if o := out.Items[by["eiichiro oda"]]; len(o.Roles) != 1 || o.Roles[0] != "artist" || o.SeriesCount != 1 {
		t.Errorf("Oda: %+v", o)
	}

	// Herbert's volume is in library 2 only.
	var other authorsResponse
	e.get("admin", "/libraries/2/authors", &other)
	if got := other.names(); !sameList(got, []string{"Frank Herbert"}) || other.Items[0].BookCount != 1 || other.Items[0].SeriesCount != 0 {
		t.Errorf("library 2: %+v", other.Items)
	}

	// The kid (age limit) does not see the author of the adult series; the reader does.
	var kid, reader authorsResponse
	e.get("kid", "/libraries/1/authors", &kid)
	for _, n := range kid.names() {
		if n == "Adult Writer" {
			t.Errorf("kid sees the adult author: %v", kid.names())
		}
	}
	e.get("reader", "/libraries/1/authors", &reader)
	if len(reader.Items) != 4 {
		t.Errorf("reader: %v", reader.names())
	}
	if code := e.get("reader", "/libraries/2/authors", &other); code != 404 {
		t.Errorf("library 2 for reader = %d", code)
	}
	if code := e.get("", "/libraries/1/authors", &other); code != 401 {
		t.Errorf("no session = %d", code)
	}
}

// At most three covers, the first works by title.
func TestLibraryAuthorsCoverLimit(t *testing.T) {
	e := newSearchEnv(t)
	for i := 0; i < 5; i++ {
		e.exec(`INSERT INTO books (id, library_id, path, format, title, size_bytes, has_cover) VALUES (?, 1, ?, 'epub', ?, 1, 1)`, 100+i, "/lib/x"+string(rune('a'+i)), "Title "+string(rune('a'+i)))
		e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (?, 2, 'author')`, 100+i)
	}
	var out authorsResponse
	e.get("admin", "/libraries/1/authors", &out)
	for _, a := range out.Items {
		if a.Name == "Frank Herbert" {
			if len(a.Covers) != 3 || a.Covers[0].Title != "Title a" || a.BookCount != 5 {
				t.Errorf("%+v", a)
			}
			return
		}
	}
	t.Fatal("Herbert missing")
}

type authorResponse struct {
	Author struct {
		ID        int64    `json:"id"`
		Name      string   `json:"name"`
		Biography *string  `json:"biography"`
		Roles     []string `json:"roles"`
	} `json:"author"`
	Libraries []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"libraries"`
	itemsResponse
}

// The author page lists works from every library the user may see, as shelf items, and 404s if there are none.
func TestGetAuthor(t *testing.T) {
	e := newSearchEnv(t)
	e.exec(`UPDATE authors SET biography = 'Wrote dragons.' WHERE id = 1`)
	// Funke also has a standalone volume in the novels library, and a second one the reader may not see.
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (4, 1, 'author')`)
	e.exec(`INSERT INTO read_progress (user_id, book_id, locator, percent) VALUES (1, 4, 'x', 0.5)`)

	var out authorResponse
	if code := e.get("admin", "/authors/1", &out); code != 200 {
		t.Fatalf("status %d", code)
	}
	if out.Author.Name != "Cornelia Funke" || out.Author.Biography == nil || len(out.Libraries) != 2 || out.Total != 2 {
		t.Fatalf("%+v", out)
	}
	if got := out.itemsResponse.names(out.itemsResponse); !sameList(got, []string{"s:Drachenreiter", "b:Dune"}) {
		t.Errorf("items %v", got)
	}
	for _, it := range out.Items {
		if it.Book != nil && (it.Book.Progress == nil || it.Book.Progress.Percent != 0.5) {
			t.Errorf("progress missing: %+v", it.Book)
		}
	}

	// The reader only has the manga library: one item, one library.
	var reader authorResponse
	e.get("reader", "/authors/1", &reader)
	if reader.Total != 1 || len(reader.Libraries) != 1 || reader.Libraries[0].ID != 1 {
		t.Errorf("reader: %+v", reader)
	}
	// Herbert's only work is in the novels library: not there for the reader, so no author page.
	if code := e.get("reader", "/authors/2", &reader); code != 404 {
		t.Errorf("Herbert for reader = %d", code)
	}
	if code := e.get("admin", "/authors/99", &reader); code != 404 {
		t.Errorf("unknown author = %d", code)
	}
	if code := e.get("", "/authors/1", &reader); code != 401 {
		t.Errorf("no session = %d", code)
	}

	// Age limit: the author of an adult series is gone for the kid.
	e.exec(`INSERT INTO authors (id, name) VALUES (7, 'Adult Writer')`)
	e.exec(`UPDATE series SET author_id = 7 WHERE id = 2`)
	if code := e.get("kid", "/authors/7", &reader); code != 404 {
		t.Errorf("adult author for kid = %d", code)
	}
	if code := e.get("reader", "/authors/7", &reader); code != 200 {
		t.Errorf("adult author for reader = %d", code)
	}
}

// The authors of all libraries: each author once with summed counts, filtered by kind, cut down to the libraries and
// age limits of the user.
func TestAllAuthors(t *testing.T) {
	e := newSearchEnv(t)
	// Herbert (2) has one volume in the novels (4); add one in the manga library and one in a third, comic library.
	e.exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (3, 'Comics', '/lib/c', 'comic')`)
	e.exec(`INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES (7, 1, '/lib/h1', 'epub', 'Aaa Herbert', 1), (8, 3, '/lib/h2', 'epub', 'Zzz Herbert', 1)`)
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (7, 2, 'writer'), (8, 2, 'artist')`)
	// An adult series with its own author in the manga library.
	e.exec(`INSERT INTO authors (id, name) VALUES (5, 'Adult Writer')`)
	e.exec(`INSERT INTO books (id, series_id, library_id, path, format, title, number, size_bytes) VALUES (6, 2, 1, '/lib/adult1', 'epub', 'Adult 1', 1, 1)`)
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (6, 5, 'author')`)
	// The reader sees the manga and the novels, not the comics.
	e.exec(`INSERT INTO user_libraries (user_id, library_id) VALUES (2, 2), (3, 2)`)

	find := func(out authorsResponse, name string) int {
		for i, a := range out.Items {
			if a.Name == name {
				return i
			}
		}
		return -1
	}

	var all authorsResponse
	if code := e.get("admin", "/authors", &all); code != 200 {
		t.Fatalf("status %d", code)
	}
	if got := all.names(); len(got) != 3 || all.Total != 3 {
		t.Fatalf("admin authors %v", got)
	}
	h := all.Items[find(all, "Frank Herbert")]
	if h.BookCount != 3 || h.SeriesCount != 0 || len(h.Roles) != 3 || h.Roles[0] != "author" || h.Roles[1] != "writer" || h.Roles[2] != "artist" {
		t.Errorf("Herbert summed over three libraries: %+v", h)
	}
	if len(h.Covers) != 3 || h.Covers[0].Title != "Aaa Herbert" || h.Covers[2].Title != "Zzz Herbert" {
		t.Errorf("Herbert covers: %+v", h.Covers)
	}
	for _, a := range all.Items {
		n := 0
		for _, b := range all.Items {
			if a.ID == b.ID {
				n++
			}
		}
		if n != 1 {
			t.Errorf("author %d listed %d times", a.ID, n)
		}
	}

	// Kind filter.
	var books, manga authorsResponse
	e.get("admin", "/authors?kind=book", &books)
	if got := books.names(); !sameList(got, []string{"Frank Herbert"}) || books.Items[0].BookCount != 1 {
		t.Errorf("kind=book: %+v", books.Items)
	}
	e.get("admin", "/authors?kind=manga", &manga)
	if i := find(manga, "Frank Herbert"); i < 0 || manga.Items[i].BookCount != 1 || find(manga, "Cornelia Funke") < 0 {
		t.Errorf("kind=manga: %+v", manga.Items)
	}
	if code := e.get("admin", "/authors?kind=bogus", &books); code != 400 {
		t.Errorf("bad kind = %d", code)
	}

	// The reader does not see the comic library: Herbert counts two volumes.
	var reader authorsResponse
	e.get("reader", "/authors", &reader)
	if i := find(reader, "Frank Herbert"); i < 0 || reader.Items[i].BookCount != 2 {
		t.Errorf("reader: %+v", reader.Items)
	}
	var comics authorsResponse
	e.get("reader", "/authors?kind=comic", &comics)
	if len(comics.Items) != 0 || comics.Total != 0 {
		t.Errorf("reader sees comic authors: %v", comics.names())
	}

	// The kid does not see the adult series' author.
	var kid authorsResponse
	e.get("kid", "/authors", &kid)
	if find(kid, "Adult Writer") >= 0 || find(kid, "Frank Herbert") < 0 {
		t.Errorf("kid: %v", kid.names())
	}
	if find(reader, "Adult Writer") < 0 {
		t.Errorf("reader misses the adult author: %v", reader.names())
	}
	if code := e.get("", "/authors", &kid); code != 401 {
		t.Errorf("no session = %d", code)
	}
}
