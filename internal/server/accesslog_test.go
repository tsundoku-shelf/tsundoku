package server

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRedactURI(t *testing.T) {
	cases := map[string]string{
		"/kobo/abc123/v1/library/sync": "/kobo/[redacted]/v1/library/sync",
		"/kobo/abc":                    "/kobo/[redacted]",
		"/kobo/":                       "/kobo/[redacted]",
		"/kobo/abc/":                   "/kobo/[redacted]/",
		"/api/v1/books":                "/api/v1/books",
		"/api/v1/kobo/x":               "/api/v1/kobo/x",
		"/koboX/abc":                   "/koboX/abc",
		"/a?code=x&state=y&flag":       "/a?code=[redacted]&state=[redacted]&flag",
		"/a?":                          "/a?",
		"/a?k=":                        "/a?k=[redacted]",
		"/a?k=v#frag":                  "/a?k=[redacted]",
		"/kobo/tok/v1/x?a=b":           "/kobo/[redacted]/v1/x?a=[redacted]",
	}
	for in, want := range cases {
		if got := redactURI(in); got != want {
			t.Errorf("redactURI(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAccessLogRedacts(t *testing.T) {
	var buf bytes.Buffer
	h := newAccessLog(log.New(&buf, "", 0), true)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest("GET", "/kobo/SECRETTOKEN/v1/library/sync?code=SECRETCODE", nil)
	h.ServeHTTP(httptest.NewRecorder(), req)
	out := buf.String()
	if strings.Contains(out, "SECRETTOKEN") || strings.Contains(out, "SECRETCODE") {
		t.Errorf("secret leaked in log: %q", out)
	}
	if !strings.Contains(out, "/kobo/[redacted]/v1/library/sync?code=[redacted]") {
		t.Errorf("redacted URI missing in log: %q", out)
	}
}
