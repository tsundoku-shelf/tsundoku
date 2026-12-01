package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/Jeansy91/tsundoku/internal/db"
)

func TestHealthAndSPAFallback(t *testing.T) {
	conn, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	dist := fstest.MapFS{"index.html": {Data: []byte("<html>tsundoku</html>")}}
	h := New(conn, dist)

	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/v1/health", http.StatusOK},
		{"/", http.StatusOK},
		{"/library/42", http.StatusOK}, // client-side route -> index.html
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.want {
			t.Errorf("%s: got %d, want %d", tc.path, rec.Code, tc.want)
		}
	}
}
