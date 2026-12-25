package metadata

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/tsundoku-shelf/tsundoku/internal/version"
)

// UserAgent is sent with every request to a provider.
func UserAgent() string {
	return "Tsundoku/" + version.Version + " (+https://github.com/tsundoku-shelf/tsundoku)"
}

// HTTPError is a response with an error status. Temporary errors (5xx, 408) are worth retrying
// later; the others (401, 403, 404, 400 ...) are not.
type HTTPError struct {
	Status int
	URL    string
	Body   string // beginning of the body, for the log
}

func (e *HTTPError) Error() string { return fmt.Sprintf("%s: HTTP %d", e.URL, e.Status) }

// Temporary reports whether trying again later may help.
func (e *HTTPError) Temporary() bool {
	return e.Status >= 500 || e.Status == 408 || e.Status == 429 || e.Status == StatusEnhanceYourCalm
}

// StatusEnhanceYourCalm is the non-standard 420 that ComicVine answers when its hourly limit is
// reached; it is handled like 429.
const StatusEnhanceYourCalm = 420

// rateLimitPause is how long requests wait after a 420, which comes without Retry-After and means
// an hourly quota is used up. It is longer than MaxWait, so the job is put back into the queue.
const rateLimitPause = 10 * time.Minute

// RateLimitedError means the provider asked us to wait longer than the client is willing to block.
// The job runner puts the job back into the queue for RetryAfter.
type RateLimitedError struct {
	URL        string
	RetryAfter time.Duration
	// Blocked says the provider refused us (HTTP 403, a captcha or another page that is not what we
	// asked for), as opposed to a rate limit, a used up quota or an outage.
	Blocked bool
	// Status is the HTTP status that led to the pause, 0 if there is none (a refused 2xx page).
	Status int
}

func (e *RateLimitedError) Error() string {
	if e.Blocked {
		status := ""
		if e.Status != 0 {
			status = fmt.Sprintf(" (HTTP %d)", e.Status)
		}
		return fmt.Sprintf("%s: refused our request%s, paused for %s", e.URL, status, e.RetryAfter.Round(time.Second))
	}
	return fmt.Sprintf("%s: rate limited, retry after %s", e.URL, e.RetryAfter.Round(time.Second))
}

// IsTemporary reports whether an error is likely to go away by itself (network trouble, 5xx,
// rate limits) as opposed to a bad request or a missing entry.
func IsTemporary(err error) bool {
	var rl *RateLimitedError
	var he *HTTPError
	var pe *permanentError
	switch {
	case errors.As(err, &pe):
		return false
	case errors.As(err, &rl):
		return true
	case errors.As(err, &he):
		return he.Temporary()
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrUnsupported), errors.Is(err, context.Canceled):
		return false
	}
	return true // network errors, timeouts, truncated bodies
}

// Codes of a failed provider request, for the web UI (see FailureCode).
const (
	FailureBlocked     = "provider_blocked"     // the provider refuses our requests
	FailureBusy        = "provider_busy"        // rate limit or quota
	FailureUnreachable = "provider_unreachable" // network, timeout, 5xx
	FailureFailed      = "provider_failed"      // anything else
)

// FailureCode classifies the error of a provider request. retryAfter is how long the provider is
// left alone, 0 if unknown.
func FailureCode(err error) (code string, retryAfter time.Duration) {
	var rl *RateLimitedError
	var he *HTTPError
	switch {
	case errors.As(err, &rl):
		if rl.Blocked {
			return FailureBlocked, rl.RetryAfter
		}
		return FailureBusy, rl.RetryAfter
	case errors.As(err, &he) && (he.Status == http.StatusTooManyRequests || he.Status == StatusEnhanceYourCalm):
		return FailureBusy, 0
	case IsTemporary(err):
		return FailureUnreachable, 0
	}
	return FailureFailed, 0
}

