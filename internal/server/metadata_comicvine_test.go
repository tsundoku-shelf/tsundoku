package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/comicvine"
)

// comicVineStub serves the ComicVine fixtures of the provider package.
func comicVineStub(t *testing.T) *httptest.Server {
	t.Helper()
	var base string
	read := func(name string) []byte {
		b, err := os.ReadFile("../metadata/providers/comicvine/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		// Covers are not served here; an address that is refused at once keeps the test quick.
		return []byte(strings.NewReplacer("https://comicvine.gamespot.com/a/", "http://"+base+"/a/", "https://cv/", "http://"+base+"/").Replace(string(b)))
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/search/" && q.Get("resources") == "volume":
			w.Write(read("search_volume.json"))
		case r.URL.Path == "/search/" && q.Get("resources") == "issue":
			w.Write(read("search_issue.json"))
		case r.URL.Path == "/issue/4000-300001/":
			w.Write(read("issue.json"))
		case r.URL.Path == "/volume/4050-18057/":
			w.Write(read("volume.json"))
		case r.URL.Path == "/issues/":
			w.Write(read("issues_page1.json"))
		case strings.Contains(r.URL.Path, "img_broken"):
			w.WriteHeader(http.StatusForbidden)
		case strings.HasPrefix(r.URL.Path, "/a/") || strings.HasSuffix(r.URL.Path, ".jpg"):
			http.NotFound(w, r)
		default:
			t.Logf("unexpected %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	base = strings.TrimPrefix(s.URL, "http://")
	return s
}

// registerComicVine adds ComicVine, talking to the stub, and switches it on.
func registerComicVine(t *testing.T, ts *testServer, admin *client) {
	t.Helper()
	stub := comicVineStub(t)
	ts.meta.Registry.Register(metadata.Factory{Info: comicvine.Info(), New: func(env metadata.Env) (metadata.Provider, error) {
		return comicvine.New(metadatatest.Client("comicvine"), env.Credentials, stub.URL), nil
	}})
	admin.mustDo("PUT", "/api/v1/metadata/providers/comicvine", `{"enabled":true,"credentials":"key"}`, http.StatusOK)
}

// Taking a ComicVine match for a series of a managed manga library fills the empty fields (and the
// matching volumes), keeps what the files said, and the result can be edited afterwards.
func TestComicVineMatchOnMangaSeries(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	registerComicVine(t, ts, admin)
	for _, q := range []string{
		`UPDATE books SET number = 1 WHERE id = 1`,
		`UPDATE libraries SET mode = 'managed', writeback = 1 WHERE id = 1`,
	} {
		if _, err := ts.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := librarian.mustDo("GET", "/api/v1/series/1/metadata/search?provider=comicvine&q=Saga", "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"external_id":"18057"`) {
		t.Fatalf("%s", rec.Body)
	}
	librarian.mustDo("POST", "/api/v1/series/1/metadata/match", `{"provider":"comicvine","action":"set","external_id":"18057"}`, http.StatusOK)
	runJobs(t, ts)
	e := decodeEntry(t, librarian.mustDo("GET", "/api/v1/series/1/metadata", "", http.StatusOK))
	if e.Values["publisher"] != "Image" || e.Origins["publisher"] != "comicvine" || e.Values["year"] != float64(2012) ||
		e.Values["total_volumes"] != float64(66) || e.Origins["title"] != "file" || e.Values["title"] != "Berserk" {
		t.Fatalf("%+v", e)
	}
	b := decodeEntry(t, librarian.mustDo("GET", "/api/v1/books/1/metadata", "", http.StatusOK))
	if b.Values["release_date"] != "2012-03-14" || b.Origins["release_date"] != "comicvine" {
		t.Fatalf("%+v", b)
	}

	// Saving afterwards works, and the edit is not taken back by the provider.
	e = decodeEntry(t, librarian.mustDo("PATCH", "/api/v1/series/1/metadata", `{"publisher":"Carlsen","language":"de"}`, http.StatusOK))
	if e.Values["publisher"] != "Carlsen" || e.Origins["publisher"] != "manual" || e.Values["language"] != "de" {
		t.Fatalf("%+v", e)
	}
	librarian.mustDo("POST", "/api/v1/series/1/metadata/refresh", "", http.StatusAccepted)
	runJobs(t, ts)
	e = decodeEntry(t, librarian.mustDo("GET", "/api/v1/series/1/metadata", "", http.StatusOK))
	if e.Values["publisher"] != "Carlsen" || e.Origins["publisher"] != "manual" {
		t.Fatalf("%+v", e)
	}
}

func TestComicVineMatchOnMangaBook(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	registerComicVine(t, ts, admin)
	rec := librarian.mustDo("GET", "/api/v1/books/1/metadata/search?provider=comicvine&q=Saga", "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"external_id":"300001"`) {
		t.Fatalf("%s", rec.Body)
	}
	librarian.mustDo("POST", "/api/v1/books/1/metadata/match", `{"provider":"comicvine","action":"set","external_id":"300001"}`, http.StatusOK)
	runJobs(t, ts)
	b := decodeEntry(t, librarian.mustDo("GET", "/api/v1/books/1/metadata", "", http.StatusOK))
	if b.Values["release_date"] != "2012-03-14" || b.Origins["summary"] != "comicvine" || b.Values["summary"] != "Alana and Marko run." {
		t.Fatalf("%+v", b)
	}
	// The credits come with roles the edit form must be able to send back unchanged.
	authors, _ := json.Marshal(b.Values["authors"])
	librarian.mustDo("PATCH", "/api/v1/books/1/metadata", `{"authors":`+string(authors)+`,"title":"Saga 1"}`, http.StatusOK)
}

// Files carry roles the edit form does not list (ComicInfo "cover", EPUB "illustrator", MARC codes). Editing
// the people of such a volume must not fail on them.
func TestMetadataEditKeepsRolesOfFiles(t *testing.T) {
	ts, _, librarian, _, _ := metadataFixture(t)
	for _, role := range []string{"cover", "illustrator", "narrator", "pbl"} {
		if _, err := ts.db.Exec(`INSERT INTO authors (name) VALUES (?)`, "P "+role); err != nil {
			t.Fatal(err)
		}
		if _, err := ts.db.Exec(`INSERT INTO book_authors (book_id, author_id, role) SELECT 1, id, ? FROM authors WHERE name = ?`, role, "P "+role); err != nil {
			t.Fatal(err)
		}
	}
	e := decodeEntry(t, librarian.mustDo("GET", "/api/v1/books/1/metadata", "", http.StatusOK))
	authors, _ := json.Marshal(e.Values["authors"])
	body := `{"authors":` + strings.Replace(string(authors), `{"name":"P cover","role":"cover"}`, `{"name":"P cover","role":"cover"},{"name":"New","role":"Writer"}`, 1) + `}`
	e = decodeEntry(t, librarian.mustDo("PATCH", "/api/v1/books/1/metadata", body, http.StatusOK))
	got, _ := json.Marshal(e.Values["authors"])
	for _, want := range []string{`"P cover","role":"cover_artist"`, `"P illustrator","role":"illustrator"`, `"P narrator","role":"narrator"`,
		`"P pbl","role":"pbl"`, `"New","role":"writer"`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	librarian.mustDo("PATCH", "/api/v1/books/1/metadata", `{"authors":[{"name":"X","role":"not a role!"}]}`, http.StatusBadRequest)
}

// A cover the provider refuses (ComicVine's img_broken.png answers 403) is "no cover": 404, not 500.
func TestCandidateCoverRefusedByProviderIs404(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	registerComicVine(t, ts, admin)
	ts.meta.AllowPrivateHosts = true
	stub := comicVineStub(t)
	u := stub.URL + "/a/img_broken.png"
	sig := ts.box.Sign(candidateCoverSigContext, "series", "1", "comicvine", u)
	librarian.mustDo("GET", "/api/v1/series/1/metadata/candidate-cover?provider=comicvine&url="+url.QueryEscape(u)+"&sig="+url.QueryEscape(sig), "", http.StatusNotFound)
}

// candidate-cover is no open image fetcher: without the signature the server issued, nothing is fetched.
func TestCandidateCoverNeedsSignature(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	registerComicVine(t, ts, admin)
	ts.meta.AllowPrivateHosts = true
	stub := comicVineStub(t)
	u := stub.URL + "/a/img_broken.png"
	base := "/api/v1/series/1/metadata/candidate-cover?provider=comicvine&url=" + url.QueryEscape(u)
	sig := url.QueryEscape(ts.box.Sign(candidateCoverSigContext, "series", "1", "comicvine", u))
	librarian.mustDo("GET", base, "", http.StatusForbidden)
	librarian.mustDo("GET", base+"&sig=00", "", http.StatusForbidden)
	librarian.mustDo("GET", base+"&sig="+sig+"0", "", http.StatusForbidden)
	// Bound to the entry and the provider.
	librarian.mustDo("GET", strings.Replace(base, "series/1", "books/1", 1)+"&sig="+sig, "", http.StatusForbidden)
	librarian.mustDo("GET", strings.Replace(base, "provider=comicvine", "provider=other", 1)+"&sig="+sig, "", http.StatusForbidden)
	librarian.mustDo("GET", base+"&sig="+sig, "", http.StatusNotFound)
}
