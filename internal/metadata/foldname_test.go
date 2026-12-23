package metadata_test

import (
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestFoldName(t *testing.T) {
	for in, want := range map[string]string{
		"  Frank   HERBERT ": "frank herbert",
		"J.R.R. Tolkien":     "j r r tolkien",
		"Zoë Brontë":         "zoe bronte",
		"Flann O'Brien":      "flann o brien", // unlike titles, an apostrophe separates
		"Simon & Kirby 2":    "simon kirby 2",
		"Jürgen Groß":        "jurgen groß", // no German transliteration
		"尾田 栄一郎":             "尾田 栄一郎",
		"ガ":                  "カ",
		"...":                "",
	} {
		if got := metadata.FoldName(in); got != want {
			t.Errorf("FoldName(%q) = %q, want %q", in, got, want)
		}
	}
}
