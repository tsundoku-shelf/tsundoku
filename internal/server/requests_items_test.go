package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

type reqItem struct {
	ID          int64    `json:"id"`
	Title       string   `json:"title"`
	Status      string   `json:"status"`
	Detail      string   `json:"status_detail"`
	RequestedBy string   `json:"requested_by"`
	Mine        bool     `json:"mine"`
	CanApprove  bool     `json:"can_approve"`
	CanDeny     bool     `json:"can_deny"`
	CanCancel   bool     `json:"can_cancel"`
	Cover       string   `json:"cover"`
	Volume      *float64 `json:"volume"`
}

type reqList struct {
	Items  []reqItem      `json:"items"`
	Counts map[string]int `json:"counts"`
}

func decodeJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return v
}

func listReqs(t *testing.T, c *client, filter string) reqList {
	t.Helper()
	return decodeJSON[reqList](t, c.mustDo("GET", "/api/v1/requests?filter="+filter, "", http.StatusOK))
}

type createResp struct {
	Request reqItem `json:"request"`
	Created bool    `json:"created"`
}

const dune = `{"media_type":"book","title":"Dune","author":"Frank Herbert","provider":"lookup","provider_id":"d1","cover_url":"https://example.org/c.jpg"}`

func TestRequestsCreateAndApproval(t *testing.T) {
	ts, admin, librarian, _, reader := metadataFixture(t)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"trusted","password":"a long password for trusted","role":"reader","library_ids":[1],"auto_approve_requests":true}`, http.StatusCreated)
	trusted := ts.login("trusted", "a long password for trusted")
	anon := ts.client()
	anon.mustDo("GET", "/api/v1/requests", "", http.StatusUnauthorized)
	anon.mustDo("POST", "/api/v1/requests", dune, http.StatusUnauthorized)

	// A reader's request waits for approval; a trusted reader's and a librarian's do not.
	r1 := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", dune, http.StatusCreated))
	if !r1.Created || r1.Request.Status != "pending" || !r1.Request.Mine || r1.Request.CanApprove || !r1.Request.CanCancel {
		t.Fatalf("reader: %+v", r1)
	}
	if r1.Request.Cover != "" || r1.Request.RequestedBy != "" {
		t.Fatalf("cover or requester: %+v", r1.Request)
	}
	if r := decodeJSON[createResp](t, trusted.mustDo("POST", "/api/v1/requests", `{"media_type":"manga","title":"Berserk"}`, http.StatusCreated)); r.Request.Status != "approved" {
		t.Fatalf("auto approve: %+v", r)
	}
	if r := decodeJSON[createResp](t, librarian.mustDo("POST", "/api/v1/requests", `{"media_type":"comic","title":"Saga"}`, http.StatusCreated)); r.Request.Status != "approved" {
		t.Fatalf("librarian: %+v", r)
	}

	// Validation.
	for _, body := range []string{
		`{"media_type":"film","title":"x"}`, `{"media_type":"book","title":" "}`, `{"media_type":"book","title":"x","isbn":"12"}`,
		`{"media_type":"book","title":"x","provider":"p"}`,
		`{"media_type":"book","title":"x","series_id":99}`, `{"media_type":"book","title":"x","bogus":1}`,
	} {
		reader.mustDo("POST", "/api/v1/requests", body, http.StatusBadRequest)
	}

	// Readers see their own requests, librarians and admins everyone's, with the requester.
	if l := listReqs(t, reader, "open"); len(l.Items) != 1 || l.Counts["open"] != 1 || l.Counts["pending"] != 1 {
		t.Fatalf("reader list: %+v", l)
	}
	l := listReqs(t, librarian, "open")
	if len(l.Items) != 3 || l.Counts["open"] != 3 || l.Counts["pending"] != 1 || l.Counts["done"] != 0 {
		t.Fatalf("librarian list: %+v", l)
	}
	for _, it := range l.Items {
		if it.RequestedBy == "" {
			t.Fatalf("no requester: %+v", it)
		}
	}
	reader.mustDo("GET", "/api/v1/requests?filter=bogus", "", http.StatusBadRequest)

	// Only librarians and admins decide.
	path := func(id int64, what string) string { return "/api/v1/requests/" + itoa(id) + "/" + what }
	reader.mustDo("POST", path(r1.Request.ID, "approve"), "", http.StatusForbidden)
	reader.mustDo("POST", path(r1.Request.ID, "deny"), "", http.StatusForbidden)
	trusted.mustDo("POST", path(r1.Request.ID, "cancel"), "", http.StatusNotFound) // not theirs, not visible
	librarian.mustDo("POST", "/api/v1/requests/9999/approve", "", http.StatusNotFound)

	a := decodeJSON[reqItem](t, librarian.mustDo("POST", path(r1.Request.ID, "approve"), "", http.StatusOK))
	if a.Status != "approved" || a.CanApprove {
		t.Fatalf("approved: %+v", a)
	}
	librarian.mustDo("POST", path(r1.Request.ID, "approve"), "", http.StatusConflict)
	var by int64
	if err := ts.db.QueryRow(`SELECT decided_by FROM requests WHERE id = ?`, r1.Request.ID).Scan(&by); err != nil || by == 0 {
		t.Fatalf("decided_by: %d %v", by, err)
	}

	// Deny with a reason.
	r2 := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"Emma"}`, http.StatusCreated))
	d := decodeJSON[reqItem](t, admin.mustDo("POST", path(r2.Request.ID, "deny"), `{"reason":"not in scope"}`, http.StatusOK))
	if d.Status != "denied" || d.Detail != "not in scope" {
		t.Fatalf("denied: %+v", d)
	}
	admin.mustDo("POST", path(r2.Request.ID, "cancel"), "", http.StatusConflict)

	// The owner cancels their own request, also after a download started.
	r3 := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"Ulysses"}`, http.StatusCreated))
	if c := decodeJSON[reqItem](t, reader.mustDo("POST", path(r3.Request.ID, "cancel"), "", http.StatusOK)); c.Status != "cancelled" {
		t.Fatalf("cancel: %+v", c)
	}
	if _, err := ts.db.Exec(`UPDATE requests SET status = 'downloading' WHERE id = ?`, r1.Request.ID); err != nil {
		t.Fatal(err)
	}
	if v := listReqs(t, reader, "open").Items[0]; !v.CanCancel {
		t.Fatalf("a running download is cancellable by the owner: %+v", v)
	}
	reader.mustDo("POST", path(r1.Request.ID, "cancel"), "", http.StatusOK)

	// Filters and counts.
	if l := listReqs(t, reader, "done"); len(l.Items) != 3 || l.Counts["done"] != 3 || l.Counts["open"] != 0 {
		t.Fatalf("reader done: %+v", l)
	}
	if l := listReqs(t, librarian, "done"); len(l.Items) != 3 {
		t.Fatalf("librarian done: %+v", l)
	}
	if l := listReqs(t, librarian, "pending"); len(l.Items) != 0 || l.Counts["open"] != 2 {
		t.Fatalf("pending: %+v", l)
	}
}

func TestRequestsCancelByOwnerInEveryState(t *testing.T) {
	ts, admin, librarian, _, reader := metadataFixture(t)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"other","password":"a long password for other","role":"reader","library_ids":[1]}`, http.StatusCreated)
	other := ts.login("other", "a long password for other")
	status := func(id int64) (s string) {
		t.Helper()
		if err := ts.db.QueryRow(`SELECT status FROM requests WHERE id = ?`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	set := func(id int64, s string) {
		t.Helper()
		if _, err := ts.db.Exec(`UPDATE requests SET status = ? WHERE id = ?`, s, id); err != nil {
			t.Fatal(err)
		}
	}
	for i, st := range []string{"pending", "approved", "searching", "downloading", "importing"} {
		made := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"Own `+itoa(int64(i))+`"}`, http.StatusCreated))
		id := made.Request.ID
		set(id, st)
		other.mustDo("POST", "/api/v1/requests/"+itoa(id)+"/cancel", "", http.StatusNotFound)
		if got := status(id); got != st {
			t.Fatalf("%s: changed by another reader to %s", st, got)
		}
		for name, c := range map[string]*client{"owner": reader, "librarian": librarian} {
			if l := listReqs(t, c, "open"); len(l.Items) != 1 || !l.Items[0].CanCancel {
				t.Fatalf("%s, %s view: %+v", st, name, l.Items)
			}
		}
		got := decodeJSON[reqItem](t, reader.mustDo("POST", "/api/v1/requests/"+itoa(id)+"/cancel", "", http.StatusOK))
		if got.Status != "cancelled" || got.CanCancel || status(id) != "cancelled" {
			t.Fatalf("%s: %+v", st, got)
		}
	}
	made := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", dune, http.StatusCreated))
	for _, st := range []string{"available", "failed", "denied", "cancelled"} {
		set(made.Request.ID, st)
		for _, c := range []*client{reader, librarian} {
			c.mustDo("POST", "/api/v1/requests/"+itoa(made.Request.ID)+"/cancel", "", http.StatusConflict)
		}
		if got := status(made.Request.ID); got != st {
			t.Fatalf("%s: changed to %s", st, got)
		}
	}
}

func TestRequestsSeriesMustBeVisible(t *testing.T) {
	_, _, _, limited, reader := metadataFixture(t)
	limited.mustDo("POST", "/api/v1/requests", `{"media_type":"manga","title":"More Berserk","series_id":1}`, http.StatusCreated)
	limited.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"More Discworld","series_id":2}`, http.StatusBadRequest)
	reader.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"More Discworld","series_id":2}`, http.StatusCreated)
}

func TestRequestsDuplicates(t *testing.T) {
	_, admin, librarian, _, reader := metadataFixture(t)
	first := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", dune, http.StatusCreated))
	same := func(c *client, body string) {
		t.Helper()
		r := decodeJSON[createResp](t, c.mustDo("POST", "/api/v1/requests", body, http.StatusOK))
		if r.Created || r.Request.ID != first.Request.ID {
			t.Fatalf("%s: %+v", body, r)
		}
	}
	same(reader, dune)
	same(librarian, dune)                                                                                  // another user gets the existing one
	same(admin, `{"media_type":"book","title":"dune","author":"Herbert Frank"}`)                           // normalized title and author
	same(admin, `{"media_type":"book","title":"Other","provider":"lookup","provider_id":"d1"}`)            // same provider ID
	reader.mustDo("POST", "/api/v1/requests", `{"media_type":"manga","title":"Dune"}`, http.StatusCreated) // other media type
	// Another volume or author is another request.
	reader.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"Dune","author":"Brian Herbert"}`, http.StatusCreated)
	reader.mustDo("POST", "/api/v1/requests", `{"media_type":"manga","title":"Dune","volume":2}`, http.StatusCreated)
	// ISBN, with hyphens.
	i1 := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"A","isbn":"978-3-16-148410-0"}`, http.StatusCreated))
	if r := decodeJSON[createResp](t, admin.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"B","isbn":"9783161484100"}`, http.StatusOK)); r.Request.ID != i1.Request.ID {
		t.Fatalf("isbn: %+v", r)
	}
	// Once the first is done, the item can be requested again.
	admin.mustDo("POST", "/api/v1/requests/"+itoa(first.Request.ID)+"/cancel", "", http.StatusOK)
	if r := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", dune, http.StatusCreated)); !r.Created || r.Request.ID == first.Request.ID {
		t.Fatalf("again: %+v", r)
	}
}

