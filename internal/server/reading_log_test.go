package server

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

const logCounts = `SELECT (SELECT COUNT(*) FROM reading_hours) || '/' || (SELECT COUNT(*) FROM reading_finishes)`

func TestReadingLog(t *testing.T) {
	ts, _, reader, _ := readerFixture(t)
	check := func(step, want string) {
		t.Helper()
		if got := ts.queryString(t, logCounts); got != want {
			t.Fatalf("%s: hours/finishes %s, want %s", step, got, want)
		}
	}
	put := func(body string) {
		t.Helper()
		reader.mustDo("PUT", "/api/v1/books/1/progress", body, http.StatusNoContent)
	}
	read := func(book, v string) {
		t.Helper()
		reader.mustDo("PUT", "/api/v1/books/"+book+"/read", `{"read":`+v+`}`, http.StatusOK)
	}
	put(`{"locator":"0","percent":0,"updated_at":"2019-12-31T10:00:00Z"}`)
	check("opened", "0/0")
	put(`{"locator":"5","percent":0.5,"updated_at":"2020-01-01T10:30:00Z"}`)
	check("read", "1/0")
	put(`{"locator":"6","percent":0.5,"updated_at":"2020-01-01T11:30:00Z"}`)
	check("same percent", "1/0")
	put(`{"locator":"9","percent":1,"updated_at":"2019-01-01T00:00:00Z"}`)
	check("older reading lost", "1/0")
	put(`{"locator":"9","percent":1,"updated_at":"2020-01-02T12:00:00Z"}`)
	check("finished", "2/1")
	if got := ts.queryString(t, `SELECT finished_at FROM reading_finishes`); got != "2020-01-02 12:00:00" {
		t.Fatalf("finished_at %q", got)
	}
	put(`{"locator":"8","percent":0.9,"updated_at":"2020-01-03T12:00:00Z"}`)
	put(`{"locator":"9","percent":1,"updated_at":"2020-01-03T13:00:00Z"}`)
	check("paged back and forward", "4/1")
	put(`{"locator":"1","percent":0.1,"updated_at":"2020-02-01T12:00:00Z"}`)
	put(`{"locator":"9","percent":1,"updated_at":"2020-02-01T12:30:00Z"}`)
	check("read again later", "5/2")

	// Marking as read: only a book in progress counts, and no hour.
	read("2", "true")
	check("never opened", "5/2")
	reader.mustDo("PUT", "/api/v1/books/3/progress", `{"locator":"1","percent":0.4,"updated_at":"2020-03-01T12:00:00Z"}`, http.StatusNoContent)
	read("3", "true")
	check("marked in progress", "6/3")
	read("3", "true")
	check("marked twice", "6/3")
	read("3", "false")
	check("slip undone", "6/2")
	read("1", "false")
	check("old finish stays", "6/2")

	// Marking a series records nothing.
	reader.mustDo("PUT", "/api/v1/series/1/read", `{"read":true}`, http.StatusOK)
	reader.mustDo("PUT", "/api/v1/series/1/read", `{"read":false}`, http.StatusOK)
	check("series", "6/2")
}

func TestKoboReadingLog(t *testing.T) {
	f := newKoboFixture(t)
	f.addBook(1, 1, "epub", "One", mediatest.EPUBOptions{})
	f.addBook(2, 2, "epub", "Private", mediatest.EPUBOptions{})
	put := func(book int64, body string, want int) {
		t.Helper()
		if rec := f.do("PUT", "/v1/library/"+koboBookUUID(book)+"/state", `{"ReadingStates":[`+body+`]}`); rec.Code != want {
			t.Fatalf("put: %d %s", rec.Code, rec.Body)
		}
	}
	check := func(step string, hours, finishes int) {
		t.Helper()
		var h, n int
		if err := f.api.db.QueryRow(`SELECT (SELECT COUNT(*) FROM reading_hours WHERE user_id = 2),
			(SELECT COUNT(*) FROM reading_finishes WHERE user_id = 2)`).Scan(&h, &n); err != nil {
			t.Fatal(err)
		}
		// The hour may turn during the test.
		if (h > 0) != (hours > 0) || n != finishes {
			t.Fatalf("%s: hours %d finishes %d", step, h, n)
		}
	}
	put(1, `{"StatusInfo":{"Status":"Reading"}}`, 200)
	check("opened", 0, 0)
	put(1, `{"CurrentBookmark":{"ProgressPercent":40}}`, 200)
	check("read", 1, 0)
	put(1, `{"StatusInfo":{"Status":"Finished"}}`, 200)
	check("finished", 1, 1)
	put(1, `{"StatusInfo":{"Status":"Finished"}}`, 200)
	check("again", 1, 1)
	// A book the user may not see is not logged.
	f.do("PUT", "/v1/library/"+koboBookUUID(2)+"/state", `{"ReadingStates":[{"CurrentBookmark":{"ProgressPercent":100}}]}`)
	check("hidden", 1, 1)
}

