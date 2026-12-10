package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

// TestKoboThroughRouter goes through the real router and koboAuth.
func TestKoboThroughRouter(t *testing.T) {
	ts := newTestServer(t)
	store := &auth.Store{DB: ts.db, Box: ts.box}
	ctx := t.Context()
	u, err := store.CreateUser(ctx, auth.NewUser{Username: "kobo-user", Password: "correct horse battery", Role: auth.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	kobo, _, err := store.CreateAppPassword(ctx, u.ID, auth.AppKindKobo, "my kobo", nil)
	if err != nil {
		t.Fatal(err)
	}
	opds, _, err := store.CreateAppPassword(ctx, u.ID, auth.AppKindOPDS, "my reader", nil)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	p := mediatest.Write(t, dir, "a.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Dune"}))
	if _, err := ts.db.Exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'novels', ?, 'book')`, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.db.Exec(`INSERT INTO books (id, library_id, path, format, title, size_bytes, mtime) VALUES (1, 1, ?, 'epub', 'Dune', 1, 1)`, p); err != nil {
		t.Fatal(err)
	}

	get := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/kobo/"+token+"/v1/library/sync", nil)
		rec := httptest.NewRecorder()
		ts.h.ServeHTTP(rec, req)
		return rec
	}
	rec := get(kobo)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync: %d %s", rec.Code, rec.Body)
	}
	var items []map[string]map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, it := range items {
		if _, ok := it["NewEntitlement"]; ok {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("want 1 new entitlement, got %d: %s", found, rec.Body)
	}
	if rec := get("wrong-token"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", rec.Code)
	}
	if rec := get(opds); rec.Code != http.StatusUnauthorized {
		t.Fatalf("OPDS secret: %d", rec.Code)
	}
}

func TestKoboSyncedBooksGoWithAppPassword(t *testing.T) {
	f := newKoboFixture(t)
	f.exec(`INSERT INTO kobo_synced_books (app_password_id, book_id, last_modified) VALUES (7, 1, 'x'), (7, 2, 'x')`)
	f.exec(`DELETE FROM app_passwords WHERE id = 7`)
	var n int
	if err := f.api.db.QueryRow(`SELECT COUNT(*) FROM kobo_synced_books`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows left: %d, %v", n, err)
	}
}
