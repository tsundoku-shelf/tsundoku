package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/logsafe"
)

// Kobo e-reader sync. A Kobo whose api_endpoint points at /kobo/{token} talks the Kobo store API to
// us: it fetches the resource list (initialization), syncs the library, downloads books as KEPUB,
// loads covers and exchanges reading state. Everything else it asks for is passed on to the real
// store (or answered with a stub when that is off or unreachable).
//
// Authentication happens before these handlers: the koboAuth middleware puts the user and the
// device (the app password the token belongs to) into the request context.

const koboStoreURL = "https://storeapi.kobo.com"

// koboDevice is the Kobo e-reader a request comes from.
type koboDevice struct {
	ID        int64   // app password id; sync state is kept per device
	Libraries []int64 // optional restriction to these libraries; empty means every library the user may see
}

type koboDeviceKey struct{}

// withKoboDevice returns ctx carrying the device. koboAuth calls it after validating the token.
func withKoboDevice(ctx context.Context, d koboDevice) context.Context {
	return context.WithValue(ctx, koboDeviceKey{}, d)
}

func koboDeviceFrom(r *http.Request) (koboDevice, bool) {
	d, ok := r.Context().Value(koboDeviceKey{}).(koboDevice)
	return d, ok
}

// koboAPI serves the Kobo store API under /kobo/{token}.
type koboAPI struct {
	db        *sql.DB
	dataDir   string
	publicURL *url.URL // fixes the address we hand out; nil derives it from the request
	cache     *kepubCache

	// DisableStoreProxy turns off all contact with the real Kobo store; what the device asks for
	// beyond our own library is then answered with stubs.
	DisableStoreProxy bool
	// storeURL and httpClient are replaced in tests.
	storeURL   string
	httpClient *http.Client
}

// newKoboAPI returns the Kobo handlers. Store proxying is on; set DisableStoreProxy to turn it off.
func newKoboAPI(db *sql.DB, dataDir string, publicURL *url.URL) *koboAPI {
	return &koboAPI{
		db: db, dataDir: dataDir, publicURL: publicURL,
		cache:    newKepubCache(dataDir),
		storeURL: koboStoreURL,
		httpClient: &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// routes registers the handlers relative to /kobo/{token}.
func (k *koboAPI) routes(r chi.Router) {
	r.Use(noStore, k.requireDevice)
	r.Get("/", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, map[string]any{}) })
	r.Get("/v1/initialization", k.initialization)
	r.Get("/v1/library/sync", k.librarySync)
	r.Get("/v1/library/{uuid}/metadata", k.metadata)
	r.Get("/v1/library/{uuid}/state", k.getState)
	r.Put("/v1/library/{uuid}/state", k.putState)
	r.Delete("/v1/library/{uuid}", k.deleteBook)
	r.Post("/v1/auth/device", k.deviceAuth)
	r.Post("/v1/auth/refresh", k.deviceAuth)
	r.Get("/download/{uuid}/{format}", k.download)
	r.Get("/{uuid}/{width}/{height}/{greyscale}/image.jpg", k.cover)
	r.Get("/{uuid}/{width}/{height}/{quality}/{greyscale}/image.jpg", k.cover)
	r.HandleFunc("/*", k.passthrough)
}

