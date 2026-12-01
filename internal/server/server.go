// Package server wires up the HTTP API and serves the embedded PWA.
package server

import (
	"database/sql"
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/Jeansy91/tsundoku/internal/library"
)

// New returns the root HTTP handler. dist holds the built web app, scans runs library scans and
// dataDir holds the database, thumbnails and cache.
func New(db *sql.DB, dist fs.FS, scans *library.Manager, dataDir string) http.Handler {
	libs := &libraryAPI{db: db, scans: scans, dataDir: dataDir}
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, middleware.Logger, middleware.Recoverer)

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/health", func(w http.ResponseWriter, req *http.Request) {
			status := "ok"
			if err := db.PingContext(req.Context()); err != nil {
				status = "db-unavailable"
			}
			writeJSON(w, http.StatusOK, map[string]string{"status": status})
		})
		libs.routes(r)
	})

	r.Handle("/*", spaHandler(dist))
	return r
}

// spaHandler serves static files and falls back to index.html for client-side routes.
func spaHandler(dist fs.FS) http.Handler {
	files := http.FileServer(http.FS(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			files.ServeHTTP(w, r)
			return
		}
		if _, err := fs.Stat(dist, p); err != nil {
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		files.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
