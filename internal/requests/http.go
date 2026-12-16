package requests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/version"
)

// ErrorCode says what went wrong when talking to Prowlarr or a download client, so the web UI can
// show a helpful message in the user's language.
type ErrorCode string

const (
	CodeUnreachable  ErrorCode = "unreachable"  // no connection, DNS, TLS or timeout
	CodeUnauthorized ErrorCode = "unauthorized" // wrong API key, user name or password
	CodeNotFound     ErrorCode = "not_found"    // wrong URL, or an API version that is not supported
	CodeBadResponse  ErrorCode = "bad_response" // the answer is not what the service would send
	CodeFailed       ErrorCode = "failed"       // the service reported an error
)

// Error is a failure of a request to Prowlarr or a download client. Msg is in English and free of
// secrets.
type Error struct {
	Code ErrorCode
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func newErr(code ErrorCode, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// CodeOf returns the code of an error of this package; CodeFailed for any other error.
func CodeOf(err error) ErrorCode {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return CodeFailed
}

// Timeout is how long a single request to a service may take.
const Timeout = 20 * time.Second

// maxBody limits what is read of an answer.
const maxBody = 16 << 20

// newHTTPClient returns a client with a timeout and, if cookies is set, a cookie jar for services
// that keep a login session (qBittorrent, Deluge).
func newHTTPClient(cookies bool) *http.Client {
	c := &http.Client{Timeout: Timeout, CheckRedirect: checkRedirect}
	if cookies {
		c.Jar, _ = cookiejar.New(nil)
	}
	return c
}

// checkRedirect follows at most 5 redirects and only within the origin (scheme, host, port) of the
// first request. Go strips Authorization on a cross-host redirect but not custom headers such as
// X-Api-Key, and a 307/308 would send a login body again, so a redirect elsewhere is refused.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return newErr(CodeFailed, "the service redirected too often")
	}
	if !SameOrigin(via[0].URL.String(), req.URL.String()) {
		// Only the host is named: the target may carry a query with secrets.
		return newErr(CodeFailed, "the service redirected to another address (%s); use that address directly", req.URL.Host)
	}
	return nil
}

// SameOrigin reports whether two addresses have the same scheme, host and port. The scheme and
// host compare case-insensitively and the default port of the scheme (80, 443) equals an explicit
// one. The path does not matter. Addresses that do not parse, or lack a host, are never equal.
func SameOrigin(a, b string) bool {
	oa, ok1 := originOf(a)
	ob, ok2 := originOf(b)
	return ok1 && ok2 && oa == ob
}

func originOf(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	port := u.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port, true
}

// userAgent is sent with every request.
func userAgent() string { return "Tsundoku/" + version.Version }

// transport sends requests and turns failures into *Error.
type transport struct {
	hc *http.Client
}

type result struct {
	Status int
	Header http.Header
	Body   []byte
}

func (t *transport) do(ctx context.Context, method, rawURL string, header http.Header, body []byte) (*result, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	// Services are admin-configured and usually on the LAN, so private addresses stay allowed;
	// the address must still be a plain http(s) URL with a host (see ValidateURL).
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, newErr(CodeNotFound, "the address is not valid")
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), r)
	if err != nil {
		return nil, newErr(CodeNotFound, "the address is not valid")
	}
	req.Header.Set("User-Agent", userAgent())
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := t.hc.Do(req)
	if err != nil {
		return nil, unreachable(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, unreachable(err)
	}
	return &result{Status: resp.StatusCode, Header: resp.Header, Body: data}, nil
}

// unreachable describes a transport failure without the request URL, which may carry an API key.
func unreachable(err error) error {
	var re *Error
	if errors.As(err, &re) {
		return re
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return newErr(CodeUnreachable, "the server did not answer in time")
		}
		err = ue.Err
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "connection refused"):
		msg = "connection refused; is the service running and the port right?"
	case strings.Contains(msg, "no such host"):
		msg = "the host name was not found"
	case strings.Contains(msg, "certificate"):
		msg = "the TLS certificate is not trusted: " + msg
	case strings.Contains(msg, "server gave HTTP response to HTTPS client"):
		msg = "the server speaks plain HTTP; use an http:// address"
	}
	return newErr(CodeUnreachable, "cannot connect: %s", msg)
}

// statusErr maps an HTTP error status to an *Error; nil for 2xx.
func statusErr(status int) error {
	switch {
	case status/100 == 2:
		return nil
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return newErr(CodeUnauthorized, "the service refused the credentials (HTTP %d)", status)
	case status == http.StatusNotFound:
		return newErr(CodeNotFound, "nothing found at this address (HTTP 404); check the URL and that the version is supported")
	default:
		return newErr(CodeFailed, "the service answered HTTP %d", status)
	}
}

// decodeJSON reads a JSON answer; anything else (an HTML login page, for instance) means the
// address points to something other than the service.
func decodeJSON(body []byte, out any) error {
	if err := json.Unmarshal(body, out); err != nil {
		return newErr(CodeBadResponse, "the answer is not JSON; is the URL right (is it the service's own address)?")
	}
	return nil
}

// joinURL appends a path to a base address.
func joinURL(base, path string) string { return strings.TrimRight(base, "/") + path }

// basicAuth returns an Authorization header, or nil without a user name.
func basicAuth(user, pass string) http.Header {
	if user == "" {
		return nil
	}
	r := &http.Request{Header: http.Header{}}
	r.SetBasicAuth(user, pass)
	return http.Header{"Authorization": r.Header["Authorization"]}
}

// ValidateURL checks the address of a service and returns it without trailing slash. Only http and
// https addresses with a host are allowed; credentials belong into their own fields.
func ValidateURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("the address is required")
	}
	if len(raw) > 2048 {
		return "", errors.New("the address is too long")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("the address is not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("the address must start with http:// or https://")
	}
	if u.Hostname() == "" {
		return "", errors.New("the address needs a host name")
	}
	if u.User != nil {
		return "", errors.New("put the user name and password into their own fields, not into the address")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("the address must not have a query or a fragment")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}