// requireDevice answers 401 unless the auth middleware identified a user and a device.
func (k *koboAPI) requireDevice(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := koboDeviceFrom(r); !ok || currentUser(r) == nil {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- IDs ----

// A book's Kobo ID is a UUID that carries the book id: the first 8 bytes are a hash of the id and
// the last 8 the id itself. The ID is therefore stable (it survives database restores and needs no
// extra column) and maps back without a lookup table. The hash makes IDs of other books impossible
// to guess by counting; it is not a secret, since every request is checked against what the user
// may see anyway.

func koboBookUUID(id int64) string {
	h := sha256.Sum256([]byte("tsundoku/kobo/book/" + strconv.FormatInt(id, 10)))
	var b [16]byte
	copy(b[:8], h[:8])
	binary.BigEndian.PutUint64(b[8:], uint64(id))
	b[6] = b[6]&0x0f | 0x50 // version 5 look
	b[8] = b[8]&0x3f | 0x80 // RFC 4122 variant (ids stay below 2^62)
	return formatUUID(b)
}

// koboBookID returns the book id a Kobo ID stands for.
func koboBookID(s string) (int64, bool) {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return 0, false
	}
	raw := make([]byte, 0, 16)
	for _, part := range []string{s[0:8], s[9:13], s[14:18], s[19:23], s[24:36]} {
		d := make([]byte, len(part)/2)
		if len(part)%2 != 0 || !hexDecode(d, part) {
			return 0, false
		}
		raw = append(raw, d...)
	}
	id := int64(binary.BigEndian.Uint64(raw[8:]) & 0x3fffffffffffffff)
	if id <= 0 || koboBookUUID(id) != strings.ToLower(s) {
		return 0, false
	}
	return id, true
}

func hexDecode(dst []byte, s string) bool {
	for i := range dst {
		hi, lo := unhex(s[2*i]), unhex(s[2*i+1])
		if hi < 0 || lo < 0 {
			return false
		}
		dst[i] = byte(hi<<4 | lo)
	}
	return true
}

func unhex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func formatUUID(b [16]byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// koboSeriesUUID is the ID of a series on the device; it only has to be stable.
func koboSeriesUUID(id int64) string {
	h := sha256.Sum256([]byte("tsundoku/kobo/series/" + strconv.FormatInt(id, 10)))
	var b [16]byte
	copy(b[:], h[:16])
	b[6] = b[6]&0x0f | 0x50
	b[8] = b[8]&0x3f | 0x80
	return formatUUID(b)
}

// ---- URLs ----

// baseURL is the address the device reaches us at, up to and including /kobo/{token}. It is
// PublicURL when configured. Otherwise it comes from the request: the scheme is https when the
// connection (or, like everywhere else, X-Forwarded-Proto) says so, and the host is the Host header,
// which reverse proxies keep (X-Forwarded-Host is not used: set PublicURL if the proxy rewrites it).
func (k *koboAPI) baseURL(r *http.Request) string {
	return k.rootURL(r) + "/kobo/" + url.PathEscape(chi.URLParam(r, "token"))
}

// rootURL is the address of the server itself, without a trailing slash.
func (k *koboAPI) rootURL(r *http.Request) string {
	var root string
	if k.publicURL != nil && k.publicURL.Host != "" {
		root = strings.TrimRight(k.publicURL.Scheme+"://"+k.publicURL.Host+k.publicURL.Path, "/")
	} else {
		scheme := "http"
		if isHTTPS(r) {
			scheme = "https"
		}
		root = scheme + "://" + r.Host
	}
	return root
}

// ---- initialization ----

// koboRewritten are the resources whose URL we serve ourselves; their path on the store is kept.
var koboRewritten = []string{"library_sync", "library_metadata", "reading_state", "delete_entitlement"}

func (k *koboAPI) initialization(w http.ResponseWriter, r *http.Request) {
	var res map[string]any
	if !k.DisableStoreProxy {
		if resp, err := k.askStore(r, "/v1/initialization", nil); err == nil && resp.status == http.StatusOK {
			var out struct{ Resources map[string]any }
			if json.Unmarshal(resp.body, &out) == nil && len(out.Resources) > 0 {
				res = out.Resources
			}
		}
	}
	if res == nil {
		_ = json.Unmarshal([]byte(defaultKoboResources), &res)
	}
	base := k.baseURL(r)
	for _, key := range koboRewritten {
		if v, ok := res[key].(string); ok {
			if u, err := url.Parse(v); err == nil && u.Path != "" {
				res[key] = base + u.Path
			}
		}
	}
	res["library_sync"] = base + "/v1/library/sync"
	res["image_host"] = k.rootURL(r)
	res["image_url_template"] = base + "/{ImageId}/{Width}/{Height}/false/image.jpg"
	res["image_url_quality_template"] = base + "/{ImageId}/{Width}/{Height}/{Quality}/{IsGreyscale}/image.jpg"
	w.Header().Set("x-kobo-apitoken", "e30=")
	writeJSON(w, http.StatusOK, map[string]any{"Resources": res})
}

// ---- device auth and other stubs ----

// deviceAuth answers the device's sign-in. The real token handshake is not needed (the URL token
// authenticates the device), so, unless the store accepts the request, it gets random tokens.
func (k *koboAPI) deviceAuth(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if !k.DisableStoreProxy {
		if resp, err := k.askStore(r, "/v1/auth/"+path.Base(r.URL.Path), body); err == nil && resp.status < 400 {
			resp.write(w)
			return
		}
	}
	var in struct{ UserKey string }
	_ = json.Unmarshal(body, &in)
	writeJSON(w, http.StatusOK, map[string]any{
		"AccessToken": randomB64(), "RefreshToken": randomB64(), "TokenType": "Bearer",
		"TrackingId": koboRandomUUID(), "UserKey": in.UserKey,
	})
}

func randomB64() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func koboRandomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return formatUUID(b)
}

// passthrough handles everything we do not implement: the store answers it, or a stub does.
func (k *koboAPI) passthrough(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request too large")
		return
	}
	if !k.DisableStoreProxy {
		if resp, err := k.askStore(r, "/"+chi.URLParam(r, "*"), body); err == nil && resp.status < 400 {
			resp.write(w)
			return
		} else if err != nil {
			slog.Debug("kobo: store not reachable", "path", logsafe.String("/"+chi.URLParam(r, "*")), "err", logsafe.String(err.Error()))
		}
	}
	writeJSON(w, http.StatusOK, koboStub(r))
}

