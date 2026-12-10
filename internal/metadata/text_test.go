package metadata_test

import (
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestPlainText(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"empty", "", ""},
		{"plain", "  Just   text \n with a wrapped line.  ", "Just text with a wrapped line."},
		{"paragraphs", "<p>First <b>bold</b> one.</p><p>Second &amp; last.</p>", "First bold one.\n\nSecond & last."},
		{"breaks", "Line one<br>Line two<br/><br />Line three", "Line one\n\nLine two\n\nLine three"},
		{"entities", "Tom&#39;s &quot;Hobbit&quot; &lt;3 &nbsp;you", "Tom's \"Hobbit\" <3 you"},
		{"blank lines kept", "One.\n\nTwo.\n\n\n\nThree.", "One.\n\nTwo.\n\nThree."},
		{"list", "Includes:<ul><li>Map</li><li>Index</li></ul>After.", "Includes:\n\n- Map\n- Index\n\nAfter."},
		{"script and comment", "A<!-- x --><script>alert(1)</script>B", "AB"},
		{"crlf", "A\r\n\r\nB", "A\n\nB"},
		{"non-markup angle", "5 < 6 and 7 > 3", "5 < 6 and 7 > 3"},
	} {
		if got := metadata.PlainText(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestExcerpt(t *testing.T) {
	if got := metadata.Excerpt("short", 10); got != "short" {
		t.Fatal(got)
	}
	if got := metadata.Excerpt("one two three four five", 14); got != "one two three…" {
		t.Fatal(got)
	}
}

func TestLanguageCode(t *testing.T) {
	for in, want := range map[string]string{"ger": "de", "deu": "de", "de": "de", "DE": "de", "eng": "en", "fre": "fr", "/languages/jpn": "ja",
		"German": "de", "zxx": "", "": "", "xx-unknown": "", "de-DE": "de", "mul": ""} {
		if got := metadata.LanguageCode(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
