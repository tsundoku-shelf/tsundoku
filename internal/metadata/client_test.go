package metadata_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/scrape"
	"github.com/tsundoku-shelf/tsundoku/internal/version"
)

// fakeClock lets tests run through Retry-After and backoff without waiting.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	sleeps []time.Duration
}

func newClock() *fakeClock { return &fakeClock{now: time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.sleeps = append(c.sleeps, d)
	c.mu.Unlock()
	return ctx.Err()
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func testClient(clock *fakeClock) *metadata.Client {
	return &metadata.Client{Provider: "test", HTTP: http.DefaultClient, Sleep: clock.Sleep, Now: clock.Now,
		BaseBackoff: time.Second, MaxBackoff: 8 * time.Second}
}

func TestClientUserAgent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.Header.Get("User-Agent") }))
	defer srv.Close()
	c := testClient(newClock())
	if _, err := c.Do(t.Context(), metadata.Request{URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	want := "Tsundoku/" + version.Version + " (+https://github.com/tsundoku-shelf/tsundoku)"
	if got != want {
		t.Errorf("User-Agent = %q, want %q", got, want)
	}
}

func TestClientRetryAfter(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 2 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	clock := newClock()
	c := testClient(clock)
	resp, err := c.Do(t.Context(), metadata.Request{URL: srv.URL})
	if err != nil || string(resp.Body) != "ok" {
		t.Fatalf("%v %v", resp, err)
	}
	if calls.Load() != 3 {
		t.Errorf("%d requests", calls.Load())
	}
	// The first wait is the Retry-After; later ones too, as it is longer than the backoff.
	if len(clock.sleeps) < 2 || clock.sleeps[0] != 7*time.Second || clock.sleeps[1] != 7*time.Second {
		t.Errorf("sleeps: %v", clock.sleeps)
	}
}

func TestClientRetryAfterHTTPDate(t *testing.T) {
	clock := newClock()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", clock.Now().Add(12*time.Second).UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
	}))
	defer srv.Close()
	c := testClient(clock)
	c.MaxWait = time.Minute
	if _, err := c.Do(t.Context(), metadata.Request{URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	if len(clock.sleeps) != 1 || clock.sleeps[0] < 11*time.Second || clock.sleeps[0] > 12*time.Second {
		t.Errorf("sleeps: %v", clock.sleeps)
	}
}

func TestClientLongRetryAfterIsReturned(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	clock := newClock()
	c := testClient(clock)
	_, err := c.Do(t.Context(), metadata.Request{URL: srv.URL})
	var rl *metadata.RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter != time.Hour || !metadata.IsTemporary(err) {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 1 || len(clock.sleeps) != 0 {
		t.Errorf("%d requests, sleeps %v: a worker must not block for an hour", calls.Load(), clock.sleeps)
	}
	// All requests of this provider are held back meanwhile, also from other workers.
	if c.Cooldown() != time.Hour {
		t.Errorf("cooldown %v", c.Cooldown())
	}
}

// ComicVine answers 420 when its hourly quota is used up, without Retry-After.
func TestClientStatus420IsRateLimited(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(metadata.StatusEnhanceYourCalm)
	}))
	defer srv.Close()
	clock := newClock()
	c := testClient(clock)
	_, err := c.Do(t.Context(), metadata.Request{URL: srv.URL})
	var rl *metadata.RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter < time.Minute || !metadata.IsTemporary(err) {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 1 || len(clock.sleeps) != 0 || c.Cooldown() < time.Minute {
		t.Errorf("%d requests, sleeps %v, cooldown %v", calls.Load(), clock.sleeps, c.Cooldown())
	}
}