// koboStub is what the device gets when the store cannot answer. Most calls are fine with an empty
// object; a few need their documented shape.
func koboStub(r *http.Request) any {
	p := "/" + chi.URLParam(r, "*")
	switch {
	case strings.HasPrefix(p, "/v1/user/loyalty/benefits"):
		return map[string]any{"Benefits": map[string]any{}}
	case strings.HasPrefix(p, "/v1/analytics/gettests"):
		return map[string]any{"Result": "Success", "TestKey": r.Header.Get("X-Kobo-userkey"), "Tests": map[string]any{}}
	case strings.HasPrefix(p, "/v1/library/") && r.Method == http.MethodGet:
		return []any{}
	}
	return map[string]any{}
}

// ---- store proxy ----

type storeResponse struct {
	status int
	header http.Header
	body   []byte
}

// Hop-by-hop and length headers the response must not carry over.
var koboSkipResponse = map[string]bool{
	"Connection": true, "Content-Length": true, "Content-Encoding": true, "Transfer-Encoding": true,
	"Keep-Alive": true, "Set-Cookie": true,
}

func (s *storeResponse) write(w http.ResponseWriter) {
	for k, vs := range s.header {
		if koboSkipResponse[http.CanonicalHeaderKey(k)] {
			continue
		}
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(s.status)
	_, _ = w.Write(s.body)
}

// askStore repeats the request on the real store at path rest (what follows /kobo/{token}): same
// method, query and body. Only headers the store needs are sent. Never our own token (it is only in the
// path, which is cut off), cookies or credentials.
func (k *koboAPI) askStore(r *http.Request, rest string, body []byte) (*storeResponse, error) {
	return k.callStore(r.Context(), r.Method, rest, r.URL.RawQuery, r.Header, body, "")
}

func (k *koboAPI) callStore(ctx context.Context, method, rest, rawQuery string, in http.Header, body []byte, syncToken string) (*storeResponse, error) {
	base, err := url.Parse(k.storeURL)
	if err != nil {
		return nil, err
	}
	clean := path.Clean("/" + rest)
	if strings.HasSuffix(rest, "/") && clean != "/" {
		clean += "/"
	}
	u := *base
	u.Path = strings.TrimRight(base.Path, "/") + clean
	u.RawQuery = rawQuery
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var rd io.Reader
	if len(body) > 0 {
		rd = strings.NewReader(string(body))
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
	if err != nil {
		return nil, err
	}
	for _, h := range []string{"Accept", "Accept-Language", "Content-Type", "User-Agent", "Authorization"} {
		if v := in.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	for h, vs := range in {
		if strings.HasPrefix(http.CanonicalHeaderKey(h), "X-Kobo-") {
			req.Header[http.CanonicalHeaderKey(h)] = vs
		}
	}
	req.Header.Del("X-Kobo-Synctoken")
	if syncToken != "" {
		req.Header.Set("x-kobo-synctoken", syncToken)
	}
	resp, err := k.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	return &storeResponse{status: resp.StatusCode, header: resp.Header, body: data}, nil
}

// ---- helpers shared by the handlers ----

// koboTime formats a time the way the device expects.
func koboTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

// parseDBTime reads a timestamp as SQLite (datetime('now')) or RFC 3339 writes it.
func parseDBTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t
		}
	}
	return time.Time{}
}

// koboEligible is the condition for books a device may be given: an EPUB (or Kobo EPUB) the user
// may see, in the device's libraries.
func koboEligible(u *auth.User, d koboDevice) (string, []any) {
	bv, args := bookVisible(u)
	cond := "b.format IN ('epub', 'kepub') AND (" + bv + ")"
	if len(d.Libraries) > 0 {
		marks := strings.Repeat("?,", len(d.Libraries))
		cond += " AND b.library_id IN (" + marks[:len(marks)-1] + ")"
		for _, id := range d.Libraries {
			args = append(args, id)
		}
	}
	return cond, args
}

// koboBook answers a request for a book by Kobo ID: the book row if it is eligible for the device.
func (k *koboAPI) lookupEligible(r *http.Request, uuid string) (koboBookRow, bool, error) {
	id, ok := koboBookID(uuid)
	if !ok {
		return koboBookRow{}, false, nil
	}
	cond, args := koboEligible(currentUser(r), mustDevice(r))
	rows, err := k.queryBooks(r.Context(), cond+" AND b.id = ?", append(args, id), "")
	if err != nil || len(rows) == 0 {
		return koboBookRow{}, false, err
	}
	return rows[0], true, nil
}

func mustDevice(r *http.Request) koboDevice {
	d, _ := koboDeviceFrom(r)
	return d
}
