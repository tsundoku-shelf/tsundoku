// Package server wires up the HTTP API and serves the embedded PWA.
package server

import (
	"context"
	"database/sql"
	"io/fs"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/config"
	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/dictionary"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/narration"
	"github.com/tsundoku-shelf/tsundoku/internal/organise"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
	"github.com/tsundoku-shelf/tsundoku/internal/speech"
)

// Deps are what the HTTP handlers need.
type Deps struct {
	DB      *sql.DB
	Dist    fs.FS            // the built web app
	Scans   *library.Manager // runs library scans
	DataDir string           // database, thumbnails and cache
	// TrustedProxies may set X-Forwarded-For.
	TrustedProxies []netip.Prefix
	// Setup holds the token for creating the first admin; nil disables setup.
	Setup *auth.SetupToken
	// Guard throttles login attempts; nil uses the defaults.
	Guard *auth.Guard
	// Metadata runs automatic metadata lookups; nil creates a service without providers.
	Metadata *metadata.Service
	// Box encrypts passkeys and TOTP secrets at rest.
	Box *secrets.Box
	// PublicURL, if set, fixes the address passkeys are bound to.
	PublicURL *url.URL
	// AndroidCertFingerprints are extra signing-certificate fingerprints for /.well-known/assetlinks.json
	// (on top of the official ones); AndroidPackage is an extra package name for forked apps.
	AndroidCertFingerprints []string
	AndroidPackage          string
	// OIDC enables single sign-on.
	OIDC *config.OIDC
	// OIDCClient replaces the HTTP client for talking to the provider (tests).
	OIDCClient *http.Client
	// Downloads searches for approved requests and follows their downloads. The server only uses it
	// to answer; main runs it (Downloads.Run).
	Downloads *requests.Service
	// Convert queues format conversions. The server only uses it to answer; main runs it (Convert.Start).
	// nil creates a service that queues but never runs jobs.
	Convert *convert.Service
	// Organise plans and applies the organisation of managed libraries. nil creates a service without
	// the shared library lock (tests); main passes the real one.
	Organise *organise.Service
	// Gate keeps scans and file moves apart; main passes the one the scanner uses. nil makes a private one (tests).
	Gate *library.Gate
	// Dictionaries serves the offline dictionaries of the reader; nil creates a service that downloads
	// from the built-in sources.
	Dictionaries *dictionary.Service
	// Speech reads books aloud through the voice service; nil if none is configured.
	Speech *speech.Service
	// Narration keeps the books read aloud ahead of time. The server only uses it to answer; main runs it
	// (Narration.Start). nil creates a service that queues but never makes any.
	Narration *narration.Service
	// DisableKoboStoreProxy stops Kobo sync from contacting the real Kobo store.
	DisableKoboStoreProxy bool
	// Now replaces the clock in tests.
	Now func() time.Time
}

