package scrape_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/scrape"
)

const page = `<html><body><div id="a" class="x y"><span>von</span><a href="/author/1">J.K. Rowling</a><p>One</p><p>Two <b>b</b>c</p>
<script>var x = "not text"</script></div><div id="b" data-testid="category-chip-1">Fantasy</div></body></html>`

func TestFindAndText(t *testing.T) {
	doc, err := scrape.Parse([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	a := scrape.Find(doc, scrape.ID("a"), scrape.Class("y x"))
	if a == nil || scrape.Find(doc, scrape.Class("z")) != nil {
		t.Fatal("class matching")
	}
	if got := scrape.Text(a); got != "vonJ.K. Rowling One Two bc" {
		t.Errorf("Text %q", got)
	}
	if got := scrape.TextParts(a); strings.Join(got, "|") != "von|J.K. Rowling|One|Two|b|c" {
		t.Errorf("TextParts %q", got)
	}
	if n := scrape.FindAll(doc, scrape.AttrPrefix("data-testid", "category-chip-")); len(n) != 1 {
		t.Errorf("prefix: %d", len(n))
	}
	if n := scrape.FindAll(a, scrape.Tag("a"), scrape.AttrContains("href", "/author/")); len(n) != 1 || scrape.Attr(n[0], "href") != "/author/1" {
		t.Errorf("attr contains")
	}
	if scrape.Find(nil, scrape.Tag("a")) != nil || scrape.Text(nil) != "" || scrape.InnerHTML(nil) != "" {
		t.Error("nil node")
	}
	if got := scrape.InnerHTML(scrape.Find(doc, scrape.ID("b"))); got != "Fantasy" {
		t.Errorf("InnerHTML %q", got)
	}
	if got := scrape.Clean("Herausgeber ‏ : ‎ Carlsen "); got != "Herausgeber : Carlsen" {
		t.Errorf("Clean %q", got)
	}
}

func TestDate(t *testing.T) {
	for in, want := range map[string]string{
		"21. Juli 1998": "1998-07-21", "8. Dez. 2015": "2015-12-08", "July 21, 1998": "1998-07-21", "Jul 21, 1998": "1998-07-21",
		"June 2020": "2020-06", "März 2019": "2019-03", "1. März 2019": "2019-03-01", "2015-12-08": "2015-12-08",
		"Erschienen 2001": "2001", "": "", "31. Foo 2000": "2000",
	} {
		if got := scrape.Date(in); got != want {
			t.Errorf("Date(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLanguageAndSizes(t *testing.T) {
	for in, want := range map[string]string{"Deutsch": "de", "German": "de", "Englisch": "en", "de": "de", "Klingonisch": ""} {
		if got := scrape.Language(in); got != want {
			t.Errorf("Language(%q) = %q", in, got)
		}
	}
	if got := scrape.StripSize("https://m.media-amazon.com/images/I/A1tq._AC_UY218_.jpg"); got != "https://m.media-amazon.com/images/I/A1tq.jpg" {
		t.Errorf("StripSize %q", got)
	}
	if got := scrape.StripSize("https://i.gr-assets.com/books/6693._SX50_.jpg"); got != "https://i.gr-assets.com/books/6693.jpg" {
		t.Errorf("StripSize %q", got)
	}
	if got := scrape.StripSize("https://x/y.jpg"); got != "https://x/y.jpg" {
		t.Errorf("StripSize %q", got)
	}
}

func TestBlockedIsTemporaryWithPause(t *testing.T) {
	err := scrape.Blocked("Amazon", "captcha", 6*time.Hour)
	var rl *metadata.RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter != 6*time.Hour || !metadata.IsTemporary(err) || !strings.Contains(err.Error(), "Amazon: captcha") {
		t.Errorf("%v", err)
	}
	if f := scrape.PauseOnForbidden(time.Hour); f(403, nil, time.Now()) != time.Hour || f(500, nil, time.Now()) != 0 {
		t.Error("PauseOnForbidden")
	}
}
