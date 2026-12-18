package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPAHandler(t *testing.T) {
	dist := fstest.MapFS{
		"index.html":        {Data: []byte("<html>index</html>")},
		"assets/app-NEW.js": {Data: []byte("console.log(1)")},
	}
	h := spaHandler(dist)
	cases := []struct {
		path   string
		status int
		body   string
	}{
		{"/assets/app-NEW.js", http.StatusOK, "console.log(1)"},
		{"/assets/ReaderPage-OLD.js", http.StatusNotFound, ""},
		{"/assets/ReaderPage-OLD.css", http.StatusNotFound, ""},
		{"/read/5", http.StatusOK, "<html>index</html>"},
		{"/series/3", http.StatusOK, "<html>index</html>"},
		{"/", http.StatusOK, "<html>index</html>"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		if rec.Code != c.status {
			t.Errorf("%s: status %d, want %d", c.path, rec.Code, c.status)
		}
		if c.body != "" && !strings.Contains(rec.Body.String(), c.body) {
			t.Errorf("%s: body %q, want %q", c.path, rec.Body.String(), c.body)
		}
	}
}
