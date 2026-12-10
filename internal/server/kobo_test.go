package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

const koboToken = "tok123"

// koboFixture is a database with an admin (id 1) and a reader (id 2, library 1 only), libraries 1 to
// 3, and a Kobo API behind a middleware that stands in for koboAuth.
type koboFixture struct {
	t    *testing.T
	api  *koboAPI
	h    http.Handler
	data string
	dir  string // book files

	mu   sync.Mutex
	user *auth.User
	dev  koboDevice
}

func newKoboFixture(t *testing.T) *koboFixture {
	t.Helper()
	data := t.TempDir()
	conn, err := db.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	f := &koboFixture{t: t, data: data, dir: t.TempDir()}
	f.api = newKoboAPI(conn, data, nil)
	f.api.DisableStoreProxy = true
	f.user = &auth.User{ID: 2, Role: auth.RoleReader}
	f.dev = koboDevice{ID: 7}
	r := chi.NewRouter()
	r.Route("/kobo/{token}", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				f.mu.Lock()
				u, d := f.user, f.dev
				f.mu.Unlock()
				if req.PathValue("token") != koboToken && chi.URLParam(req, "token") != koboToken {
					http.Error(w, "bad token", http.StatusUnauthorized)
					return
				}
				next.ServeHTTP(w, req.WithContext(withKoboDevice(withUser(req.Context(), u, nil), d)))
			})
		})
		f.api.routes(r)
	})
	f.h = r
	f.exec(`INSERT INTO users (id, username, password_hash, role) VALUES (1, 'admin', 'x', 'admin'), (2, 'reader', 'x', 'reader'), (3, 'other', 'x', 'reader')`)
	f.exec(`INSERT INTO app_passwords (id, user_id, kind, name, token_hash) VALUES (7, 2, 'kobo', 'test kobo', x'07'), (8, 2, 'kobo', 'restricted', x'08'), (9, 1, 'kobo', 'admin', x'09')`)
	f.exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'novels', '/n', 'book'), (2, 'private', '/p', 'book'), (3, 'more', '/m', 'book')`)
	f.exec(`INSERT INTO user_libraries (user_id, library_id) VALUES (2, 1), (2, 3), (3, 2)`)
	return f
}

func (f *koboFixture) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.api.db.Exec(q, args...); err != nil {
		f.t.Fatalf("%v: %s", err, q)
	}
}

// addBook inserts a book with a real EPUB file (or another format) and returns its id.
func (f *koboFixture) addBook(id int64, lib int, format, title string, opt mediatest.EPUBOptions) int64 {
	f.t.Helper()
	name := fmt.Sprintf("b%d.%s", id, format)
	opt.Title = title
	data := mediatest.EPUB(opt)
	if format != "epub" {
		data = []byte("not an epub")
	}
	p := mediatest.Write(f.t, f.dir, name, data)
	st, _ := os.Stat(p)
	f.exec(`INSERT INTO books (id, library_id, path, format, title, size_bytes, mtime) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, lib, p, format, title, st.Size(), st.ModTime().UnixNano())
	return id
}

func (f *koboFixture) do(method, path, body string, hdr ...string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(method, "/kobo/"+koboToken+path, strings.NewReader(body))
	req.Host = "tsundoku.example"
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

type syncResult struct {
	items []map[string]map[string]any
	token string
	more  bool
}

func (f *koboFixture) sync(token string) syncResult {
	f.t.Helper()
	var hdr []string
	if token != "" {
		hdr = []string{"x-kobo-synctoken", token}
	}
	rec := f.do("GET", "/v1/library/sync", "", hdr...)
	if rec.Code != 200 {
		f.t.Fatalf("sync: %d %s", rec.Code, rec.Body)
	}
	var res syncResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res.items); err != nil {
		f.t.Fatalf("%v: %s", err, rec.Body)
	}
	res.token = rec.Header().Get("x-kobo-synctoken")
	res.more = rec.Header().Get("x-kobo-sync") == "continue"
	return res
}

