package server

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// A server that used the Thalia provider (removed since) still has its settings, priority, matches, IDs
// and field sources. Nothing fails on them, and what was taken over stays.
func TestMetadataRemovedProviderData(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	exec(t, ts, `INSERT INTO metadata_providers (id, enabled, settings, updated_at) VALUES ('thalia', 1, '{}', datetime('now'))`)
	exec(t, ts, `INSERT INTO metadata_provider_priority (media_type, provider, position) VALUES ('manga', 'thalia', 0), ('manga', 'fake', 1)`)
	enableFake(t, admin) // reads the stored configuration

	rec := admin.mustDo("GET", "/api/v1/metadata/providers", "", http.StatusOK)
	if strings.Contains(rec.Body.String(), "thalia") {
		t.Errorf("provider list: %s", rec.Body)
	}
	order, err := ts.meta.Registry.Priority(context.Background(), metadata.MediaManga)
	if err != nil || len(order) == 0 || order[0] != "fake" {
		t.Fatalf("priority: %v %v", order, err)
	}
	// What the server returns can be saved again.
	admin.mustDo("PUT", "/api/v1/metadata/priority/manga", `{"providers":["`+strings.Join(order, `","`)+`"]}`, http.StatusOK)

	exec(t, ts, `UPDATE series SET summary = 'Aus dem alten Anbieter' WHERE id = 1`)
	exec(t, ts, `INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES ('series', 1, 'summary', 'thalia', 'provider')`)
	exec(t, ts, `INSERT INTO series_provider_ids (series_id, provider, value) VALUES (1, 'thalia', 'series:Berserk|book:A1')`)
	exec(t, ts, `INSERT INTO metadata_matches (target_type, target_id, provider, library_id, external_id, score, status, candidates)
		VALUES ('series', 1, 'thalia', 1, 'series:Berserk|book:A1', 1, 'confirmed', NULL),
		       ('book', 1, 'thalia', 1, NULL, 0.7, 'pending', '[{"provider":"thalia","external_id":"A2","title":"Berserk","score":0.7}]')`)

	rec = librarian.mustDo("GET", "/api/v1/libraries/1/metadata/review", "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"total":0`) || strings.Contains(rec.Body.String(), "thalia") {
		t.Errorf("review list: %s", rec.Body)
	}
	rec = librarian.mustDo("GET", "/api/v1/series/1/metadata", "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"summary":"thalia"`) || !strings.Contains(rec.Body.String(), "Aus dem alten Anbieter") {
		t.Errorf("metadata view: %s", rec.Body)
	}

	var logs bytes.Buffer
	ts.meta.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	librarian.mustDo("POST", "/api/v1/series/1/metadata/refresh", "", http.StatusAccepted)
	runJobs(t, ts)
	if logs.Len() > 0 {
		t.Errorf("logged: %s", logs.String())
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_jobs`); n != 0 {
		t.Errorf("%d jobs left", n)
	}
	if got := ts.queryString(t, `SELECT summary FROM series WHERE id = 1`); got != "Aus dem alten Anbieter" {
		t.Errorf("summary %q", got)
	}
}