// IsAuthError reports whether the provider rejected our credentials (401, 403). Retrying will not
// help until an admin fixes them, and every other request of the provider will fail the same way.
func IsAuthError(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden)
}

// Request is one HTTP request of a provider.
type Request struct {
	Method string // default GET
	URL    string
	Header http.Header
	Body   []byte
	// SecretParams are query parameters (API keys) that are not part of the cache key.
	// Headers are never part of it.
	SecretParams []string
	// Vary is added to the cache key, for answers that depend on something outside the URL.
	Vary string
	// NoCache skips the response cache; used for images.
	NoCache bool
	// TTL overrides the client's cache time.
	TTL time.Duration
}

// Response is an answer with status 2xx, or 404 if the client was told to pass it on.
type Response struct {
	Status int
	Header http.Header // nil if served from the cache
	Body   []byte
	Cached bool
	// URL is the address that answered after redirects; empty if served from the cache.
	URL string
}

// Client is the HTTP client every provider uses. Per provider it enforces a token bucket, backs
// off on 429/5xx (honoring Retry-After), and caches responses in the database.
//
// All workers share the client of a provider, so when one of them is told to wait, all wait.
type Client struct {
	Provider  string
	HTTP      *http.Client // default: 30 s timeout
	UserAgent string       // default UserAgent(); web page providers set a browser one
	Limiter   *rate.Limiter
	Cache     *Cache // nil disables caching
	TTL       time.Duration
	// MaxRetries is the number of retries after the first attempt (default 3).
	MaxRetries int
	// BaseBackoff doubles with every retry up to MaxBackoff, with jitter (defaults 1 s and 30 s).
	BaseBackoff, MaxBackoff time.Duration
	// MaxWait is the longest Retry-After the client sleeps through; a longer one is returned as a
	// RateLimitedError (default 30 s).
	MaxWait time.Duration
	// MaxBody limits the size of a response (default 16 MiB).
	MaxBody int64
	// Classify lets a provider recognise error responses that the status alone does not explain, for
	// instance a daily quota that is used up (HTTP 429 without Retry-After). It gets the status and
	// the body and returns how long the provider should be left alone, or 0 for "no special case".
	// A wait longer than MaxWait is not slept through: the client answers with a RateLimitedError
	// at once, without retrying, and holds back every further request of the provider that long.
	// Set it before the client is used (in the provider factory).
	Classify func(status int, body []byte, now time.Time) time.Duration
	// Check lets a provider refuse an answer with status 2xx that is not what the API would send, for
	// instance the HTML page of a bot check. An error from it is returned as it is (so it is
	// temporary unless it is wrapped in Permanent), the answer is not cached and not retried. Set it
	// before the client is used.
	Check func(*Response) error
	// Sleep and Now can be replaced in tests.
	Sleep func(context.Context, time.Duration) error
	Now   func() time.Time

	mu           sync.Mutex
	blockedUntil time.Time
	// Why requests are held back until blockedUntil (see RateLimitedError).
	blocked       bool
	blockedStatus int
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// NewLimiter returns a token bucket for r; a zero rate means one request per second.
func NewLimiter(r Rate) *rate.Limiter {
	if r.PerSecond <= 0 {
		r.PerSecond = 1
	}
	if r.Burst <= 0 {
		r.Burst = 1
	}
	return rate.NewLimiter(rate.Limit(r.PerSecond), r.Burst)
}

// Do sends the request. Answers with status 2xx and 404 are returned (404 is cached briefly, so
// providers can treat "not found" as a normal result); other statuses are errors: *HTTPError, or
// *RateLimitedError if the provider wants us to wait too long.
func (c *Client) Do(ctx context.Context, req Request) (*Response, error) {
	if req.Method == "" {
		req.Method = http.MethodGet
	}
	ttl := cmpOr(req.TTL, c.TTL)
	var key string
	if c.Cache != nil && !req.NoCache && ttl > 0 {
		key = CacheKey(req.Method, req.URL, req.Body, req.SecretParams, req.Vary)
		e, ok, err := c.Cache.Get(ctx, c.Provider, key)
		if err != nil {
			return nil, err
		}
		if ok {
			return &Response{Status: e.Status, Body: e.Body, Cached: true}, nil
		}
	}

	retries := cmpOr(c.MaxRetries, 3)
	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		if err := c.wait(ctx, req); err != nil {
			return nil, err
		}
		resp, retryAfter, err := c.once(ctx, req)
		if err == nil && c.Check != nil && resp.Status/100 == 2 {
			if err := c.Check(resp); err != nil {
				// A check that asks for a long pause (a captcha page) holds back all requests too.
				var rl *RateLimitedError
				if errors.As(err, &rl) && rl.RetryAfter > 0 {
					c.blockFor(rl.RetryAfter, rl.Blocked, rl.Status)
				}
				return nil, err
			}
		}
		if err == nil {
			if key != "" {
				t := ttl
				if resp.Status == http.StatusNotFound {
					t = max(ttl/8, time.Minute) // a missing entry may appear soon
				}
				if err := c.Cache.Put(ctx, c.Provider, key, cacheEntry{resp.Status, resp.Body}, t); err != nil {
					return nil, err
				}
			}
			return resp, nil
		}
		lastErr = err
		var he *HTTPError
		isHTTP := errors.As(err, &he)
		// A non-temporary status (403) that Classify turned into a long pause is a block, not a
		// verdict on the request: it ends in a RateLimitedError below.
		if ctx.Err() != nil || (isHTTP && !he.Temporary() && retryAfter <= cmpOr(c.MaxWait, 30*time.Second)) {
			return nil, err
		}
		if attempt == retries {
			break
		}
		delay := c.backoff(attempt)
		if retryAfter > 0 {
			delay = retryAfter
			// A status that is not worth retrying only gets here with a pause from Classify: a block.
			blocked, status := false, 0
			if isHTTP {
				blocked, status = !he.Temporary(), he.Status
			}
			c.blockFor(delay, blocked, status)
			if delay > cmpOr(c.MaxWait, 30*time.Second) {
				return nil, &RateLimitedError{URL: safeURL(req), RetryAfter: delay, Blocked: blocked, Status: status}
			}
		}
		if err := c.sleep(ctx, delay); err != nil {
			return nil, err
		}
	}
	return nil, lastErr
}