// kinds returns "Kind:title-or-id" per item for easy comparison.
func (r syncResult) ids(kind string) []string {
	var out []string
	for _, it := range r.items {
		if v, ok := it[kind]; ok {
			if e, ok := v["BookEntitlement"].(map[string]any); ok {
				out = append(out, e["Id"].(string))
			} else if rs, ok := v["ReadingState"].(map[string]any); ok {
				out = append(out, rs["EntitlementId"].(string))
			}
		}
	}
	return out
}

func TestKoboBookUUID(t *testing.T) {
	for _, id := range []int64{1, 2, 4711, 1 << 40} {
		u := koboBookUUID(id)
		if back, ok := koboBookID(u); !ok || back != id {
			t.Errorf("%d -> %s -> %d %v", id, u, back, ok)
		}
		if len(u) != 36 || u[14] != '5' {
			t.Errorf("not shaped like a UUID: %s", u)
		}
	}
	for _, bad := range []string{"", "x", koboBookUUID(5)[:35], "00000000-0000-5000-8000-000000000005", strings.ToUpper(koboBookUUID(5)) + "0"} {
		if _, ok := koboBookID(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, ok := koboBookID(strings.ToUpper(koboBookUUID(5))); !ok {
		t.Error("upper case rejected")
	}
}

func TestKoboInitialization(t *testing.T) {
	f := newKoboFixture(t)
	rec := f.do("GET", "/v1/initialization", "", "X-Forwarded-Proto", "https")
	if rec.Code != 200 || rec.Header().Get("x-kobo-apitoken") != "e30=" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	var out struct{ Resources map[string]any }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	base := "https://tsundoku.example/kobo/" + koboToken
	want := map[string]string{
		"library_sync":               base + "/v1/library/sync",
		"library_metadata":           base + "/v1/library/{Ids}/metadata",
		"reading_state":              base + "/v1/library/{Ids}/state",
		"image_host":                 "https://tsundoku.example",
		"image_url_template":         base + "/{ImageId}/{Width}/{Height}/false/image.jpg",
		"image_url_quality_template": base + "/{ImageId}/{Width}/{Height}/{Quality}/{IsGreyscale}/image.jpg",
		"device_auth":                "https://storeapi.kobo.com/v1/auth/device", // not ours
	}
	for k, v := range want {
		if out.Resources[k] != v {
			t.Errorf("%s = %v, want %s", k, out.Resources[k], v)
		}
	}
	if len(out.Resources) < 100 {
		t.Errorf("only %d resources", len(out.Resources))
	}

	// PublicURL wins over the request.
	f.api.publicURL, _ = url.Parse("https://books.example.org/tsundoku/")
	rec = f.do("GET", "/v1/initialization", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Resources["library_sync"] != "https://books.example.org/tsundoku/kobo/"+koboToken+"/v1/library/sync" ||
		out.Resources["image_host"] != "https://books.example.org/tsundoku" {
		t.Errorf("public url: %v %v", out.Resources["library_sync"], out.Resources["image_host"])
	}
}

func TestKoboSyncVisibility(t *testing.T) {
	f := newKoboFixture(t)
	f.addBook(1, 1, "epub", "One", mediatest.EPUBOptions{Authors: []string{"Ann"}, Series: "Saga", SeriesIndex: "2", Description: "About", Language: "eng"})
	f.addBook(2, 3, "epub", "Two", mediatest.EPUBOptions{})
	f.addBook(3, 2, "epub", "Hidden", mediatest.EPUBOptions{}) // library the reader may not see
	f.addBook(4, 1, "pdf", "A PDF", mediatest.EPUBOptions{})
	f.addBook(5, 1, "cbz", "A comic", mediatest.EPUBOptions{})
	f.exec(`INSERT INTO series (id, library_id, title) VALUES (1, 1, 'Saga')`)
	f.exec(`UPDATE books SET series_id = 1, number = 2, summary = 'About', language = 'eng', publisher = 'Pub', isbn = '978', year = 2020 WHERE id = 1`)
	f.exec(`INSERT INTO authors (id, name) VALUES (1, 'Ann')`)
	f.exec(`INSERT INTO book_authors (book_id, author_id) VALUES (1, 1)`)

	res := f.sync("")
	got := res.ids("NewEntitlement")
	if len(got) != 2 || got[0] != koboBookUUID(1) || got[1] != koboBookUUID(2) || len(res.items) != 2 || res.more {
		t.Fatalf("reader sync: %v (%d items)", got, len(res.items))
	}
	book := res.items[0]["NewEntitlement"]
	md := book["BookMetadata"].(map[string]any)
	if md["Title"] != "One" || md["Description"] != "About" || md["Language"] != "en" || md["CoverImageId"] != koboBookUUID(1) ||
		md["Isbn"] != "978" || md["PublicationDate"] != "2020-01-01T00:00:00Z" {
		t.Errorf("metadata: %v", md)
	}
	if c := md["Contributors"].([]any); len(c) != 1 || c[0] != "Ann" {
		t.Errorf("contributors: %v", md["Contributors"])
	}
	if s := md["Series"].(map[string]any); s["Name"] != "Saga" || s["Number"] != 2.0 || s["NumberFloat"] != 2.0 || s["Id"] == "" {
		t.Errorf("series: %v", s)
	}
	dl := md["DownloadUrls"].([]any)[0].(map[string]any)
	if dl["Format"] != "KEPUB" || dl["Platform"] != "Generic" ||
		dl["Url"] != "http://tsundoku.example/kobo/"+koboToken+"/download/"+koboBookUUID(1)+"/kepub" {
		t.Errorf("download url: %v", dl)
	}
	if book["BookEntitlement"].(map[string]any)["IsRemoved"] != false || book["ReadingState"] == nil {
		t.Errorf("entitlement: %v", book)
	}

	// A second sync with the token has nothing new.
	if again := f.sync(res.token); len(again.items) != 0 || again.more {
		t.Errorf("second sync: %v", again.items)
	}
	// metadata endpoint
	rec := f.do("GET", "/v1/library/"+koboBookUUID(1)+"/metadata", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"Title":"One"`) {
		t.Errorf("metadata: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", "/v1/library/"+koboBookUUID(3)+"/metadata", ""); rec.Code != 404 {
		t.Errorf("hidden book metadata: %d", rec.Code)
	}

	// Another device of the same user restricted to library 3 only gets that library's book.
	f.dev = koboDevice{ID: 8, Libraries: []int64{3}}
	if got := f.sync("").ids("NewEntitlement"); len(got) != 1 || got[0] != koboBookUUID(2) {
		t.Errorf("restricted device: %v", got)
	}
	// The admin sees everything that is an EPUB.
	f.user, f.dev = &auth.User{ID: 1, Role: auth.RoleAdmin}, koboDevice{ID: 9}
	if got := f.sync("").ids("NewEntitlement"); len(got) != 3 {
		t.Errorf("admin: %v", got)
	}
	// Unauthenticated: no device in the context.
	req := httptest.NewRequest("GET", "/v1/library/sync", nil)
	rec = httptest.NewRecorder()
	f.api.requireDevice(http.NotFoundHandler()).ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Errorf("no device: %d", rec.Code)
	}
}

func TestKoboSyncPagination(t *testing.T) {
	f := newKoboFixture(t)
	const n = koboSyncLimit + 30
	for i := int64(1); i <= n; i++ {
		f.exec(`INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES (?, 1, ?, 'epub', ?, 10)`,
			i, fmt.Sprintf("/x/%d.epub", i), fmt.Sprintf("Book %d", i))
	}
	first := f.sync("")
	if len(first.items) != koboSyncLimit || !first.more || first.token == "" {
		t.Fatalf("first page: %d items, more=%v", len(first.items), first.more)
	}
	second := f.sync(first.token)
	if len(second.items) != 30 || second.more {
		t.Fatalf("second page: %d items, more=%v", len(second.items), second.more)
	}
	seen := map[string]bool{}
	for _, id := range append(first.ids("NewEntitlement"), second.ids("NewEntitlement")...) {
		if seen[id] {
			t.Errorf("%s sent twice", id)
		}
		seen[id] = true
	}
	if len(seen) != n {
		t.Errorf("%d distinct books", len(seen))
	}
	if third := f.sync(second.token); len(third.items) != 0 {
		t.Errorf("third: %d", len(third.items))
	}
	// A device without a token starts over (reset device).
	if again := f.sync(""); len(again.items) != koboSyncLimit || !again.more {
		t.Errorf("after reset: %d", len(again.items))
	}
}

func TestKoboSyncRemovalsAndChanges(t *testing.T) {
	f := newKoboFixture(t)
	f.addBook(1, 1, "epub", "One", mediatest.EPUBOptions{})
	f.addBook(2, 3, "epub", "Two", mediatest.EPUBOptions{})
	f.addBook(3, 1, "epub", "Three", mediatest.EPUBOptions{})
	tok := f.sync("").token

	f.exec(`DELETE FROM user_libraries WHERE user_id = 2 AND library_id = 3`) // book 2 becomes invisible
	f.exec(`DELETE FROM books WHERE id = 3`)                                  // book 3 is gone
	f.exec(`UPDATE books SET title = 'One, revised', updated_at = '2031-01-01 00:00:00' WHERE id = 1`)
	res := f.sync(tok)
	removed := map[string]bool{}
	for _, it := range res.items {
		ce, ok := it["ChangedEntitlement"]
		if !ok {
			t.Fatalf("unexpected item %v", it)
		}
		e := ce["BookEntitlement"].(map[string]any)
		removed[e["Id"].(string)] = e["IsRemoved"].(bool)
		if md, ok := ce["BookMetadata"].(map[string]any); ok && md["Title"] != "One, revised" {
			t.Errorf("changed title: %v", md["Title"])
		}
	}
	if len(removed) != 3 || removed[koboBookUUID(1)] || !removed[koboBookUUID(2)] || !removed[koboBookUUID(3)] {
		t.Errorf("entitlements: %v", removed)
	}
	if again := f.sync(res.token); len(again.items) != 0 {
		t.Errorf("removals repeated: %v", again.items)
	}
	// Access comes back: the book is new again.
	f.exec(`INSERT INTO user_libraries (user_id, library_id) VALUES (2, 3)`)
	if got := f.sync(res.token).ids("NewEntitlement"); len(got) != 1 || got[0] != koboBookUUID(2) {
		t.Errorf("restored: %v", got)
	}
}

func TestKoboReadingState(t *testing.T) {
	f := newKoboFixture(t)
	f.addBook(1, 1, "epub", "One", mediatest.EPUBOptions{})
	f.addBook(2, 1, "epub", "Two", mediatest.EPUBOptions{})
	tok := f.sync("").token
	uuid := koboBookUUID(1)

	put := `{"ReadingStates":[{"CurrentBookmark":{"ProgressPercent":42.5,"ContentSourceProgressPercent":10,
		"Location":{"Value":"kobo.12.1","Type":"KoboSpan","Source":"OEBPS/text.xhtml"}},
		"StatusInfo":{"Status":"Reading"},"Statistics":{"SpentReadingMinutes":3,"RemainingTimeMinutes":60}}]}`
	rec := f.do("PUT", "/v1/library/"+uuid+"/state", put)
	if rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	var res struct {
		RequestResult string
		UpdateResults []map[string]any
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	ur := res.UpdateResults[0]
	if res.RequestResult != "Success" || ur["EntitlementId"] != uuid || ur["LastModified"] == nil ||
		ur["CurrentBookmarkResult"].(map[string]any)["Result"] != "Success" ||
		ur["StatusInfoResult"].(map[string]any)["Result"] != "Success" || ur["StatisticsResult"] == nil {
		t.Errorf("update results: %s", rec.Body)
	}
	var loc string
	var pct float64
	var done bool
	if err := f.api.db.QueryRow(`SELECT locator, percent, completed FROM read_progress WHERE user_id = 2 AND book_id = 1`).Scan(&loc, &pct, &done); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(loc, "kobo:") || pct != 0.425 || done {
		t.Errorf("stored: %q %v %v", loc, pct, done)
	}

	// GET gives the same location back.
	rec = f.do("GET", "/v1/library/"+uuid+"/state", "")
	var st []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	bm := st[0]["CurrentBookmark"].(map[string]any)
	l := bm["Location"].(map[string]any)
	if bm["ProgressPercent"] != 42.5 || bm["ContentSourceProgressPercent"] != 10.0 || l["Value"] != "kobo.12.1" || l["Source"] != "OEBPS/text.xhtml" ||
		st[0]["StatusInfo"].(map[string]any)["Status"] != "Reading" {
		t.Errorf("state: %s", rec.Body)
	}

	// The device's own update comes back once in the sync (then the cursor is past it).
	res2 := f.sync(tok)
	if got := res2.ids("ChangedReadingState"); len(got) != 1 || got[0] != uuid {
		t.Fatalf("sync after put: %v", res2.items)
	}
	if again := f.sync(res2.token); len(again.items) != 0 {
		t.Errorf("repeated: %v", again.items)
	}

	// Progress made in the web reader (a CFI): the device gets the percentage but no location.
	f.exec(`INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at)
		VALUES (2, 2, 'epubcfi(/6/4!/4/2)', 0.8, 0, '2031-06-01 10:00:00')`)
	res3 := f.sync(res2.token)
	got := res3.ids("ChangedReadingState")
	if len(got) != 1 || got[0] != koboBookUUID(2) {
		t.Fatalf("web progress: %v", res3.items)
	}
	rs := res3.items[0]["ChangedReadingState"]["ReadingState"].(map[string]any)
	bm = rs["CurrentBookmark"].(map[string]any)
	if bm["ProgressPercent"] != 80.0 || bm["Location"] != nil || rs["StatusInfo"].(map[string]any)["Status"] != "Reading" ||
		rs["LastModified"] != "2031-06-01T10:00:00Z" {
		t.Errorf("web state: %v", rs)
	}
	// A device update without a location replaces the stale CFI.
	f.do("PUT", "/v1/library/"+koboBookUUID(2)+"/state", `{"ReadingStates":[{"CurrentBookmark":{"ProgressPercent":90}}]}`)
	f.api.db.QueryRow(`SELECT locator, percent FROM read_progress WHERE book_id = 2`).Scan(&loc, &pct)
	if loc != "kobo:{}" || pct != 0.9 {
		t.Errorf("after device update: %q %v", loc, pct)
	}

	// Finishing, then marking unread.
	f.do("PUT", "/v1/library/"+uuid+"/state", `{"ReadingStates":[{"StatusInfo":{"Status":"Finished"}}]}`)
	f.api.db.QueryRow(`SELECT percent, completed FROM read_progress WHERE book_id = 1`).Scan(&pct, &done)
	if pct != 1 || !done {
		t.Errorf("finished: %v %v", pct, done)
	}
	f.do("PUT", "/v1/library/"+uuid+"/state", `{"ReadingStates":[{"CurrentBookmark":{"ProgressPercent":0},"StatusInfo":{"Status":"ReadyToRead"}}]}`)
	var n int
	f.api.db.QueryRow(`SELECT COUNT(*) FROM read_progress WHERE book_id = 1`).Scan(&n)
	if n != 0 {
		t.Errorf("unread keeps %d rows", n)
	}

	// Errors and access.
	if rec := f.do("PUT", "/v1/library/"+uuid+"/state", `{}`); rec.Code != 400 {
		t.Errorf("malformed: %d", rec.Code)
	}
	f.addBook(3, 2, "epub", "Hidden", mediatest.EPUBOptions{})
	if rec := f.do("PUT", "/v1/library/"+koboBookUUID(3)+"/state", put); rec.Code != 404 {
		t.Errorf("hidden: %d", rec.Code)
	}
	f.api.db.QueryRow(`SELECT COUNT(*) FROM read_progress WHERE book_id = 3`).Scan(&n)
	if n != 0 {
		t.Error("progress stored for a hidden book")
	}
}

func TestKoboDownloadKepub(t *testing.T) {
	f := newKoboFixture(t)
	f.addBook(1, 1, "epub", "One", mediatest.EPUBOptions{})
	f.addBook(3, 2, "epub", "Hidden", mediatest.EPUBOptions{})
	kepub := mediatest.Write(t, f.dir, "k.kepub.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Already"}))
	f.exec(`INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES (4, 1, ?, 'epub', 'Already', 10)`, kepub)

	path := "/download/" + koboBookUUID(1) + "/kepub"
	rec := f.do("GET", path, "")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/epub+zip" {
		t.Fatalf("download: %d %v", rec.Code, rec.Header())
	}
	body := rec.Body.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	kobo := false
	for _, zf := range zr.File {
		r, _ := zf.Open()
		var b bytes.Buffer
		b.ReadFrom(r)
		r.Close()
		if bytes.Contains(b.Bytes(), []byte("koboSpan")) {
			kobo = true
		}
	}
	if !kobo {
		t.Error("converted book has no koboSpan")
	}
	if rec.Header().Get("Content-Length") != fmt.Sprint(len(body)) {
		t.Errorf("content length %q for %d bytes", rec.Header().Get("Content-Length"), len(body))
	}

	// Cached: one file, not rewritten by a second request.
	cached, _ := filepath.Glob(filepath.Join(f.data, "cache", "kepub", "*.kepub.epub"))
	if len(cached) != 1 {
		t.Fatalf("cache: %v", cached)
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(cached[0], old, old)
	before, _ := os.ReadFile(cached[0])
	f.do("GET", path, "")
	after, _ := os.ReadFile(cached[0])
	if !bytes.Equal(before, after) {
		t.Error("cache entry rewritten")
	}

	// Range.
	rec = f.do("GET", path, "", "Range", "bytes=0-3")
	if rec.Code != http.StatusPartialContent || !bytes.Equal(rec.Body.Bytes(), body[:4]) ||
		!strings.HasPrefix(rec.Header().Get("Content-Range"), fmt.Sprintf("bytes 0-3/%d", len(body))) {
		t.Errorf("range: %d %v", rec.Code, rec.Header())
	}

	// A book that already is a Kobo EPUB is served as it is, and nothing gets cached for it.
	rec = f.do("GET", "/download/"+koboBookUUID(4)+"/kepub", "")
	orig, _ := os.ReadFile(kepub)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), orig) {
		t.Errorf("kepub as is: %d", rec.Code)
	}
	// Changing the source file leaves only the new version in the cache.
	os.WriteFile(filepath.Join(f.dir, "b1.epub"), mediatest.EPUB(mediatest.EPUBOptions{Title: "One v2", Description: "more text"}), 0o644)
	if rec := f.do("GET", path, ""); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	if cached, _ = filepath.Glob(filepath.Join(f.data, "cache", "kepub", "*.kepub.epub")); len(cached) != 1 {
		t.Errorf("stale entries: %v", cached)
	}

	// Access and unknown IDs.
	for _, u := range []string{koboBookUUID(3), koboBookUUID(99), "nonsense"} {
		if rec := f.do("GET", "/download/"+u+"/kepub", ""); rec.Code != 404 {
			t.Errorf("%s: %d", u, rec.Code)
		}
	}
}

func TestKepubCacheSharesConversion(t *testing.T) {
	f := newKoboFixture(t)
	f.addBook(1, 1, "epub", "One", mediatest.EPUBOptions{})
	var p string
	f.api.db.QueryRow(`SELECT path FROM books WHERE id = 1`).Scan(&p)
	st, _ := os.Stat(p)
	var wg sync.WaitGroup
	paths := make([]string, 8)
	for i := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			paths[i], _ = f.api.cache.get(t.Context(), 1, p, st)
		}()
	}
	wg.Wait()
	for _, q := range paths {
		if q == "" || q != paths[0] {
			t.Fatalf("paths: %v", paths)
		}
	}
	// Over the cap, the least recently used entries go.
	f.api.cache.max = 1
	f.addBook(2, 1, "epub", "Two", mediatest.EPUBOptions{})
	f.api.db.QueryRow(`SELECT path FROM books WHERE id = 2`).Scan(&p)
	st, _ = os.Stat(p)
	if _, err := f.api.cache.get(t.Context(), 2, p, st); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(f.api.cache.dir, "*.kepub.epub")); len(left) != 1 || !strings.Contains(left[0], "/2-") {
		t.Errorf("after trim: %v", left)
	}
}

func TestKoboCover(t *testing.T) {
	f := newKoboFixture(t)
	f.addBook(1, 1, "epub", "One", mediatest.EPUBOptions{})
	f.addBook(3, 2, "epub", "Hidden", mediatest.EPUBOptions{})
	png := mediatest.PNG(600, 900, color.RGBA{200, 10, 10, 255})
	for _, id := range []int64{1, 3} {
		jpg, err := media.ThumbnailAt(png, 600)
		if err != nil {
			t.Fatal(err)
		}
		if err := media.WriteFileAtomic(library.BookCoverPath(f.data, id), jpg); err != nil {
			t.Fatal(err)
		}
	}
	dims := func(rec *httptest.ResponseRecorder) (int, int) {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("not an image: %d %v", rec.Code, err)
		}
		return cfg.Width, cfg.Height
	}
	u := koboBookUUID(1)
	rec := f.do("GET", "/"+u+"/300/300/false/image.jpg", "")
	if w, h := dims(rec); rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" || w != 200 || h != 300 {
		t.Errorf("fit 300x300: %d %dx%d", rec.Code, w, h)
	}
	rec = f.do("GET", "/"+u+"/1000/1000/80/false/image.jpg", "")
	if w, h := dims(rec); w != 600 || h != 900 {
		t.Errorf("not enlarged: %dx%d", w, h)
	}
	if rec := f.do("GET", "/"+koboBookUUID(3)+"/100/100/false/image.jpg", ""); rec.Code != 404 {
		t.Errorf("hidden cover: %d", rec.Code)
	}
	if rec := f.do("GET", "/"+u+"/x/100/false/image.jpg", ""); rec.Code != 404 {
		t.Errorf("bad size: %d", rec.Code)
	}
	// A store book's cover comes from the store's image host, if allowed.
	foreign := "11111111-2222-4333-8444-555555555555"
	if rec := f.do("GET", "/"+foreign+"/100/100/false/image.jpg", ""); rec.Code != 404 {
		t.Errorf("proxy off: %d", rec.Code)
	}
	f.api.DisableStoreProxy = false
	rec = f.do("GET", "/"+foreign+"/100/200/false/image.jpg", "")
	if rec.Code != http.StatusTemporaryRedirect || rec.Header().Get("Location") != "https://cdn.kobo.com/book-images/"+foreign+"/100/200/false/image.jpg" {
		t.Errorf("redirect: %d %v", rec.Code, rec.Header())
	}
}

func TestKoboStoreProxy(t *testing.T) {
	f := newKoboFixture(t)
	var mu sync.Mutex
	var seen []*http.Request
	var bodies []string
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := new(bytes.Buffer)
		b.ReadFrom(r.Body)
		mu.Lock()
		seen = append(seen, r)
		bodies = append(bodies, b.String())
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/initialization":
			w.Write([]byte(`{"Resources":{"library_sync":"https://storeapi.kobo.com/v1/library/sync","custom":"x"}}`))
		case "/v1/library/sync":
			w.Header().Set("x-kobo-synctoken", "store.token.1")
			w.Header().Set("x-kobo-sync", "continue")
			w.Write([]byte(`[{"NewTag":{"Tag":{"Id":"t"}}}]`))
		case "/v1/user/profile":
			w.Header().Set("X-Custom", "yes")
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"profile":true}`))
		default:
			http.Error(w, "nope", http.StatusUnauthorized)
		}
	}))
	defer store.Close()
	f.api.DisableStoreProxy = false
	f.api.storeURL = store.URL
	f.api.httpClient = store.Client()

	// Initialization merges the store's list with our URLs.
	rec := f.do("GET", "/v1/initialization", "")
	if !strings.Contains(rec.Body.String(), `"custom":"x"`) || !strings.Contains(rec.Body.String(), "/kobo/"+koboToken+"/v1/library/sync") {
		t.Errorf("init: %s", rec.Body)
	}
	// Other calls are forwarded without our token, cookies or the path prefix.
	rec = f.do("POST", "/v1/user/profile?x=1", `{"a":1}`, "Cookie", "tsundoku_session=secret", "Authorization", "Bearer kobo-own", "X-Kobo-DeviceId", "dev")
	if rec.Code != http.StatusAccepted || rec.Header().Get("X-Custom") != "yes" || rec.Body.String() != `{"profile":true}` {
		t.Errorf("proxied: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	mu.Lock()
	last := seen[len(seen)-1]
	lastBody := bodies[len(bodies)-1]
	mu.Unlock()
	if last.Method != "POST" || last.URL.RawQuery != "x=1" || lastBody != `{"a":1}` || last.Header.Get("Cookie") != "" ||
		last.Header.Get("Authorization") != "Bearer kobo-own" || last.Header.Get("X-Kobo-Deviceid") != "dev" {
		t.Errorf("forwarded: %v %q", last.Header, lastBody)
	}
	for _, r := range seen {
		if strings.Contains(r.URL.String(), koboToken) {
			t.Errorf("token leaked: %s", r.URL)
		}
	}
	// A store error becomes the stub the device accepts.
	rec = f.do("GET", "/v1/user/wishlist", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "{}" {
		t.Errorf("store error: %d %s", rec.Code, rec.Body)
	}
	// Routes that overlap with ours (a path like /v1/library/{uuid}) still reach the fallback.
	for _, c := range [][2]string{{"POST", "/v1/library/tags"}, {"GET", "/v1/library/tags"}, {"POST", "/v1/library/abc/preview"}} {
		if rec := f.do(c[0], c[1], `{}`); rec.Code != 200 {
			t.Errorf("%s %s: %d", c[0], c[1], rec.Code)
		}
	}
	rec = f.do("GET", "/v1/analytics/gettests", "", "X-Kobo-userkey", "uk")
	if !strings.Contains(rec.Body.String(), `"TestKey":"uk"`) {
		t.Errorf("gettests: %s", rec.Body)
	}
	// Auth falls back to generated tokens.
	rec = f.do("POST", "/v1/auth/device", `{"UserKey":"uk"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"AccessToken"`) || !strings.Contains(rec.Body.String(), `"UserKey":"uk"`) {
		t.Errorf("auth: %d %s", rec.Code, rec.Body)
	}

	// Sync appends the store's results and carries its token through.
	f.addBook(1, 1, "epub", "One", mediatest.EPUBOptions{})
	res := f.sync("")
	if len(res.items) != 2 || res.items[1]["NewTag"] == nil || !res.more {
		t.Errorf("sync with store: %v more=%v", res.items, res.more)
	}
	tok, _ := parseKoboSyncToken(res.token)
	if tok.Store != "store.token.1" {
		t.Errorf("store token: %+v", tok)
	}

	// Store down: everything still answers.
	store.Close()
	if rec := f.do("GET", "/v1/user/profile", ""); rec.Code != 200 {
		t.Errorf("store down: %d", rec.Code)
	}
	if res := f.sync(res.token); res.more {
		t.Errorf("sync with store down: %v", res.items)
	}
	// Proxy off: nothing leaves.
	f.api.DisableStoreProxy = true
	n := len(seen)
	f.do("GET", "/v1/user/profile", "")
	if len(seen) != n {
		t.Error("request sent although proxying is off")
	}
}