type hit struct {
	Key        string `json:"key"`
	MediaType  string `json:"media_type"`
	Provider   string `json:"provider"`
	ProviderID string `json:"provider_id"`
	Title      string `json:"title"`
	Author     string `json:"author"`
	Cover      string `json:"cover"`
	InLibrary  bool   `json:"in_library"`
	Requested  bool   `json:"requested"`
	Sources    []struct {
		ID string `json:"id"`
	} `json:"sources"`
	Editions []struct {
		ProviderName string `json:"provider_name"`
		Title        string `json:"title"`
	} `json:"editions"`
}

type searchResp struct {
	Items     []hit    `json:"items"`
	Providers int      `json:"providers"`
	Failed    []string `json:"failed"`
}

func TestRequestsSearch(t *testing.T) {
	ts, admin, _, limited, reader := metadataFixture(t)
	fake := metadatatest.New("lookup")
	fake.SearchBookFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		return []metadata.Candidate{
			{ExternalID: "d1", Title: "Dune", Authors: []string{"Frank Herbert"}, Year: 1965, ISBNs: []string{"9780441013593"}, CoverURL: "https://example.org/dune.jpg"},
			{ExternalID: "w1", Title: "Discworld", Authors: []string{"Terry Pratchett"}},
			{ExternalID: "s1", Title: "Standalone", Authors: []string{"Somebody"}},
			{ExternalID: "n1", Title: "Neuromancer", Authors: []string{"William Gibson"}},
		}, nil
	}
	fake.SearchSeriesFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		if q.MediaType == metadata.MediaBook {
			return nil, nil // no series of books here; see requests_series_test.go
		}
		return []metadata.Candidate{{ExternalID: "m1", Title: "Berserk", Authors: []string{"Kentaro Miura"}}}, nil
	}
	ts.meta.Registry.Register(fake.Factory())
	admin.mustDo("PUT", "/api/v1/metadata/providers/lookup", `{"enabled":true}`, http.StatusOK)

	search := func(c *client, q string) searchResp {
		t.Helper()
		return decodeJSON[searchResp](t, c.mustDo("GET", "/api/v1/requests/search?"+q, "", http.StatusOK))
	}
	byTitle := func(r searchResp, title string) hit {
		t.Helper()
		for _, h := range r.Items {
			if h.Title == title {
				return h
			}
		}
		t.Fatalf("%q not found in %+v", title, r.Items)
		return hit{}
	}

	anon := ts.client()
	anon.mustDo("GET", "/api/v1/requests/search?q=x", "", http.StatusUnauthorized)
	reader.mustDo("GET", "/api/v1/requests/search", "", http.StatusBadRequest)
	reader.mustDo("GET", "/api/v1/requests/search?q=x&type=film", "", http.StatusBadRequest)

	// Library content: Berserk (manga series 1, library 1), Discworld (series 2, library 2),
	// "Standalone" the standalone book 2 in library 2. Match by ISBN and provider ID, too.
	if _, err := ts.db.Exec(`UPDATE books SET isbn = '978-0-441-01359-3' WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.db.Exec(`INSERT INTO series_provider_ids (series_id, provider, value) VALUES (2, 'lookup', 'w1')`); err != nil {
		t.Fatal(err)
	}

	r := search(reader, "q=anything&type=book")
	if r.Providers != 1 || len(r.Items) != 4 || len(r.Items[0].Sources) != 1 {
		t.Fatalf("books: %+v", r)
	}
	if h := byTitle(r, "Dune"); !h.InLibrary || h.Cover == "" || h.Provider != "lookup" || h.ProviderID != "d1" || h.Author != "Frank Herbert" {
		t.Fatalf("dune (ISBN): %+v", h) // the book with that ISBN is in library 2, which the reader may see
	}
	if !byTitle(r, "Discworld").InLibrary {
		t.Fatal("discworld (provider ID)")
	}
	if byTitle(r, "Neuromancer").InLibrary {
		t.Fatal("neuromancer is not in the library")
	}

	// A user without library 2 does not learn what it holds.
	l := search(limited, "q=anything&type=book")
	for _, title := range []string{"Dune", "Discworld"} {
		if byTitle(l, title).InLibrary {
			t.Fatalf("%s leaks from a library the user cannot see", title)
		}
	}

	// Title and author fallback: "Berserk" by Miura against a series without IDs or authors.
	m := search(reader, "q=berserk&type=manga")
	if len(m.Items) != 1 || !m.Items[0].InLibrary || m.Items[0].MediaType != "manga" {
		t.Fatalf("manga: %+v", m)
	}
	// ...but not in a library of another kind: the comic search finds the same title.
	if c := search(reader, "q=berserk&type=comic"); c.Items[0].InLibrary {
		t.Fatalf("comic: %+v", c)
	}

	// All types at once.
	if a := search(reader, "q=x"); len(a.Items) != 6 || a.Providers != 3 {
		t.Fatalf("all: %d items, %d providers", len(a.Items), a.Providers)
	}

	// "requested" follows open requests.
	reader.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"Neuromancer","author":"William Gibson","provider":"lookup","provider_id":"n1"}`, http.StatusCreated)
	if !byTitle(search(limited, "q=x&type=book"), "Neuromancer").Requested {
		t.Fatal("neuromancer is requested")
	}

	// A failing provider is reported, not fatal.
	fake.SetErr(context.DeadlineExceeded)
	f := search(reader, "q=x&type=book")
	if len(f.Items) != 0 || len(f.Failed) != 1 {
		t.Fatalf("failed: %+v", f)
	}
}