func TestReadingYearOf(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	at := func(list ...string) (out []time.Time) {
		for _, s := range list {
			x, err := time.Parse(time.DateTime, s)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, x)
		}
		return
	}
	// New year in Berlin starts at 23:00 UTC.
	hours := at("2025-12-30 12:00:00", "2025-12-31 12:00:00", "2025-12-31 23:00:00", "2026-01-02 12:00:00", "2026-01-02 13:00:00")
	finishes := at("2025-12-31 22:59:59", "2025-12-31 23:00:00", "2026-03-31 22:30:00")
	got := readingYearOf(hours, finishes, at("2026-01-03 10:00:00")[0], berlin)
	want := readingYearJSON{Year: 2026, Total: 2, Days: 2, Streak: 2, BestStreak: 4}
	want.Months[0], want.Months[3] = 1, 1 // 31 March 22:30 UTC is April in Berlin (summer time)
	want.Streak, want.BestStreak = 4, 4
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// Across the switch to summer time (29 March 2026) days stay consecutive.
	hours = at("2026-03-27 23:30:00", "2026-03-28 23:30:00", "2026-03-29 22:30:00")
	got = readingYearOf(hours, nil, at("2026-03-30 10:00:00")[0], berlin)
	if got.Days != 3 || got.Streak != 3 || got.BestStreak != 3 {
		t.Errorf("dst: %+v", got)
	}
	// Today without reading keeps yesterday's streak; a day later it is gone.
	got = readingYearOf(hours, nil, at("2026-03-31 10:00:00")[0], berlin)
	if got.Streak != 3 {
		t.Errorf("yesterday: %+v", got)
	}
	got = readingYearOf(hours, nil, at("2026-04-01 10:00:00")[0], berlin)
	if got.Streak != 0 || got.BestStreak != 3 {
		t.Errorf("broken: %+v", got)
	}
}

