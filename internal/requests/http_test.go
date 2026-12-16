package requests

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSameOrigin(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"http://host:8080", "http://host:8080/sub/path", true},
		{"http://Host:8080", "http://host:8080", true},
		{"http://host", "http://host:80", true},
		{"https://host", "https://host:443/x", true},
		{"http://host:80", "https://host:443", false},
		{"http://host", "https://host", false},
		{"http://host:8080", "http://host:8081", false},
		{"http://host", "http://other", false},
		{"http://host", "http://host.evil.example", false},
		{"", "http://host", false},
		{"http://host", "not a url", false},
		{"", "", false},
	}
	for _, c := range cases {
		if got := SameOrigin(c.a, c.b); got != c.want {
			t.Errorf("SameOrigin(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestRedirectToOtherHostDropsKey(t *testing.T) {
	var gotKey, gotBody atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "" {
			gotKey.Add(1)
		}
		gotBody.Add(1)
	}))
	defer other.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/steal?apikey=secret", http.StatusTemporaryRedirect)
	}))
	defer first.Close()

	tr := &transport{hc: newHTTPClient(false)}
	h := http.Header{"X-Api-Key": {"secret"}}
	for _, body := range [][]byte{nil, []byte("password=secret")} {
		method := http.MethodGet
		if body != nil {
			method = http.MethodPost
		}
		_, err := tr.do(context.Background(), method, first.URL+"/api", h, body)
		if err == nil || !strings.Contains(err.Error(), "redirected to another address") {
			t.Fatalf("want redirect error, got %v", err)
		}
		if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "steal") {
			t.Errorf("error leaks the target: %v", err)
		}
	}
	if gotKey.Load() != 0 || gotBody.Load() != 0 {
		t.Errorf("the second server was reached (%d requests, %d with key)", gotBody.Load(), gotKey.Load())
	}
}

func TestRedirectSameOriginAllowed(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a" {
			http.Redirect(w, r, srv.URL+"/b", http.StatusFound)
			return
		}
		if r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	tr := &transport{hc: newHTTPClient(false)}
	res, err := tr.do(context.Background(), http.MethodGet, srv.URL+"/a", http.Header{"X-Api-Key": {"k"}}, nil)
	if err != nil || res.Status != 200 {
		t.Fatalf("got %v, %v", res, err)
	}
}
