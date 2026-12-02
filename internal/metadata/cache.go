package metadata

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
)

// Cache stores provider responses in the database (table metadata_cache), so refreshing a library
// twice, or re-running a failed job, costs no requests.
type Cache struct {
	DB  *sql.DB
	Now func() time.Time // default time.Now
}

func (c *Cache) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

type cacheEntry struct {
	Status int
	Body   []byte
}

// CacheKey identifies a request: SHA-256 over method, normalized URL and body hash. Query parameters
// named in secret (API keys) are left out, and so are all headers, so credentials never end up in a
// key, not even hashed. vary is extra text for requests whose answer depends on something that is
// not in the URL (e.g. Accept-Language).
func CacheKey(method, rawURL string, body []byte, secret []string, vary string) string {
	h := sha256.New()
	h.Write([]byte(strings.ToUpper(method)))
	h.Write([]byte{0})
	h.Write([]byte(normalizeURL(rawURL, secret)))
	h.Write([]byte{0})
	bh := sha256.Sum256(body)
	h.Write(bh[:])
	h.Write([]byte{0})
	h.Write([]byte(vary))
	return hex.EncodeToString(h.Sum(nil))
}

// normalizeURL lower-cases scheme and host, drops the fragment, default ports and secret parameters,
// and sorts the query.
func normalizeURL(raw string, secret []string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Scheme, u.Host, u.Fragment, u.User = strings.ToLower(u.Scheme), strings.ToLower(u.Host), "", nil
	switch {
	case u.Scheme == "http" && strings.HasSuffix(u.Host, ":80"):
		u.Host = strings.TrimSuffix(u.Host, ":80")
	case u.Scheme == "https" && strings.HasSuffix(u.Host, ":443"):
		u.Host = strings.TrimSuffix(u.Host, ":443")
	}
	q := u.Query()
	for k := range q {
		if slices.ContainsFunc(secret, func(s string) bool { return strings.EqualFold(s, k) }) {
			delete(q, k)
		}
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := slices.Clone(q[k])
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}
	u.RawQuery = strings.Join(parts, "&")
	return u.String()
}

// Get returns an unexpired entry.
func (c *Cache) Get(ctx context.Context, provider, key string) (cacheEntry, bool, error) {
	var e cacheEntry
	err := c.DB.QueryRowContext(ctx,
		`SELECT status, body FROM metadata_cache WHERE provider = ? AND cache_key = ? AND expires_at > ?`,
		provider, key, c.now().Unix()).Scan(&e.Status, &e.Body)
	if errors.Is(err, sql.ErrNoRows) {
		return e, false, nil
	}
	return e, err == nil, err
}

// Put stores a response for ttl.
func (c *Cache) Put(ctx context.Context, provider, key string, e cacheEntry, ttl time.Duration) error {
	now := c.now()
	_, err := c.DB.ExecContext(ctx, `
		INSERT INTO metadata_cache (provider, cache_key, body, status, fetched_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider, cache_key) DO UPDATE SET
			body = excluded.body, status = excluded.status,
			fetched_at = excluded.fetched_at, expires_at = excluded.expires_at`,
		provider, key, e.Body, e.Status, now.Unix(), now.Add(ttl).Unix())
	return err
}

// Prune deletes expired entries, in small transactions so other writers are not blocked for long.
// It returns how many rows were deleted.
func (c *Cache) Prune(ctx context.Context) (int64, error) {
	var total int64
	for {
		res, err := c.DB.ExecContext(ctx, `
			DELETE FROM metadata_cache WHERE rowid IN
			  (SELECT rowid FROM metadata_cache WHERE expires_at <= ? LIMIT 500)`, c.now().Unix())
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
		if n < 500 {
			return total, nil
		}
		if err := ctx.Err(); err != nil {
			return total, err
		}
	}
}