func TestRequestsSearchWithoutProviders(t *testing.T) {
	_, _, _, _, reader := metadataFixture(t)
	r := decodeJSON[searchResp](t, reader.mustDo("GET", "/api/v1/requests/search?q=x&type=book", "", http.StatusOK))
	if r.Providers != 0 || len(r.Items) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestRequestsCoverNeedsSignature(t *testing.T) {
	ts, admin, _, _, reader := metadataFixture(t)
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("\x89PNG\r\n\x1a\n0000000000000000"))
	}))
	defer img.Close()
	ts.meta.AllowPrivateHosts = true
	ts.meta.Registry.Register(metadatatest.New("lookup").Factory())
	admin.mustDo("PUT", "/api/v1/metadata/providers/lookup", `{"enabled":true}`, http.StatusOK)
	coverSig := ts.box.Sign(coverURLSigContext, "book", "lookup", img.URL+"/c.png")
	reader.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"Dune","provider":"lookup","provider_id":"d1","cover_url":"`+img.URL+`/c.png","cover_sig":"`+coverSig+`"}`, http.StatusCreated)
	l := listReqs(t, reader, "open")
	signed := l.Items[0].Cover
	if signed == "" {
		t.Fatal("no cover address")
	}
	if rec := reader.do("GET", signed, ""); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("signed address: %d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{
		"/api/v1/requests/cover?type=book&provider=lookup&url=" + img.URL + "/c.png",
		"/api/v1/requests/cover?type=book&provider=lookup&url=" + img.URL + "/other.png&sig=00",
		signed + "0",
		strings.Replace(signed, "type=book", "type=manga", 1),
		strings.Replace(signed, "provider=lookup", "provider=fake", 1),
	} {
		if rec := reader.do("GET", bad, ""); rec.Code != http.StatusForbidden {
			t.Errorf("%s: got %d, want 403", bad, rec.Code)
		}
	}
}

func TestRequestsSearchMergesEditions(t *testing.T) {
	ts, admin, _, _, reader := metadataFixture(t)
	for id, title := range map[string]string{"one": "Der Hobbit (German Edition)", "two": "Der Hobbit: Roman"} {
		fake := metadatatest.New(id)
		fake.SearchBookFn = func(context.Context, metadata.Query) ([]metadata.Candidate, error) {
			return []metadata.Candidate{{ExternalID: id + "-1", Title: title, Authors: []string{"J.R.R. Tolkien"}}}, nil
		}
		fake.SearchSeriesFn = func(context.Context, metadata.Query) ([]metadata.Candidate, error) { return nil, nil }
		ts.meta.Registry.Register(fake.Factory())
		admin.mustDo("PUT", "/api/v1/metadata/providers/"+id, `{"enabled":true}`, http.StatusOK)
	}
	r := decodeJSON[searchResp](t, reader.mustDo("GET", "/api/v1/requests/search?q=hobbit&type=all", "", http.StatusOK))
	if len(r.Items) != 1 || len(r.Items[0].Editions) != 2 || len(r.Items[0].Sources) != 2 {
		t.Fatalf("items: %+v", r.Items)
	}
}

func TestRequestsDismiss(t *testing.T) {
	_, admin, librarian, _, reader := metadataFixture(t)
	mk := func(c *client, title string) int64 {
		return decodeJSON[createResp](t, c.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"`+title+`"}`, http.StatusCreated)).Request.ID
	}
	path := func(id int64, what string) string { return "/api/v1/requests/" + itoa(id) + "/" + what }
	a, b, active := mk(reader, "Emma"), mk(reader, "Ulysses"), mk(reader, "Dune")
	other := mk(librarian, "Saga")
	librarian.mustDo("POST", path(a, "deny"), "", http.StatusOK)
	librarian.mustDo("POST", path(b, "deny"), "", http.StatusOK)
	librarian.mustDo("POST", path(other, "cancel"), "", http.StatusOK)

	reader.mustDo("POST", path(active, "dismiss"), "", http.StatusConflict)
	reader.mustDo("POST", path(other, "dismiss"), "", http.StatusNotFound)
	reader.mustDo("POST", path(a, "dismiss"), "", http.StatusOK)
	reader.mustDo("POST", path(a, "dismiss"), "", http.StatusNotFound)
	if l := listReqs(t, reader, "done"); len(l.Items) != 1 || l.Counts["done"] != 1 {
		t.Fatalf("after dismiss: %+v", l)
	}
	reader.mustDo("POST", "/api/v1/requests/dismiss", `{"filter":"open"}`, http.StatusBadRequest)
	// A reader clears only their own; the librarian's cancelled request stays.
	r := decodeJSON[map[string]int](t, reader.mustDo("POST", "/api/v1/requests/dismiss", `{"filter":"done"}`, http.StatusOK))
	if r["dismissed"] != 1 {
		t.Fatalf("reader bulk: %v", r)
	}
	if l := listReqs(t, admin, "done"); len(l.Items) != 1 || l.Items[0].ID != other {
		t.Fatalf("admin done: %+v", l)
	}
	r = decodeJSON[map[string]int](t, admin.mustDo("POST", "/api/v1/requests/dismiss", `{"filter":"done"}`, http.StatusOK))
	if r["dismissed"] != 1 {
		t.Fatalf("admin bulk: %v", r)
	}
	if l := listReqs(t, admin, "open"); len(l.Items) != 1 || l.Counts["done"] != 0 {
		t.Fatalf("open stays: %+v", l)
	}
}