// New returns the root HTTP handler.
func New(d Deps) http.Handler {
	store := &auth.Store{DB: d.DB, Box: d.Box, Now: d.Now}
	if d.Guard == nil {
		d.Guard = auth.NewGuard()
	}
	if d.Setup == nil {
		d.Setup = &auth.SetupToken{}
	}
	authn := &authAPI{store: store, guard: d.Guard, setup: d.Setup, ceremonies: &auth.Ceremonies{}, publicURL: d.PublicURL, dataDir: d.DataDir}
	authn.androidOrigins = androidOrigins(androidFingerprints(d.AndroidCertFingerprints))
	authn.passwordLogin = d.OIDC == nil || d.OIDC.PasswordLogin
	var sso *ssoAPI
	if d.OIDC != nil {
		sso = &ssoAPI{cfg: d.OIDC, authn: authn, httpClient: d.OIDCClient}
		authn.ssoName = d.OIDC.Name
		authn.ssoSessionTTL = d.OIDC.SessionLifetime
	}
	users := &usersAPI{store: store, authn: authn, dataDir: d.DataDir}
	reader := newReaderAPI(d.DB, d.DataDir)
	libs := &libraryAPI{db: d.DB, scans: d.Scans, dataDir: d.DataDir}
	if d.Metadata == nil {
		d.Metadata = metadata.NewService(d.DB, d.DataDir, d.Box)
	}
	libs.meta = d.Metadata
	if d.Gate == nil {
		d.Gate = &library.Gate{}
	}
	manage := &bookManageAPI{db: d.DB, meta: d.Metadata,
		svc: &library.BookService{DB: d.DB, DataDir: d.DataDir, Gate: d.Gate}}
	meta := &metadataAPI{db: d.DB, svc: d.Metadata, libs: libs, box: d.Box}
	reqStore := &requests.Store{DB: d.DB, Box: d.Box}
	if d.Downloads == nil {
		d.Downloads = &requests.Service{Store: reqStore}
	}
	if d.Convert == nil {
		d.Convert = &convert.Service{DB: d.DB, DataDir: d.DataDir}
	}
	if d.Organise == nil {
		d.Organise = &organise.Service{DB: d.DB, Convert: d.Convert, DataDir: d.DataDir}
	}
	libs.organise = d.Organise
	libs.convert = d.Convert
	conv := &conversionsAPI{db: d.DB, svc: d.Convert, libs: libs}
	dup := &dupCoverAPI{svc: d.Convert, conv: conv, libs: libs, db: d.DB}
	org := &organiseAPI{svc: d.Organise, libs: libs}
	reqs := &requestsAPI{store: reqStore, db: d.DB, meta: d.Metadata, box: d.Box, dl: d.Downloads,
		series: &requests.SeriesService{Store: reqStore, Meta: d.Metadata, Downloads: d.Downloads, Now: d.Now}}
	if d.Dictionaries == nil {
		d.Dictionaries = dictionary.New(context.Background(), d.DataDir, nil)
	}
	dict := &dictionaryAPI{svc: d.Dictionaries}
	if d.Narration == nil {
		d.Narration = &narration.Service{DB: d.DB, DataDir: d.DataDir, Speech: d.Speech}
	}
	speak := newSpeechAPI(d.Speech, reader)
	speak.narration = d.Narration
	narrate := &narrationAPI{svc: d.Narration, reader: reader}
	opds := newOPDSAPI(d.DB, reader, d.DataDir)

	r := chi.NewRouter()
	// accessLog instead of middleware.Logger: the latter prints the secret Kobo token and query values.
	r.Use(middleware.RequestID, clientIP(d.TrustedProxies), accessLog, middleware.Recoverer, securityHeaders)

	// Digital Asset Links for the Android app (Trusted Web Activity): public, outside the API.
	r.Get("/.well-known/assetlinks.json", assetLinksHandler(d.AndroidCertFingerprints, d.AndroidPackage))

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(noStore, csrf, authn.session)

		// Public: health check for container orchestration, and everything needed to sign in.
		r.Get("/health", func(w http.ResponseWriter, req *http.Request) {
			status := "ok"
			if err := d.DB.PingContext(req.Context()); err != nil {
				status = "db-unavailable"
			}
			writeJSON(w, http.StatusOK, map[string]string{"status": status})
		})
		authn.publicRoutes(r)
		if sso != nil {
			sso.publicRoutes(r)
		}

		// Everything else needs a signed-in user; handlers check roles and visibility further.
		r.Group(func(r chi.Router) {
			r.Use(requireUser)
			authn.userRoutes(r)
			if sso != nil {
				sso.userRoutes(r)
			}
			libs.routes(r)
			meta.routes(r)
			manage.routes(r)
			conv.routes(r)
			dup.routes(r)
			org.routes(r)
			reqs.routes(r)
			reader.routes(r)
			dict.routes(r)
			speak.routes(r)
			narrate.routes(r)
			r.With(requireRole(auth.RoleAdmin)).Group(users.routes)
		})

		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotFound, "not found")
		})
	})

	// OPDS catalogs for reading apps: session cookie or HTTP Basic with an OPDS app password.
	r.Route("/opds", func(r chi.Router) {
		r.Use(authn.opdsAuth)
		opds.routes(r)
	})

	// Kobo sync: the device authenticates with the app password in the URL.
	kobo := newKoboAPI(d.DB, d.DataDir, d.PublicURL)
	kobo.DisableStoreProxy = d.DisableKoboStoreProxy
	r.Route("/kobo/{token}", func(r chi.Router) {
		r.Use(authn.koboAuth)
		kobo.routes(r)
	})

	r.Handle("/*", spaHandler(d.Dist))
	return r
}

// spaHandler serves static files and falls back to index.html for client-side routes
// (but not for missing files under /assets/, which answer 404).
func spaHandler(dist fs.FS) http.Handler {
	files := http.FileServer(http.FS(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			files.ServeHTTP(w, r)
			return
		}
		if _, err := fs.Stat(dist, p); err != nil {
			// A missing hashed asset (e.g. a chunk of an older build requested by a stale tab) must
			// not be answered with index.html, or the browser fails on it with a confusing error.
			if strings.HasPrefix(p, "assets/") {
				http.NotFound(w, r)
				return
			}
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		files.ServeHTTP(w, r)
	})
}
