package applebooks_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/applebooks"
)

// The fixtures follow the documented shape of the iTunes Search API; they were NOT captured live
// (no network access where they were written), so field names are unverified against the real service.
func newServer(t *testing.T) (*httptest.Server, *[]string) {
	var mu sync.Mutex
	var reqs []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reqs = append(reqs, r.URL.String())
		mu.Unlock()
		name := "search.json"
		if r.URL.Path == "/lookup" {
			name = "lookup_id.json"
			if r.URL.Query().Get("isbn") == "0000000000" || r.URL.Query().Get("id") == "7" {
				_, _ = w.Write([]byte(`{"resultCount":0,"results":[]}`))
				return
			}
		}
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(s.Close)
	return s, &reqs
}

func TestSearchBookByTitle(t *testing.T) {
	s, reqs := newServer(t)
	p := applebooks.New(metadatatest.Client("applebooks"), s.URL)
	got, err := p.SearchBook(context.Background(), metadata.Query{Title: "Der Hobbit", Authors: []string{"Tolkien"}, Language: "de"})
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	c := got[0]
	if c.ExternalID != "1234567890" || c.Title != "Der Hobbit" || c.Year != 2012 || len(c.Authors) != 1 || c.Authors[0] != "J.R.R. Tolkien" ||
		c.CoverURL != "https://is1-ssl.mzstatic.com/image/thumb/Publication116/v4/aa/bb/cc/x.jpg/1400x1400bb.jpg" || !strings.HasPrefix(c.URL, "https://books.apple.com/") {
		t.Errorf("%+v", c)
	}
	if got[1].Year != 0 || got[1].CoverURL != "" || len(got[1].Authors) != 0 {
		t.Errorf("%+v", got[1])
	}
	if len(*reqs) != 1 || !strings.Contains((*reqs)[0], "entity=ebook") || !strings.Contains((*reqs)[0], "country=de") || !strings.Contains((*reqs)[0], "term=Der+Hobbit+Tolkien") {
		t.Errorf("%v", *reqs)
	}
}

func TestSearchBookByISBN(t *testing.T) {
	s, reqs := newServer(t)
	p := applebooks.New(metadatatest.Client("applebooks"), s.URL)
	got, err := p.SearchBook(context.Background(), metadata.Query{ISBN: "978-0-261-10221-7", Title: "x", Language: "en"})
	if err != nil || len(got) != 1 || got[0].ISBNs[0] != "9780261102217" {
		t.Fatalf("%+v %v", got, err)
	}
	if !strings.HasPrefix((*reqs)[0], "/lookup?") || !strings.Contains((*reqs)[0], "country=us") {
		t.Errorf("%v", *reqs)
	}
}

func TestGetBook(t *testing.T) {
	s, _ := newServer(t)
	p := applebooks.New(metadatatest.Client("applebooks"), s.URL)
	b, err := p.GetBook(context.Background(), "1234567890")
	if err != nil || b.Title != "Der Hobbit" || b.ReleaseDate != "2012-11-12" || len(b.CoverURLs) != 1 || b.Summary != "" {
		t.Fatalf("%+v %v", b, err)
	}
	if _, err := p.GetBook(context.Background(), "7"); err == nil {
		t.Error("an unknown ID must not be found")
	}
	if _, err := p.GetBook(context.Background(), "../x"); err == nil {
		t.Error("bad ID")
	}
}

func TestInfo(t *testing.T) {
	i := applebooks.Info()
	if i.RequiresCredentials || !i.DefaultEnabled || !i.Supports(metadata.MediaBook) || i.Supports(metadata.MediaManga) {
		t.Fatalf("%+v", i)
	}
}