// A cover address the client made up is not stored (and so never signed for the proxy): the request itself
// is still created.
func TestRequestsForgedCoverIsDropped(t *testing.T) {
	ts, _, _, _, reader := metadataFixture(t)
	good := "https://example.org/c.jpg"
	sig := ts.box.Sign(coverURLSigContext, "book", "lookup", good)
	type created struct {
		Request struct {
			Cover    string `json:"cover"`
			CoverURL string `json:"cover_url"`
			CoverSig string `json:"cover_sig"`
		} `json:"request"`
	}
	post := func(title, url, sig, provider string) created {
		body := `{"media_type":"book","title":"` + title + `","provider":"` + provider + `","provider_id":"` + title + `","cover_url":"` + url + `","cover_sig":"` + sig + `"}`
		return decodeJSON[created](t, reader.mustDo("POST", "/api/v1/requests", body, http.StatusCreated))
	}
	for i, c := range []struct{ url, sig, provider string }{
		{"http://127.0.0.1:1/secret", "", "lookup"},
		{"http://127.0.0.1:1/secret", "00", "lookup"},
		{"http://127.0.0.1:1/secret", sig, "lookup"}, // the signature of another address
		{good, sig, "other"},                         // the signature of another provider
	} {
		if r := post("Forged"+strconv.Itoa(i), c.url, c.sig, c.provider); r.Request.CoverURL != "" || r.Request.Cover != "" {
			t.Errorf("case %d: forged cover kept: %+v", i, r.Request)
		}
	}
	r := post("Genuine", good, sig, "lookup")
	if r.Request.CoverURL != good || r.Request.Cover == "" || r.Request.CoverSig == "" {
		t.Fatalf("signed cover lost: %+v", r.Request)
	}
	// The view carries a signature again, so "request again" keeps the cover.
	again := `{"media_type":"book","title":"Genuine 2","provider":"lookup","provider_id":"again","cover_url":"` + r.Request.CoverURL + `","cover_sig":"` + r.Request.CoverSig + `"}`
	if r2 := decodeJSON[created](t, reader.mustDo("POST", "/api/v1/requests", again, http.StatusCreated)); r2.Request.CoverURL != good {
		t.Errorf("repeat lost the cover: %+v", r2.Request)
	}
}
