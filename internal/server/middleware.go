package server

import (
	"context"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"runtime"
	"strings"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/tsundoku-shelf/tsundoku/internal/auth"
)

// clientIP replaces chi's RealIP: X-Forwarded-For is only believed when the request comes from a
// trusted proxy, and then the rightmost address that is not itself a trusted proxy is the client.
// Without this, anyone could pick an address per request and get around rate limits.
func clientIP(trusted []netip.Prefix) func(http.Handler) http.Handler {
	isTrusted := func(a netip.Addr) bool {
		for _, p := range trusted {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				host = r.RemoteAddr
			}
			ip, err := netip.ParseAddr(host)
			if err == nil {
				ip = ip.Unmap()
				if isTrusted(ip) {
					hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
					for i := len(hops) - 1; i >= 0; i-- {
						hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
						if err != nil {
							break
						}
						ip = hop.Unmap()
						if !isTrusted(ip) {
							break
						}
					}
				}
				r.RemoteAddr = ip.String()
			}
			next.ServeHTTP(w, r)
		})
	}
}

// remoteIP is the client address set by clientIP.
func remoteIP(r *http.Request) string { return r.RemoteAddr }

// securityHeaders sets headers that limit what a page of ours may do and who may embed it.
func securityHeaders(next http.Handler) http.Handler {
	// style-src and font-src allow blob: because the book reader (foliate-js) shows every EPUB
	// section in a blob: iframe whose stylesheets and embedded fonts are blob: URLs too. Scripts
	// stay limited to 'self', so nothing inside a book can run.
	const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' blob:; " +
		"img-src 'self' data: blob:; font-src 'self' data: blob:; connect-src 'self'; media-src 'self' blob:; " +
		"worker-src 'self' blob:; frame-src 'self' blob:; object-src 'none'; base-uri 'self'; " +
		"form-action 'self'; frame-ancestors 'none'; manifest-src 'self'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		if isHTTPS(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// isHTTPS reports whether the browser talks to us over HTTPS, directly or through a proxy.
// X-Forwarded-Proto is believed from anyone: it only decides whether cookies get the Secure flag
// and whether HSTS is sent, and a forged value only affects the forger's own browser.
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// noStore keeps API responses out of browser and proxy caches; handlers may override it.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// csrf rejects cross-origin state-changing requests from browsers, based on Sec-Fetch-Site and
// Origin. Together with SameSite=Lax cookies, this replaces CSRF tokens.
func csrf(next http.Handler) http.Handler {
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusForbidden, "cross-origin request rejected")
	}))
	return cop.Handler(next)
}

type ctxKey int

const (
	userKey ctxKey = iota
	sessionKey
)

// currentUser returns the signed-in user, or nil.
func currentUser(r *http.Request) *auth.User {
	u, _ := r.Context().Value(userKey).(*auth.User)
	return u
}

func currentSession(r *http.Request) *auth.Session {
	s, _ := r.Context().Value(sessionKey).(*auth.Session)
	return s
}

// requireUser answers 401 unless someone is signed in.
func requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r) == nil {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireRole answers 403 unless the signed-in user has at least the given role.
func requireRole(min auth.Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := currentUser(r)
			if u == nil {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			if !u.Role.AtLeast(min) {
				writeError(w, http.StatusForbidden, "not allowed for your role")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func withUser(ctx context.Context, u *auth.User, s *auth.Session) context.Context {
	return context.WithValue(context.WithValue(ctx, userKey, u), sessionKey, s)
}

// redactURI hides secrets in a request URI for logging: the token after a leading /kobo/, all
// query values and any fragment. Query names are kept; nothing is decoded or re-encoded.
func redactURI(uri string) string {
	if i := strings.IndexByte(uri, '#'); i >= 0 {
		uri = uri[:i]
	}
	path, query, hasQuery := strings.Cut(uri, "?")
	if rest, ok := strings.CutPrefix(path, "/kobo/"); ok {
		_, sub, _ := strings.Cut(rest, "/")
		path = "/kobo/[redacted]"
		if strings.Contains(rest, "/") {
			path += "/" + sub
		}
	}
	if !hasQuery {
		return path
	}
	parts := strings.Split(query, "&")
	for i, p := range parts {
		if name, _, ok := strings.Cut(p, "="); ok {
			parts[i] = name + "=[redacted]"
		}
	}
	return path + "?" + strings.Join(parts, "&")
}

// redactingLogFormatter hands chi's formatter a request whose URI has been redacted.
type redactingLogFormatter struct{ inner middleware.LogFormatter }

func (f redactingLogFormatter) NewLogEntry(r *http.Request) middleware.LogEntry {
	r2 := *r
	r2.RequestURI = redactURI(r.RequestURI)
	return f.inner.NewLogEntry(&r2)
}

// newAccessLog is chi's Logger with redacted URIs.
func newAccessLog(l *log.Logger, noColor bool) func(http.Handler) http.Handler {
	return middleware.RequestLogger(redactingLogFormatter{&middleware.DefaultLogFormatter{Logger: l, NoColor: noColor}})
}

// accessLog mirrors chi's default logger setup (colour everywhere except Windows).
var accessLog = newAccessLog(log.New(os.Stdout, "", log.LstdFlags), runtime.GOOS == "windows")