// wait blocks until the provider's cooldown is over and a token is available. A cooldown longer than
// MaxWait is not slept through, so that no worker hangs for hours: the request fails with a
// RateLimitedError and the job is queued again for later.
func (c *Client) wait(ctx context.Context, req Request) error {
	for {
		c.mu.Lock()
		d := c.blockedUntil.Sub(c.now())
		blocked, status := c.blocked, c.blockedStatus
		c.mu.Unlock()
		if d <= 0 {
			break
		}
		if d > cmpOr(c.MaxWait, 30*time.Second) {
			return &RateLimitedError{URL: safeURL(req), RetryAfter: d, Blocked: blocked, Status: status}
		}
		if err := c.sleep(ctx, d); err != nil {
			return err
		}
	}
	if c.Limiter != nil {
		return c.Limiter.Wait(ctx)
	}
	return nil
}

// blockFor makes every request of this provider wait until d has passed. blocked and status say why,
// see RateLimitedError; the reason of the longest pause wins.
func (c *Client) blockFor(d time.Duration, blocked bool, status int) {
	c.mu.Lock()
	if t := c.now().Add(d); t.After(c.blockedUntil) {
		c.blockedUntil, c.blocked, c.blockedStatus = t, blocked, status
	}
	c.mu.Unlock()
}

// Cooldown returns how long requests are currently held back after a Retry-After.
func (c *Client) Cooldown() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return max(c.blockedUntil.Sub(c.now()), 0)
}

