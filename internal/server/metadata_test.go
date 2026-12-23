package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers"
)

// metadataFixture has two libraries, a series in each, a reader and two librarians
// (one with access to library 1 only).
func metadataFixture(t *testing.T) (ts *testServer, admin, librarian, limited, reader *client) {
	t.Helper()
	ts = newTestServer(t)
	admin = ts.admin()
	for _, l := range [][]any{{1, "Manga", "/lib/manga", "manga"}, {2, "Books", "/lib/books", "book"}} {
		if _, err := ts.db.Exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (?, ?, ?, ?)`, l...); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO series (id, library_id, title) VALUES (1, 1, 'Berserk'), (2, 2, 'Discworld')`,
		`INSERT INTO books (id, library_id, series_id, path, format, title, size_bytes) VALUES (1, 1, 1, '/lib/manga/b1.cbz', 'cbz', 'Berserk v01', 1), (2, 2, NULL, '/lib/books/x.epub', 'epub', 'Standalone', 1)`,
	} {
		if _, err := ts.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	mk := func(name, role, libs string) *client {
		admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"`+name+`","password":"a long password for `+name+`","role":"`+role+`","library_ids":`+libs+`}`, http.StatusCreated)
		return ts.login(name, "a long password for "+name)
	}
	librarian = mk("librarian", "librarian", `[1,2]`)
	limited = mk("limited", "librarian", `[1]`)
	reader = mk("reader", "reader", `[1,2]`)
	return
}

func enableFake(t *testing.T, admin *client) {
	t.Helper()
	admin.mustDo("PUT", "/api/v1/metadata/providers/fake", `{"enabled":true}`, http.StatusOK)
}

func TestMetadataRoleChecks(t *testing.T) {
	_, admin, librarian, _, reader := metadataFixture(t)
	anon := admin.ts.client()

	adminOnly := []struct{ method, path, body string }{
		{"GET", "/api/v1/metadata/providers", ""},
		{"PUT", "/api/v1/metadata/providers/fake", `{"enabled":true}`},
		{"PUT", "/api/v1/metadata/priority/manga", `{"providers":["fake"]}`},
		{"GET", "/api/v1/metadata/settings", ""},
		{"PUT", "/api/v1/metadata/settings", `{"prefer_plot_summaries":false}`},
		{"GET", "/api/v1/admin/metadata/match-corpus", ""},
	}
	librarianUp := []struct{ method, path, body string }{
		{"GET", "/api/v1/metadata/jobs", ""},
		{"POST", "/api/v1/series/1/metadata/refresh", ""},
		{"POST", "/api/v1/books/1/metadata/refresh", ""},
		{"POST", "/api/v1/libraries/1/metadata/refresh", ""},
		{"GET", "/api/v1/libraries/1/metadata/review", ""},
		{"POST", "/api/v1/series/1/metadata/match", `{"provider":"fake","action":"reject"}`},
		{"POST", "/api/v1/books/1/metadata/match", `{"provider":"fake","action":"reject"}`},
	}
	for _, r := range append(adminOnly, librarianUp...) {
		anon.mustDo(r.method, r.path, r.body, http.StatusUnauthorized)
		reader.mustDo(r.method, r.path, r.body, http.StatusForbidden)
	}
	for _, r := range adminOnly {
		librarian.mustDo(r.method, r.path, r.body, http.StatusForbidden)
	}
	// Admins may do everything; the librarian calls work too (a provider is needed to queue jobs).
	for _, r := range adminOnly {
		admin.mustDo(r.method, r.path, r.body, http.StatusOK)
	}
	for _, r := range librarianUp {
		want := http.StatusOK
		if r.method == "POST" && strings.HasSuffix(r.path, "refresh") {
			want = http.StatusAccepted
		}
		librarian.mustDo(r.method, r.path, r.body, want)
		admin.mustDo(r.method, r.path, r.body, want)
	}
}

func TestMetadataProviderConfig(t *testing.T) {
	ts, admin, _, _, _ := metadataFixture(t)
	ts.meta.Registry.Register(withCredentials("keyed"))

	var list []struct {
		ID                  string         `json:"id"`
		Name                string         `json:"name"`
		MediaTypes          []string       `json:"media_types"`
		Enabled             bool           `json:"enabled"`
		RequiresCredentials bool           `json:"requires_credentials"`
		CredentialsSet      bool           `json:"credentials_set"`
		Settings            map[string]any `json:"settings"`
		Priority            map[string]int `json:"priority"`
	}
	get := func() {
		t.Helper()
		list = nil
		rec := admin.mustDo("GET", "/api/v1/metadata/providers", "", http.StatusOK)
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 2 {
			t.Fatalf("%s %v", rec.Body, err)
		}
		if strings.Contains(strings.ToLower(rec.Body.String()), "credentials\":") && strings.Contains(rec.Body.String(), "s3cret") {
			t.Fatalf("credentials in response: %s", rec.Body)
		}
	}
	get()
	if p := list[0]; p.ID != "fake" || p.Enabled || p.RequiresCredentials || p.CredentialsSet || len(p.MediaTypes) != 3 ||
		p.Priority["manga"] != 0 || p.Priority["book"] != 0 {
		t.Fatalf("fake: %+v", p)
	}
	if p := list[1]; p.ID != "keyed" || !p.RequiresCredentials || p.CredentialsSet || p.Priority["manga"] != 1 {
		t.Fatalf("keyed: %+v", p)
	}

	admin.mustDo("PUT", "/api/v1/metadata/providers/keyed", `{"enabled":true}`, http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/metadata/providers/missing", `{"enabled":true}`, http.StatusNotFound)
	admin.mustDo("PUT", "/api/v1/metadata/providers/keyed", `{"settings":{"rate_per_second":"fast"}}`, http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/metadata/providers/keyed", `{"unknown":1}`, http.StatusBadRequest)
	rec := admin.mustDo("PUT", "/api/v1/metadata/providers/keyed",
		`{"enabled":true,"credentials":"s3cret-key","settings":{"rate_per_second":0.5}}`, http.StatusOK)
	if strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatalf("credentials echoed: %s", rec.Body)
	}
	get()
	if p := list[1]; !p.Enabled || !p.CredentialsSet || p.Settings["rate_per_second"] != 0.5 {
		t.Fatalf("keyed after update: %+v", p)
	}
	var stored []byte
	ts.db.QueryRow(`SELECT credentials FROM metadata_providers WHERE id = 'keyed'`).Scan(&stored)
	if len(stored) == 0 || strings.Contains(string(stored), "s3cret") {
		t.Errorf("stored credentials: %q", stored)
	}
	// Omitted fields stay; "" clears.
	admin.mustDo("PUT", "/api/v1/metadata/providers/keyed", `{"enabled":false}`, http.StatusOK)
	get()
	if p := list[1]; p.Enabled || !p.CredentialsSet {
		t.Fatalf("%+v", p)
	}
	admin.mustDo("PUT", "/api/v1/metadata/providers/keyed", `{"credentials":""}`, http.StatusOK)
	get()
	if list[1].CredentialsSet {
		t.Fatal("credentials not cleared")
	}

	// Priority.
	admin.mustDo("PUT", "/api/v1/metadata/priority/manga", `{"providers":["keyed","fake"]}`, http.StatusOK)
	get()
	if list[0].Priority["manga"] != 1 || list[1].Priority["manga"] != 0 || list[0].Priority["comic"] != 0 {
		t.Fatalf("priority: %+v %+v", list[0].Priority, list[1].Priority)
	}
	admin.mustDo("PUT", "/api/v1/metadata/priority/manga", `{"providers":["nope"]}`, http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/metadata/priority/audio", `{"providers":[]}`, http.StatusNotFound)

	// Instance-wide options: plot summaries are preferred until an admin says otherwise.
	var st struct {
		Prefer bool `json:"prefer_plot_summaries"`
	}
	read := func(rec *httptest.ResponseRecorder) {
		t.Helper()
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
	}
	read(admin.mustDo("GET", "/api/v1/metadata/settings", "", http.StatusOK))
	if !st.Prefer {
		t.Fatal("default must be true")
	}
	read(admin.mustDo("PUT", "/api/v1/metadata/settings", `{"prefer_plot_summaries":false}`, http.StatusOK))
	if st.Prefer {
		t.Fatal("not stored")
	}
	read(admin.mustDo("GET", "/api/v1/metadata/settings", "", http.StatusOK))
	if st.Prefer {
		t.Fatal("not persisted")
	}
}

func withCredentials(id string) metadata.Factory {
	f := metadataFake(id)
	f.Info.RequiresCredentials = true
	return f
}

func TestMetadataRefreshRespectsLibraryAccess(t *testing.T) {
	ts, admin, librarian, limited, _ := metadataFixture(t)

	// Without an enabled provider there is nothing to queue.
	librarian.mustDo("POST", "/api/v1/series/1/metadata/refresh", "", http.StatusConflict)
	librarian.mustDo("POST", "/api/v1/libraries/1/metadata/refresh", "", http.StatusConflict)
	enableFake(t, admin)

	librarian.mustDo("POST", "/api/v1/series/1/metadata/refresh", "", http.StatusAccepted)
	librarian.mustDo("POST", "/api/v1/series/2/metadata/refresh", "", http.StatusAccepted)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_jobs`); n != 2 {
		t.Fatalf("%d jobs", n)
	}
	librarian.mustDo("POST", "/api/v1/series/1/metadata/refresh", "", http.StatusAccepted) // not queued twice
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_jobs`); n != 2 {
		t.Fatalf("%d jobs after repeating the request", n)
	}

	// The librarian with access to library 1 only sees nothing of library 2.
	limited.mustDo("POST", "/api/v1/series/2/metadata/refresh", "", http.StatusNotFound)
	limited.mustDo("POST", "/api/v1/books/2/metadata/refresh", "", http.StatusNotFound)
	limited.mustDo("POST", "/api/v1/libraries/2/metadata/refresh", "", http.StatusNotFound)
	limited.mustDo("GET", "/api/v1/libraries/2/metadata/review", "", http.StatusNotFound)
	limited.mustDo("POST", "/api/v1/series/2/metadata/match", `{"provider":"fake","action":"reject"}`, http.StatusNotFound)
	limited.mustDo("GET", "/api/v1/books/2/metadata/matches", "", http.StatusNotFound)
	limited.mustDo("POST", "/api/v1/series/1/metadata/refresh", "", http.StatusAccepted)
	librarian.mustDo("POST", "/api/v1/series/999/metadata/refresh", "", http.StatusNotFound)
	librarian.mustDo("POST", "/api/v1/series/abc/metadata/refresh", "", http.StatusBadRequest)

	// A library refresh queues the series (the fake provider matches series and books).
	exec(t, ts, `DELETE FROM metadata_jobs`)
	rec := librarian.mustDo("POST", "/api/v1/libraries/1/metadata/refresh", "", http.StatusAccepted)
	if !strings.Contains(rec.Body.String(), `"queued":1`) {
		t.Errorf("%s", rec.Body)
	}

	var jobs struct {
		Queue struct {
			Queued int `json:"queued"`
		} `json:"queue"`
		Idle bool `json:"idle"`
	}
	json.Unmarshal(limited.mustDo("GET", "/api/v1/metadata/jobs", "", http.StatusOK).Body.Bytes(), &jobs)
	if jobs.Queue.Queued != 1 || jobs.Idle {
		t.Errorf("jobs: %+v", jobs)
	}
}

func TestMetadataReviewAndMatch(t *testing.T) {
	ts, admin, librarian, limited, _ := metadataFixture(t)
	enableFake(t, admin)

	cands := `[{"provider":"fake","external_id":"a","title":"Berserk","score":0.8},{"provider":"fake","external_id":"b","title":"Berserk Gaiden","score":0.7}]`
	for i := 3; i < 8; i++ { // more entries to page through
		exec(t, ts, `INSERT INTO series (id, library_id, title) VALUES (?, 1, ?)`, i, "Series "+string(rune('A'+i)))
		exec(t, ts, `INSERT INTO metadata_matches (target_type, target_id, provider, library_id, status, score, candidates)
			VALUES ('series', ?, 'fake', 1, 'pending', 0.7, ?)`, i, cands)
	}
	exec(t, ts, `INSERT INTO metadata_matches (target_type, target_id, provider, library_id, status, score, candidates)
		VALUES ('series', 1, 'fake', 1, 'pending', 0.8, ?), ('series', 2, 'fake', 2, 'pending', 0.8, ?),
		       ('book', 1, 'fake', 1, 'confirmed', 1, NULL)`, cands, cands)

	type page struct {
		Total int `json:"total"`
		Items []struct {
			TargetType string `json:"target_type"`
			TargetID   int64  `json:"target_id"`
			Title      string `json:"title"`
			CoverURL   string `json:"cover_url"`
			Provider   string `json:"provider"`
			Candidates []struct {
				ExternalID string  `json:"external_id"`
				Score      float64 `json:"score"`
			} `json:"candidates"`
		} `json:"items"`
	}
	var p page
	json.Unmarshal(librarian.mustDo("GET", "/api/v1/libraries/1/metadata/review?limit=4", "", 200).Body.Bytes(), &p)
	if p.Total != 6 || len(p.Items) != 4 || p.Items[0].TargetID != 1 || p.Items[0].Title != "Berserk" ||
		len(p.Items[0].Candidates) != 2 || p.Items[0].Candidates[0].ExternalID != "a" ||
		p.Items[0].CoverURL != "/api/v1/series/1/cover" {
		t.Fatalf("page 1: %+v", p)
	}
	p = page{}
	json.Unmarshal(librarian.mustDo("GET", "/api/v1/libraries/1/metadata/review?limit=4&offset=4", "", 200).Body.Bytes(), &p)
	if p.Total != 6 || len(p.Items) != 2 {
		t.Fatalf("page 2: %+v", p)
	}
	// Library 2's entry is not in the list of library 1, and vice versa.
	p = page{}
	json.Unmarshal(admin.mustDo("GET", "/api/v1/libraries/2/metadata/review", "", 200).Body.Bytes(), &p)
	if p.Total != 1 || p.Items[0].TargetID != 2 {
		t.Fatalf("library 2: %+v", p)
	}
	json.Unmarshal(limited.mustDo("GET", "/api/v1/libraries/1/metadata/review", "", 200).Body.Bytes(), &p)
	if p.Total != 6 {
		t.Fatalf("limited: %+v", p)
	}

	// Decisions.
	librarian.mustDo("POST", "/api/v1/series/1/metadata/match", `{"provider":"fake","action":"confirm","external_id":"zzz"}`, http.StatusBadRequest)
	librarian.mustDo("POST", "/api/v1/series/1/metadata/match", `{"provider":"nope","action":"reject"}`, http.StatusBadRequest)
	librarian.mustDo("POST", "/api/v1/series/1/metadata/match", `{"provider":"fake","action":"x"}`, http.StatusBadRequest)
	librarian.mustDo("POST", "/api/v1/series/1/metadata/match", `{"provider":"fake"`, http.StatusBadRequest)
	rec := librarian.mustDo("POST", "/api/v1/series/1/metadata/match", `{"provider":"fake","action":"confirm","external_id":"b"}`, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"status":"confirmed"`) || !strings.Contains(rec.Body.String(), `"external_id":"b"`) {
		t.Errorf("%s", rec.Body)
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_jobs WHERE target_type = 'series' AND target_id = 1`); n != 1 {
		t.Errorf("no refresh queued after confirming")
	}
	librarian.mustDo("POST", "/api/v1/series/3/metadata/match", `{"provider":"fake","action":"reject"}`, http.StatusOK)
	librarian.mustDo("POST", "/api/v1/series/4/metadata/match", `{"provider":"fake","action":"set","external_id":"manual-id"}`, http.StatusOK)
	librarian.mustDo("POST", "/api/v1/books/2/metadata/match", `{"provider":"fake","action":"set","external_id":"OL1"}`, http.StatusOK)
	if got := ts.queryString(t, `SELECT value FROM book_provider_ids WHERE book_id = 2`); got != "OL1" {
		t.Errorf("book provider id %q", got)
	}
	json.Unmarshal(librarian.mustDo("GET", "/api/v1/libraries/1/metadata/review", "", 200).Body.Bytes(), &p)
	if p.Total != 3 {
		t.Errorf("pending after three decisions: %d", p.Total)
	}
	rec = librarian.mustDo("GET", "/api/v1/series/3/metadata/matches", "", 200)
	if !strings.Contains(rec.Body.String(), `"status":"rejected"`) {
		t.Errorf("%s", rec.Body)
	}
}

func TestMetadataReviewHidesWhatTheUserMayNotSee(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	enableFake(t, admin)
	exec(t, ts, `UPDATE series SET age_rating = '18' WHERE id = 1`)
	exec(t, ts, `INSERT INTO metadata_matches (target_type, target_id, provider, library_id, status, candidates)
		VALUES ('series', 1, 'fake', 1, 'pending', '[]')`)
	admin.mustDo("PUT", "/api/v1/users/2", `{"current_password":"correct horse battery","username":"librarian","role":"librarian","library_ids":[1,2],"max_age_rating":12}`, http.StatusOK)
	rec := librarian.mustDo("GET", "/api/v1/libraries/1/metadata/review", "", 200)
	if !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Errorf("age restricted entry listed: %s", rec.Body)
	}
	librarian.mustDo("POST", "/api/v1/series/1/metadata/refresh", "", http.StatusNotFound)
	if strings.Contains(admin.mustDo("GET", "/api/v1/libraries/1/metadata/review", "", 200).Body.String(), `"total":0`) {
		t.Error("admin does not see it")
	}
}

func TestMetadataBuiltInProviders(t *testing.T) {
	ts := newTestServer(t)
	providers.Register(ts.meta.Registry)
	admin := ts.admin()
	rec := admin.mustDo("GET", "/api/v1/metadata/providers", "", http.StatusOK)
	var list []struct {
		ID                  string
		Name                string
		Description         string
		KeyURL              string `json:"key_url"`
		Paid                bool
		Enabled             bool
		RequiresCredentials bool `json:"requires_credentials"`
		CredentialsSet      bool `json:"credentials_set"`
		CredentialFields    []struct {
			Name   string
			Label  string
			Secret bool
		} `json:"credential_fields"`
		Scraper        bool `json:"scraper"`
		DefaultEnabled bool `json:"default_enabled"`
		SettingFields  []struct {
			Name    string
			Default string
			Options []struct{ Value, Label string }
		} `json:"setting_fields"`
		Priority map[string]int
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	byID := map[string]int{}
	for i, p := range list {
		byID[p.ID] = i
		if p.ID != "fake" && (p.Description == "" || p.Name == "") {
			t.Errorf("%s: no description", p.ID)
		}
	}
	for id, want := range map[string]bool{"openlibrary": true, "dnb": true, "googlebooks": false, "hardcover": false, "isbndb": false} {
		i, ok := byID[id]
		if !ok || list[i].Enabled != want || (id != "googlebooks" && list[i].RequiresCredentials == want) {
			t.Errorf("%s: %+v", id, list[i])
		}
	}
	// Web page providers are marked, off, and declare their select options.
	for id, field := range map[string]string{"goodreads": "", "amazon": "domain", "kobo": "store", "thalia": "", "buecherserien": ""} {
		p, ok := list[byID[id]], false
		if _, ok = byID[id]; !ok || !p.Scraper || p.Enabled || p.RequiresCredentials {
			t.Errorf("%s: %+v", id, p)
		}
		if field != "" && (len(p.SettingFields) != 1 || p.SettingFields[0].Name != field || len(p.SettingFields[0].Options) < 2 || p.SettingFields[0].Default == "") {
			t.Errorf("%s: %+v", id, p.SettingFields)
		}
	}
	if list[byID["openlibrary"]].Scraper {
		t.Error("openlibrary is an API")
	}
	if f := list[byID["mangadex"]].SettingFields; len(f) != 1 || f[0].Name != "language" {
		t.Errorf("mangadex: %+v", f)
	}
	// Wikipedia needs no key, is on, serves all media types and has a language option ("" = library language).
	if p, ok := byID["wikipedia"]; !ok || !list[p].Enabled || list[p].Scraper || list[p].RequiresCredentials ||
		len(list[p].SettingFields) != 1 || list[p].SettingFields[0].Name != "language" || list[p].SettingFields[0].Default != "" {
		t.Errorf("wikipedia: %+v", list[byID["wikipedia"]])
	}
	admin.mustDo("PUT", "/api/v1/metadata/providers/wikipedia", `{"settings":{"language":"en"}}`, http.StatusOK)
	admin.mustDo("PUT", "/api/v1/metadata/providers/wikipedia", `{"settings":{"language":"xx"}}`, http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/metadata/providers/amazon", `{"settings":{"domain":"amazon.de"}}`, http.StatusOK)
	admin.mustDo("PUT", "/api/v1/metadata/providers/amazon", `{"settings":{"domain":"example.com"}}`, http.StatusBadRequest)
	if p := list[byID["isbndb"]]; !p.Paid || p.KeyURL == "" || !p.RequiresCredentials {
		t.Errorf("isbndb: %+v", p)
	}
	if p := list[byID["googlebooks"]]; p.Paid || p.KeyURL == "" || p.RequiresCredentials {
		t.Errorf("googlebooks has an optional key: %+v", p)
	}
	// Manga and comic providers: AniList, MangaDex and MangaUpdates need no key; ComicVine and Metron do.
	for id, want := range map[string]bool{"anilist": true, "mangadex": true, "mangaupdates": true, "comicvine": false, "metron": false} {
		i, ok := byID[id]
		if !ok || list[i].Enabled != want || list[i].RequiresCredentials == want {
			t.Errorf("%s: %+v", id, list[byID[id]])
		}
	}
	if f := list[byID["isbndb"]].CredentialFields; len(f) != 1 || f[0].Name != "api_key" || !f[0].Secret {
		t.Errorf("a provider without declared fields has one API key field: %+v", f)
	}
	if f := list[byID["metron"]].CredentialFields; len(f) != 2 || f[0].Name != "username" || f[0].Secret || f[1].Name != "password" || !f[1].Secret {
		t.Errorf("metron fields: %+v", f)
	}
	// Providers with several fields take a JSON object with all of them.
	admin.mustDo("PUT", "/api/v1/metadata/providers/metron", `{"enabled":true,"credentials":"just-a-key"}`, http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/metadata/providers/metron", `{"enabled":true,"credentials":"{\"username\":\"me\"}"}`, http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/metadata/providers/metron", `{"enabled":true,"credentials":"{\"username\":\"me\",\"password\":\"pw\"}"}`, http.StatusOK)
	admin.mustDo("PUT", "/api/v1/metadata/priority/comic", `{"providers":["comicvine","metron"]}`, http.StatusOK)
	admin.mustDo("PUT", "/api/v1/metadata/priority/manga", `{"providers":["mangadex","anilist"]}`, http.StatusOK)
	// ComicVine also serves manga: it can be ordered there, and when left out of a saved order it comes last.
	mangaPrio := func() map[string]int {
		var l []struct {
			ID       string
			Priority map[string]int
		}
		if err := json.Unmarshal(admin.mustDo("GET", "/api/v1/metadata/providers", "", http.StatusOK).Body.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		out := map[string]int{}
		for _, p := range l {
			if pos, ok := p.Priority["manga"]; ok {
				out[p.ID] = pos
			}
		}
		return out
	}
	admin.mustDo("PUT", "/api/v1/metadata/priority/manga", `{"providers":["comicvine","anilist"]}`, http.StatusOK)
	if o := mangaPrio(); o["comicvine"] != 0 || o["anilist"] != 1 {
		t.Errorf("comicvine first for manga: %v", o)
	}
	admin.mustDo("PUT", "/api/v1/metadata/priority/manga", `{"providers":["mangadex","anilist"]}`, http.StatusOK)
	if o, last := mangaPrio(), len(mangaPrio())-1; o["mangadex"] != 0 || o["anilist"] != 1 || o["comicvine"] != last-2 || o["thalia"] != last-1 || o["wikipedia"] != last {
		t.Errorf("a saved manga order without comicvine lists it after the others, in registration order (Thalia and Wikipedia are registered last): %v", o)
	}
	// A keyed provider cannot be switched on without its key; with one it can.
	admin.mustDo("PUT", "/api/v1/metadata/providers/hardcover", `{"enabled":true}`, http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/metadata/providers/hardcover", `{"enabled":true,"credentials":"Bearer abc"}`, http.StatusOK)
	// The default priority puts the providers in registration order, per media type.
	admin.mustDo("PUT", "/api/v1/metadata/priority/book", `{"providers":["dnb","hardcover"]}`, http.StatusOK)
	admin.mustDo("PUT", "/api/v1/metadata/priority/manga", `{"providers":["dnb"]}`, http.StatusBadRequest)
}

func TestMetadataMatchCorpusExport(t *testing.T) {
	ts, admin, _, _, _ := metadataFixture(t)
	cands := `[{"provider":"fake","external_id":"7","title":"Berserk","score":0.8}]`
	for _, q := range []string{
		`INSERT INTO metadata_matches (target_type, target_id, provider, library_id, external_id, score, status, candidates) VALUES ('series', 1, 'fake', 1, '7', 1, 'confirmed', '` + cands + `')`,
		`INSERT INTO metadata_matches (target_type, target_id, provider, library_id, status) VALUES ('series', 2, 'fake', 2, 'none')`,
	} {
		if _, err := ts.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := admin.mustDo("GET", "/api/v1/admin/metadata/match-corpus", "", http.StatusOK)
	var c metadata.Corpus
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	if c.Version != metadata.CorpusVersion || len(c.Cases) != 1 || c.Cases[0].Query.Title != "Berserk" ||
		c.Cases[0].Label.ExternalID != "7" || len(c.Cases[0].Candidates) != 1 {
		t.Errorf("%+v", c)
	}
}

// An entry with pending suggestions of several providers is one item of the review queue.
func TestMetadataReviewMergesProviders(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	enableFake(t, admin)
	ts.meta.Registry.Register(metadataFake("fake2"))
	exec(t, ts, `INSERT INTO series (id, library_id, title) VALUES (3, 1, 'Haikyu')`)
	insert := func(id int, provider string, score float64, cands string) {
		exec(t, ts, `INSERT INTO metadata_matches (target_type, target_id, provider, library_id, status, score, candidates)
			VALUES ('series', ?, ?, 1, 'pending', ?, ?)`, id, provider, score, cands)
	}
	insert(1, "fake", 0.6, `[{"provider":"fake","external_id":"a","title":"A","score":0.6}]`)
	insert(1, "fake2", 0.9, `[{"external_id":"b","title":"B","score":0.9},{"external_id":"c","title":"C","score":0.5,"rank":0.95}]`)
	insert(3, "fake", 0.7, `[{"provider":"fake","external_id":"d","title":"D","score":0.7}]`)
	insert(3, "fake2", 0.4, `[{"provider":"fake2","external_id":"e","title":"E","score":0.4}]`)

	type page struct {
		Total int `json:"total"`
		Items []struct {
			TargetID   int64    `json:"target_id"`
			Providers  []string `json:"providers"`
			Score      float64  `json:"score"`
			Candidates []struct {
				Provider   string `json:"provider"`
				ExternalID string `json:"external_id"`
			} `json:"candidates"`
		} `json:"items"`
	}
	get := func(q string) (p page) {
		t.Helper()
		if err := json.Unmarshal(librarian.mustDo("GET", "/api/v1/libraries/1/metadata/review"+q, "", 200).Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := get("")
	if p.Total != 2 || len(p.Items) != 2 {
		t.Fatalf("entries: %+v", p)
	}
	it := p.Items[0]
	if it.TargetID != 1 || strings.Join(it.Providers, ",") != "fake,fake2" || it.Score != 0.9 || len(it.Candidates) != 3 {
		t.Fatalf("item: %+v", it)
	}
	var order []string
	for _, c := range it.Candidates {
		order = append(order, c.Provider+":"+c.ExternalID)
	}
	if got := strings.Join(order, " "); got != "fake2:c fake2:b fake:a" {
		t.Errorf("candidate order: %s", got)
	}
	if p := get("?limit=1&offset=1"); p.Total != 2 || len(p.Items) != 1 || p.Items[0].TargetID != 3 {
		t.Errorf("paging: %+v", p)
	}

	// Confirming one candidate settles the entry: the other provider's suggestion is declined.
	librarian.mustDo("POST", "/api/v1/series/1/metadata/match", `{"provider":"fake2","action":"confirm","external_id":"b"}`, http.StatusOK)
	if got := ts.queryString(t, `SELECT status FROM metadata_matches WHERE target_id = 1 AND provider = 'fake'`); got != "rejected" {
		t.Errorf("other provider: %q", got)
	}
	if p := get(""); p.Total != 1 || p.Items[0].TargetID != 3 {
		t.Errorf("after confirm: %+v", p)
	}

	// Rejecting without a provider declines every pending provider of the entry.
	librarian.mustDo("POST", "/api/v1/series/3/metadata/match", `{"action":"confirm","external_id":"d"}`, http.StatusBadRequest)
	librarian.mustDo("POST", "/api/v1/series/3/metadata/match", `{"action":"set","external_id":"d"}`, http.StatusBadRequest)
	librarian.mustDo("POST", "/api/v1/series/3/metadata/match", `{"action":"reject"}`, http.StatusOK)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_matches WHERE target_id = 3 AND status = 'rejected'`); n != 2 {
		t.Errorf("%d rejected", n)
	}
	if p := get(""); p.Total != 0 || len(p.Items) != 0 {
		t.Errorf("after reject: %+v", p)
	}
}
