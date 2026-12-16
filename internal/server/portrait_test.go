package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

func portraitPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func (e *searchEnv) send(user, method, path, field string, data []byte) *httptest.ResponseRecorder {
	e.t.Helper()
	var body bytes.Buffer
	ct := ""
	if method == "POST" && field != "" {
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile(field, "x.bin")
		_, _ = fw.Write(data)
		_ = mw.Close()
		ct = mw.FormDataContentType()
	}
	req := httptest.NewRequest(method, path, &body)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *searchEnv) librarian() {
	e.users["librarian"] = &auth.User{ID: 4, Username: "librarian", Role: auth.RoleLibrarian}
	e.exec(`INSERT INTO users (id, username, password_hash, role) VALUES (4, 'librarian', 'x', 'librarian')`)
	e.exec(`INSERT INTO user_libraries (user_id, library_id) VALUES (4, 1)`)
}

// Upload, serve, list, remove: the portrait is only served to users who see a work of the author, only librarians change it,
// and an upload is validated by decoding it.
func TestAuthorPortraitUploadServeRemove(t *testing.T) {
	e := newSearchEnv(t)
	e.librarian()
	// Author 1 (Funke) has series 1 in the manga library; author 2 (Herbert) only a volume in the novels library the reader cannot see.
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (4, 2, 'author') ON CONFLICT DO NOTHING`)

	// No portrait yet: 404, and null in the author's details and in the list.
	if rec := e.send("reader", "GET", "/authors/1/portrait", "", nil); rec.Code != 404 {
		t.Fatalf("no portrait = %d", rec.Code)
	}
	var detail struct {
		Author struct {
			PortraitURL *string `json:"portrait_url"`
		} `json:"author"`
	}
	e.get("reader", "/authors/1", &detail)
	if detail.Author.PortraitURL != nil {
		t.Errorf("portrait_url = %v", *detail.Author.PortraitURL)
	}

	// Readers cannot upload.
	if rec := e.send("reader", "POST", "/authors/1/portrait", "file", portraitPNG(300, 400)); rec.Code != 403 {
		t.Fatalf("reader upload = %d", rec.Code)
	}
	// Not an image, not an image with the right field, too many pixels.
	if rec := e.send("librarian", "POST", "/authors/1/portrait", "file", []byte("<html>no</html>")); rec.Code != 415 {
		t.Errorf("text upload = %d: %s", rec.Code, rec.Body)
	}
	if rec := e.send("librarian", "POST", "/authors/1/portrait", "other", portraitPNG(30, 40)); rec.Code != 400 {
		t.Errorf("wrong field = %d", rec.Code)
	}
	if rec := e.send("librarian", "POST", "/authors/1/portrait", "file", bytes.Repeat([]byte{0}, portraitMaxBytes+10)); rec.Code != 413 {
		t.Errorf("huge upload = %d", rec.Code)
	}
	// An author the librarian does not see a work of.
	if rec := e.send("librarian", "POST", "/authors/2/portrait", "file", portraitPNG(30, 40)); rec.Code != 404 {
		t.Errorf("unseen author = %d", rec.Code)
	}

	rec := e.send("librarian", "POST", "/authors/1/portrait", "file", portraitPNG(900, 1200))
	if rec.Code != 200 {
		t.Fatalf("upload = %d: %s", rec.Code, rec.Body)
	}
	var st struct {
		URL    string `json:"portrait_url"`
		Source string `json:"portrait_source"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.Source != "upload" || st.URL == "" {
		t.Fatalf("%s", rec.Body)
	}
	img, err := os.ReadFile(library.AuthorPortraitPath(e.data, 1))
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(img)); err != nil || cfg.Width != library.PortraitWidth || cfg.Height != 533 {
		t.Errorf("stored %v %v", cfg, err)
	}

	// Served with the version in the address; shown in details and list.
	rec = e.send("reader", "GET", strings.TrimPrefix(st.URL, "/api/v1"), "", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Header().Get("Cache-Control") == "" {
		t.Fatalf("serve = %d %v", rec.Code, rec.Header())
	}
	e.get("reader", "/authors/1", &detail)
	if detail.Author.PortraitURL == nil || *detail.Author.PortraitURL != st.URL {
		t.Errorf("details: %v", detail.Author.PortraitURL)
	}
	var list struct {
		Items []struct {
			ID          int64   `json:"id"`
			PortraitURL *string `json:"portrait_url"`
		} `json:"items"`
	}
	e.get("reader", "/libraries/1/authors", &list)
	found := false
	for _, a := range list.Items {
		if a.ID == 1 {
			found = a.PortraitURL != nil && *a.PortraitURL == st.URL
		}
	}
	if !found {
		t.Errorf("list: %+v", list.Items)
	}
	// Visibility: the kid sees the series too, but the portrait of an author whose works the user cannot see is a 404, as is no session.
	e.exec(`UPDATE authors SET image_source = 'upload', image_version = 9 WHERE id = 2`)
	if err := os.MkdirAll(e.data+"/covers/authors", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(library.AuthorPortraitPath(e.data, 2), img, 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := e.send("reader", "GET", "/authors/2/portrait?v=9", "", nil); rec.Code != 404 {
		t.Errorf("unseen author's portrait = %d", rec.Code)
	}
	if rec := e.send("admin", "GET", "/authors/2/portrait?v=9", "", nil); rec.Code != 200 {
		t.Errorf("admin = %d", rec.Code)
	}
	if rec := e.send("", "GET", strings.TrimPrefix(st.URL, "/api/v1"), "", nil); rec.Code != 401 {
		t.Errorf("no session = %d", rec.Code)
	}

	// Remove: gone, locked against lookups.
	if rec := e.send("reader", "DELETE", "/authors/1/portrait", "", nil); rec.Code != 403 {
		t.Errorf("reader delete = %d", rec.Code)
	}
	if rec := e.send("librarian", "DELETE", "/authors/1/portrait", "", nil); rec.Code != 200 {
		t.Fatalf("delete = %d", rec.Code)
	}
	if _, err := os.Stat(library.AuthorPortraitPath(e.data, 1)); err == nil {
		t.Error("file still there")
	}
	var locked bool
	_ = e.db.QueryRow(`SELECT image_locked FROM authors WHERE id = 1`).Scan(&locked)
	if !locked {
		t.Error("not locked")
	}
	if rec := e.send("reader", "GET", strings.TrimPrefix(st.URL, "/api/v1"), "", nil); rec.Code != 404 {
		t.Errorf("after delete = %d", rec.Code)
	}
	// Re-fetch unlocks (and, without providers, simply leaves none).
	if rec := e.send("librarian", "POST", "/authors/1/portrait/refetch", "", nil); rec.Code != 200 {
		t.Fatalf("refetch = %d", rec.Code)
	}
	_ = e.db.QueryRow(`SELECT image_locked FROM authors WHERE id = 1`).Scan(&locked)
	if locked {
		t.Error("still locked")
	}
}

// A librarian restricted to one library may not replace, remove or re-fetch the portrait of an author who also has works in
// a library they cannot access (authors are global).
func TestAuthorPortraitSharedAuthorForbidden(t *testing.T) {
	e := newSearchEnv(t)
	e.librarian()
	// Author 1 is seen by the librarian (library 1); add a volume of author 1 in the library the librarian lacks.
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (4, 1, 'author') ON CONFLICT DO NOTHING`)
	for _, m := range []struct{ method, path, field string }{
		{"POST", "/authors/1/portrait", "file"},
		{"DELETE", "/authors/1/portrait", ""},
		{"POST", "/authors/1/portrait/refetch", ""},
	} {
		rec := e.send("librarian", m.method, m.path, m.field, portraitPNG(30, 40))
		if rec.Code != 403 || !strings.Contains(rec.Body.String(), "author_in_other_library") {
			t.Errorf("%s %s = %d: %s", m.method, m.path, rec.Code, rec.Body)
		}
	}
	if _, err := os.Stat(library.AuthorPortraitPath(e.data, 1)); err == nil {
		t.Error("portrait stored despite the refusal")
	}
}