func (c *Client) backoff(attempt int) time.Duration {
	base, maxB := cmpOr(c.BaseBackoff, time.Second), cmpOr(c.MaxBackoff, 30*time.Second)
	d := base << attempt
	if d <= 0 || d > maxB {
		d = maxB
	}
	// Full jitter in [d/2, d], so workers that failed together do not retry together.
	return d/2 + time.Duration(rand.Int64N(int64(d/2)+1))
}

// once performs a single attempt. retryAfter is set from the Retry-After header of 429/503.
func (c *Client) once(ctx context.Context, req Request) (*Response, time.Duration, error) {
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	var body io.Reader
	if req.Body != nil {
		body = bytes.NewReader(req.Body)
	}
	hr, err := http.NewRequestWithContext(ctx, req.Method, req.URL, body)
	if err != nil {
		return nil, 0, &HTTPError{Status: http.StatusBadRequest, URL: safeURL(req), Body: "invalid request"}
	}
	for k, v := range req.Header {
		hr.Header[k] = v
	}
	ua := c.UserAgent
	if ua == "" {
		ua = UserAgent()
	}
	hr.Header.Set("User-Agent", ua)
	if hr.Header.Get("Accept") == "" {
		hr.Header.Set("Accept", "application/json, */*;q=0.5")
	}
	resp, err := hc.Do(hr)
	if err != nil {
		return nil, 0, redactURL(err)
	}
	defer resp.Body.Close()
	limit := cmpOr(c.MaxBody, 16<<20)
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, 0, err
	}
	if int64(len(data)) > limit {
		return nil, 0, &HTTPError{Status: http.StatusRequestEntityTooLarge, URL: safeURL(req), Body: "response too large"}
	}
	if resp.StatusCode/100 == 2 || resp.StatusCode == http.StatusNotFound {
		return &Response{Status: resp.StatusCode, Header: resp.Header, Body: data, URL: resp.Request.URL.String()}, 0, nil
	}
	he := &HTTPError{Status: resp.StatusCode, URL: safeURL(req), Body: string(data[:min(len(data), 200)])}
	var ra time.Duration
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == StatusEnhanceYourCalm {
		ra = parseRetryAfter(resp.Header.Get("Retry-After"), c.now())
		if ra == 0 && resp.StatusCode == StatusEnhanceYourCalm {
			ra = rateLimitPause
		}
	}
	if c.Classify != nil {
		if d := c.Classify(resp.StatusCode, data, c.now()); d > ra {
			ra = d
		}
	}
	return nil, ra, he
}

// redactURL keeps credentials in the query of a request URL out of error messages and logs.
func redactURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s request failed: %w", ue.Op, ue.Err)
	}
	return err
}

// parseRetryAfter reads seconds or an HTTP date; 0 if absent or invalid.
func parseRetryAfter(v string, now time.Time) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(now), 0)
	}
	return 0
}

// GetJSON requests the URL and decodes the JSON answer into out. A 404 becomes ErrNotFound.
func (c *Client) GetJSON(ctx context.Context, req Request, out any) error {
	resp, err := c.Do(ctx, req)
	if err != nil {
		return err
	}
	if resp.Status == http.StatusNotFound {
		return ErrNotFound
	}
	if err := json.Unmarshal(resp.Body, out); err != nil {
		return fmt.Errorf("invalid JSON answer: %w", err)
	}
	return nil
}

func cmpOr[T comparable](v, fallback T) T {
	var zero T
	if v != zero {
		return v
	}
	return fallback
}

// safeURL is the request URL without its secret parameters, for errors and logs.
func safeURL(r Request) string { return normalizeURL(r.URL, r.SecretParams) }

// SearchTTL is how long the answers to searches are cached: a quarter of the detail TTL (a week
// for the usual 30 days), because new editions turn up in search results sooner than details
// change. Zero while caching is off.
func (c *Client) SearchTTL() time.Duration { return c.TTL * 7 / 30 }

// Permanent marks an error that retrying cannot fix, e.g. a malformed answer.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{err}
}