func TestReadingYearEndpoint(t *testing.T) {
	ts, admin, reader, _ := readerFixture(t)
	ts.client().mustDo("GET", "/api/v1/reading/year", "", http.StatusUnauthorized)
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"9","percent":1}`, http.StatusNoContent)
	get := func(c *client, q string) (y readingYearJSON) {
		t.Helper()
		if err := json.Unmarshal(c.mustDo("GET", "/api/v1/reading/year"+q, "", 200).Body.Bytes(), &y); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, q := range []string{"", "?tz=Europe/Berlin"} {
		if y := get(reader, q); y.Total != 1 || y.Days != 1 || y.Streak != 1 || y.BestStreak != 1 || y.Year < 2026 {
			t.Errorf("%q: %+v", q, y)
		}
	}
	if y := get(admin, ""); y.Total != 0 || y.BestStreak != 0 {
		t.Errorf("per user: %+v", y)
	}
	for _, bad := range []string{"Local", "Mars/Base", "../etc/passwd"} {
		reader.mustDo("GET", "/api/v1/reading/year?tz="+bad, "", http.StatusBadRequest)
	}
}

func TestHomeHiddenPreference(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	get := func() string {
		var out struct {
			User struct {
				HomeHidden json.RawMessage `json:"home_hidden"`
			} `json:"user"`
		}
		if err := json.Unmarshal(c.mustDo("GET", "/api/v1/auth/me", "", 200).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return string(out.User.HomeHidden)
	}
	if got := get(); got != "[]" {
		t.Fatalf("default: %s", got)
	}
	c.mustDo("PATCH", "/api/v1/auth/me", `{"home_hidden":["year","up-next","year"]}`, 200)
	if got := get(); got != `["year","up-next"]` {
		t.Fatalf("stored: %s", got)
	}
	many := `"a"`
	for range 32 {
		many += `,"a"`
	}
	for _, bad := range []string{`[""]`, `["Year"]`, `["a b"]`, `["-a"]`, `["a1"]`, `["abcdefghijklmnopqrstuvwxyzabcdefg"]`, `[` + many + `]`, `"year"`} {
		c.mustDo("PATCH", "/api/v1/auth/me", `{"home_hidden":`+bad+`}`, http.StatusBadRequest)
	}
	c.mustDo("PATCH", "/api/v1/auth/me", `{"theme":"tusche"}`, 200)
	if got := get(); got != `["year","up-next"]` {
		t.Fatalf("kept: %s", got)
	}
	c.mustDo("PATCH", "/api/v1/auth/me", `{"home_hidden":[]}`, 200)
	if got := get(); got != "[]" {
		t.Fatalf("cleared: %s", got)
	}
}

func TestEvenSpinesPreference(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	get := func() string {
		var out struct {
			User struct {
				EvenSpines json.RawMessage `json:"even_spines"`
			} `json:"user"`
		}
		if err := json.Unmarshal(c.mustDo("GET", "/api/v1/auth/me", "", 200).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return string(out.User.EvenSpines)
	}
	if got := get(); got != "false" {
		t.Fatalf("default: %s", got)
	}
	c.mustDo("PATCH", "/api/v1/auth/me", `{"even_spines":true}`, 200)
	if got := get(); got != "true" {
		t.Fatalf("stored: %s", got)
	}
	for _, bad := range []string{`"true"`, `1`, `[]`} {
		c.mustDo("PATCH", "/api/v1/auth/me", `{"even_spines":`+bad+`}`, http.StatusBadRequest)
	}
	c.mustDo("PATCH", "/api/v1/auth/me", `{"theme":"tusche"}`, 200)
	if got := get(); got != "true" {
		t.Fatalf("kept: %s", got)
	}
	c.mustDo("PATCH", "/api/v1/auth/me", `{"even_spines":false}`, 200)
	if got := get(); got != "false" {
		t.Fatalf("cleared: %s", got)
	}
}

func TestRestoreReadingLog(t *testing.T) {
	ts, _, reader, _ := readerFixture(t)
	check := func(step, want string) {
		t.Helper()
		if got := ts.queryString(t, logCounts); got != want {
			t.Fatalf("%s: hours/finishes %s, want %s", step, got, want)
		}
	}
	read := func(v string) {
		t.Helper()
		reader.mustDo("PUT", "/api/v1/books/1/read", `{"read":`+v+`}`, http.StatusOK)
	}
	restore := func(items string) {
		t.Helper()
		reader.mustDo("PUT", "/api/v1/progress/restore", `{"items":[`+items+`]}`, http.StatusNoContent)
	}
	const (
		started = `{"book_id":1,"locator":"4","percent":0.4,"completed":false}`
		done    = `{"book_id":1,"locator":"9","percent":1,"completed":true}`
		none    = `{"book_id":1,"locator":"","percent":0,"completed":false}`
		ticked  = `{"book_id":1,"locator":"","percent":1,"completed":true}`
		hidden  = `{"book_id":4,"locator":"9","percent":1,"completed":true}`
	)

	// Mark read, then undo: the finish goes.
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"4","percent":0.4}`, http.StatusNoContent)
	read("true")
	check("marked", "1/1")
	restore(started)
	check("mark undone", "1/0")

	// Finish, mark unread, then undo: the finish comes back, once.
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"9","percent":1}`, http.StatusNoContent)
	read("false")
	check("unread", "1/0")
	restore(done)
	check("unread undone", "1/1")
	restore(done)
	check("restored twice", "1/1")

	// Without a row before, or only ticked as read, nothing is added.
	restore(none)
	check("back to nothing", "1/0")
	restore(ticked)
	check("ticked", "1/0")

	// A finish older than a day stays, and no second one is added.
	exec(t, ts, `INSERT INTO reading_finishes (user_id, book_id, finished_at) SELECT user_id, 1, '2020-01-01 00:00:00' FROM reading_hours LIMIT 1`)
	restore(started)
	restore(done)
	check("old finish", "1/1")

	// A book the user may not see is not written and not logged.
	restore(hidden)
	check("hidden", "1/1")
}