func TestClientBackoffWithJitter(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 3 {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()
	clock := newClock()
	c := testClient(clock)
	if _, err := c.Do(t.Context(), metadata.Request{URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	// Delays double (1 s, 2 s, 4 s), each reduced by jitter to between half and all of it.
	if len(clock.sleeps) != 3 {
		t.Fatalf("sleeps: %v", clock.sleeps)
	}
	for i, base := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second} {
		if d := clock.sleeps[i]; d < base/2 || d > base {
			t.Errorf("sleep %d = %v, want %v..%v", i, d, base/2, base)
		}
	}
}

func TestClientGivesUpAndDoesNotRetryClientErrors(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/forbidden" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := testClient(newClock())
	c.MaxRetries = 2
	_, err := c.Do(t.Context(), metadata.Request{URL: srv.URL + "/down"})
	var he *metadata.HTTPError
	if !errors.As(err, &he) || he.Status != 500 || !metadata.IsTemporary(err) || calls.Load() != 3 {
		t.Fatalf("err %v after %d calls", err, calls.Load())
	}
	calls.Store(0)
	_, err = c.Do(t.Context(), metadata.Request{URL: srv.URL + "/forbidden"})
	if !errors.As(err, &he) || he.Status != 403 || metadata.IsTemporary(err) || calls.Load() != 1 {
		t.Fatalf("err %v after %d calls", err, calls.Load())
	}
}

func TestClientRateLimit(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer srv.Close()
	c := &metadata.Client{Provider: "test", Limiter: rate.NewLimiter(20, 1)} // 20 requests/s, no burst
	start := time.Now()
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Do(t.Context(), metadata.Request{URL: srv.URL + "/?n=" + string(rune('a'+i))}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	// The first request is immediate, the other five need 50 ms each.
	if el := time.Since(start); el < 200*time.Millisecond {
		t.Errorf("6 requests took only %v: not rate limited", el)
	}
	if calls.Load() != 6 {
		t.Errorf("%d requests", calls.Load())
	}
}

func TestClientContextCancelStopsWaiting(t *testing.T) {
	c := &metadata.Client{Provider: "test", Limiter: rate.NewLimiter(rate.Every(time.Hour), 1)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	if _, err := c.Do(t.Context(), metadata.Request{URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.Do(ctx, metadata.Request{URL: srv.URL}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestClientCache(t *testing.T) {
	conn, _ := openDB(t)
	var calls atomic.Int32
	var gotAuth atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		gotAuth.Store(r.Header.Get("Authorization"))
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"n":` + string(rune('0'+calls.Load())) + `}`))
	}))
	defer srv.Close()
	clock := newClock()
	cache := &metadata.Cache{DB: conn, Now: clock.Now}
	c := testClient(clock)
	c.Cache, c.TTL = cache, time.Hour

	get := func(path, key, token string) *metadata.Response {
		t.Helper()
		resp, err := c.Do(t.Context(), metadata.Request{URL: srv.URL + path + "?q=x&key=" + key,
			Header: http.Header{"Authorization": {"Bearer " + token}}, SecretParams: []string{"key"}})
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	first := get("/s", "KEY-1", "tok-1")
	if first.Cached || calls.Load() != 1 {
		t.Fatalf("first: cached=%v calls=%d", first.Cached, calls.Load())
	}
	// Same request with other credentials: served from the cache, credentials are not part of the key.
	second := get("/s", "KEY-2", "tok-2")
	if !second.Cached || calls.Load() != 1 || string(second.Body) != string(first.Body) {
		t.Fatalf("second: cached=%v calls=%d", second.Cached, calls.Load())
	}
	// Different URL: new request.
	if r := get("/other", "KEY-1", "tok-1"); r.Cached || calls.Load() != 2 {
		t.Fatalf("other URL: cached=%v calls=%d", r.Cached, calls.Load())
	}
	// Nothing sensitive is stored in the cache table.
	var dump string
	rows, _ := conn.Query(`SELECT provider || cache_key || CAST(body AS TEXT) FROM metadata_cache`)
	for rows.Next() {
		var s string
		rows.Scan(&s)
		dump += s
	}
	rows.Close()
	for _, secret := range []string{"KEY-1", "KEY-2", "tok-1", "tok-2", "Bearer"} {
		if strings.Contains(dump, secret) {
			t.Errorf("cache contains %q", secret)
		}
	}

	// Expiry.
	clock.Advance(59 * time.Minute)
	if r := get("/s", "KEY-1", "tok-1"); !r.Cached {
		t.Error("expired too early")
	}
	clock.Advance(2 * time.Minute)
	if r := get("/s", "KEY-1", "tok-1"); r.Cached || calls.Load() != 3 {
		t.Errorf("after expiry: cached=%v calls=%d", r.Cached, calls.Load())
	}

	// Not found is passed on and cached for a shorter time.
	if r := get("/missing", "k", "t"); r.Status != 404 || r.Cached {
		t.Fatalf("404: %+v", r)
	}
	n := calls.Load()
	if r := get("/missing", "k", "t"); r.Status != 404 || !r.Cached || calls.Load() != n {
		t.Fatalf("404 again: %+v", r)
	}
	clock.Advance(10 * time.Minute)
	if r := get("/missing", "k", "t"); r.Cached {
		t.Fatalf("negative entry lives too long")
	}
}

func TestCacheKeyAndPrune(t *testing.T) {
	a := metadata.CacheKey("get", "https://Example.com:443/x?b=2&a=1&key=SECRET#frag", nil, []string{"key"}, "")
	b := metadata.CacheKey("GET", "https://example.com/x?a=1&b=2", nil, nil, "")
	if a != b {
		t.Errorf("keys differ: %s %s", a, b)
	}
	if a == metadata.CacheKey("POST", "https://example.com/x?a=1&b=2", nil, nil, "") ||
		a == metadata.CacheKey("GET", "https://example.com/x?a=1&b=2", []byte("body"), nil, "") ||
		a == metadata.CacheKey("GET", "https://example.com/x?a=1&b=2", nil, nil, "de") {
		t.Error("method, body and vary must change the key")
	}

	conn, _ := openDB(t)
	clock := newClock()
	cache := &metadata.Cache{DB: conn, Now: clock.Now}
	for i, ttl := range []time.Duration{time.Minute, time.Hour, time.Hour, 2 * time.Hour} {
		exec(t, conn, `INSERT INTO metadata_cache VALUES ('p', ?, x'00', 200, ?, ?)`,
			string(rune('a'+i)), clock.Now().Unix(), clock.Now().Add(ttl).Unix())
	}
	clock.Advance(90 * time.Minute)
	n, err := cache.Prune(t.Context())
	if err != nil || n != 3 || count(t, conn, `SELECT COUNT(*) FROM metadata_cache`) != 1 {
		t.Fatalf("pruned %d, err %v", n, err)
	}
}

func TestClientClassifyTurnsAnErrorIntoALongPause(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "daily quota gone", http.StatusTooManyRequests) // no Retry-After
	}))
	defer srv.Close()
	clock := newClock()
	c := testClient(clock)
	c.Classify = func(status int, body []byte, _ time.Time) time.Duration {
		if status == http.StatusTooManyRequests && strings.Contains(string(body), "daily quota") {
			return 6 * time.Hour
		}
		return 0
	}
	var rl *metadata.RateLimitedError
	_, err := c.Do(t.Context(), metadata.Request{URL: srv.URL})
	if !errors.As(err, &rl) || rl.RetryAfter != 6*time.Hour || calls.Load() != 1 || len(clock.sleeps) != 0 {
		t.Fatalf("%v after %d calls and sleeps %v", err, calls.Load(), clock.sleeps)
	}
	// Other requests of the provider fail at once instead of keeping a worker asleep for hours.
	_, err = c.Do(t.Context(), metadata.Request{URL: srv.URL + "/other"})
	if !errors.As(err, &rl) || rl.RetryAfter < 5*time.Hour || calls.Load() != 1 || len(clock.sleeps) != 0 {
		t.Fatalf("%v after %d calls and sleeps %v", err, calls.Load(), clock.sleeps)
	}
	if !metadata.IsTemporary(err) {
		t.Error("a pause is temporary")
	}
	clock.Advance(7 * time.Hour)
	_, _ = c.Do(t.Context(), metadata.Request{URL: srv.URL + "/later"})
	if calls.Load() != 2 {
		t.Errorf("the pause is over, the server should be asked again: %d calls", calls.Load())
	}
}

func TestClientCheckRejectsAnswerAndDoesNotCacheIt(t *testing.T) {
	conn, _ := openDB(t)
	var calls atomic.Int32
	var blocked atomic.Bool
	blocked.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if blocked.Load() {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>check</html>"))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	clock := newClock()
	c := testClient(clock)
	c.Cache, c.TTL = &metadata.Cache{DB: conn, Now: clock.Now}, time.Hour
	errBot := errors.New("bot check")
	c.Check = func(r *metadata.Response) error {
		if strings.Contains(r.Header.Get("Content-Type"), "html") {
			return errBot
		}
		return nil
	}
	if _, err := c.Do(t.Context(), metadata.Request{URL: srv.URL}); !errors.Is(err, errBot) || calls.Load() != 1 {
		t.Fatalf("%v after %d calls (no retries)", err, calls.Load())
	}
	if !metadata.IsTemporary(errBot) {
		t.Error("an error of the check is temporary")
	}
	blocked.Store(false)
	resp, err := c.Do(t.Context(), metadata.Request{URL: srv.URL})
	if err != nil || resp.Cached || string(resp.Body) != `{"ok":true}` || resp.URL != srv.URL {
		t.Fatalf("%v %+v: the refused answer must not have been cached", err, resp)
	}
}

func TestClientCheckErrorWithPauseBlocksTheProvider(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("<html>captcha</html>"))
	}))
	defer srv.Close()
	clock := newClock()
	c := testClient(clock)
	c.Check = func(*metadata.Response) error {
		return &metadata.RateLimitedError{URL: "site", RetryAfter: 6 * time.Hour}
	}
	var rl *metadata.RateLimitedError
	if _, err := c.Do(t.Context(), metadata.Request{URL: srv.URL}); !errors.As(err, &rl) || rl.RetryAfter != 6*time.Hour {
		t.Fatal(err)
	}
	if _, err := c.Do(t.Context(), metadata.Request{URL: srv.URL + "/2"}); !errors.As(err, &rl) || calls.Load() != 1 {
		t.Errorf("the second request must not reach the server: %v after %d calls", err, calls.Load())
	}
}

func TestClientClassifyPausesAfterForbidden(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	c := testClient(newClock())
	var rl *metadata.RateLimitedError
	if _, err := c.Do(t.Context(), metadata.Request{URL: srv.URL}); err == nil {
		t.Fatal("403 is an error")
	}
	c.Classify = func(status int, _ []byte, _ time.Time) time.Duration {
		if status == http.StatusForbidden {
			return time.Hour
		}
		return 0
	}
	if _, err := c.Do(t.Context(), metadata.Request{URL: srv.URL}); !errors.As(err, &rl) || rl.RetryAfter != time.Hour {
		t.Errorf("%v", err)
	}
}

// A block (403 with a pause from Classify, or a refused page) is told apart from a rate limit, also
// by the requests that are held back during the cooldown.
func TestClientBlockedFlag(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		check   bool
		blocked bool
		code    string
	}{
		{name: "403", status: http.StatusForbidden, blocked: true, code: metadata.FailureBlocked},
		{name: "captcha page", status: http.StatusOK, check: true, blocked: true, code: metadata.FailureBlocked},
		{name: "429", status: http.StatusTooManyRequests, code: metadata.FailureBusy},
		{name: "503", status: http.StatusServiceUnavailable, code: metadata.FailureBusy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.status == http.StatusTooManyRequests {
					w.Header().Set("Retry-After", "3600")
				}
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			c := testClient(newClock())
			if tc.check {
				c.Check = func(*metadata.Response) error { return scrape.Blocked("Site", "captcha", time.Hour) }
			} else if tc.status != http.StatusTooManyRequests {
				c.Classify = func(int, []byte, time.Time) time.Duration { return time.Hour }
			}
			for _, call := range []string{"first", "during the cooldown"} {
				_, err := c.Do(t.Context(), metadata.Request{URL: srv.URL})
				var rl *metadata.RateLimitedError
				if !errors.As(err, &rl) || rl.Blocked != tc.blocked || !metadata.IsTemporary(err) {
					t.Fatalf("%s: err = %v", call, err)
				}
				if code, retry := metadata.FailureCode(err); code != tc.code || retry != time.Hour {
					t.Errorf("%s: code %s, retry %s", call, code, retry)
				}
			}
			if tc.name == "403" {
				_, err := c.Do(t.Context(), metadata.Request{URL: srv.URL})
				if !strings.Contains(err.Error(), "refused our request (HTTP 403), paused for") {
					t.Errorf("error text: %v", err)
				}
			}
		})
	}
}
