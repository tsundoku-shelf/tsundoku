package library

import (
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

func TestParsePathGroupingFolders(t *testing.T) {
	for _, tc := range []struct {
		rel                       string
		author, series, seriesDir string
	}{
		{"_oneshots/Angie Thomas/On the Come Up.epub", "Angie Thomas", "Angie Thomas", "Angie Thomas"}, // series is cleared by the author check
		{"_oneshots/Angie Thomas.epub", "_oneshots", "", ""},
		{"_misc/Terry Pratchett/Discworld/01 - Guards.epub", "Terry Pratchett", "Discworld", "Terry Pratchett/Discworld"},
		{"Terry Pratchett/Discworld/01 - Guards.epub", "Terry Pratchett", "Discworld", "Terry Pratchett/Discworld"},
		{"Terry Pratchett/Good Omens.epub", "Terry Pratchett", "", ""},
	} {
		pi := parsePath(KindBook, tc.rel)
		if pi.Author != tc.author {
			t.Errorf("%q: author %q, want %q", tc.rel, pi.Author, tc.author)
		}
		if tc.rel == "_oneshots/Angie Thomas/On the Come Up.epub" {
			// Without metadata the single folder is the author; no series is derived.
			if pi.Series != "" || pi.SeriesDir != "" {
				t.Errorf("%q: %+v", tc.rel, pi)
			}
			continue
		}
		if pi.Series != tc.series || pi.SeriesDir != tc.seriesDir {
			t.Errorf("%q: series %q dir %q, want %q %q", tc.rel, pi.Series, pi.SeriesDir, tc.series, tc.seriesDir)
		}
	}
}

func TestReconcileAuthors(t *testing.T) {
	people := func(n ...string) []media.Person {
		var out []media.Person
		for _, s := range n {
			out = append(out, media.Person{Name: s, Role: "author"})
		}
		return out
	}
	for _, tc := range []struct {
		name, rel string
		authors   []media.Person
		author    string
		series    string
	}{
		{"misc group", "Misc/Angie Thomas/On the Come Up.epub", people("Angie Thomas"), "Angie Thomas", ""},
		{"author twice", "Rick Riordan/Rick Riordan/05.5 - Greek Heroes.epub", people("Rick Riordan"), "Rick Riordan", ""},
		{"sorted form", "_oneshots/Tolkien, J.R.R./The Hobbit.epub", people("J. R. R. Tolkien"), "Tolkien, J.R.R.", ""},
		{"second creator", "Misc/Rick Riordan/Gods.epub", people("John Rocco", "Rick Riordan"), "Rick Riordan", ""},
		{"real series", "Terry Pratchett/Discworld/01 - Guards.epub", people("Terry Pratchett"), "Terry Pratchett", "Discworld"},
		{"no authors", "Misc/Angie Thomas/Title.epub", nil, "Misc", "Angie Thomas"},
	} {
		pi := parsePath(KindBook, tc.rel)
		pi.reconcileAuthors(KindBook, tc.authors)
		if pi.Author != tc.author || pi.Series != tc.series || (tc.series == "" && (pi.SeriesDir != "" || pi.Number != nil)) {
			t.Errorf("%s: %+v", tc.name, pi)
		}
	}
}

func TestSafeNameEndings(t *testing.T) {
	for in, want := range map[string]string{
		"Garen: First Shield":            "Garen꞉ First Shield",
		"Trailing comma,":                "Trailing comma",
		"Dash -":                         "Dash",
		"Title (Das Grundlagenbuch für,": "Title",
		"Keep (this) one":                "Keep (this) one",
		"Who Am I?":                      "Who Am I？",
		"Ends with colon:":               "Ends with colon",
		"Open [bracket and: ":            "Open",
		"a   b  \\ c":                    "a b ⧵ c",
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("wort ", 40)
	got := SafeName(long)
	if len([]rune(got)) > 120 || strings.HasSuffix(got, " ") || !strings.HasSuffix(got, "wort") {
		t.Errorf("long: %q", got)
	}
}

func TestTitleNameDropsLongSubtitles(t *testing.T) {
	long := "Breifrei oder Löffel: Das Grundlagenbuch für den Beikoststart, mit vielen Rezepten und Tipps für Eltern"
	for in, want := range map[string]string{
		"Short: Subtitle": "Short꞉ Subtitle",
		long:              "Breifrei oder Löffel",
		"Der lange Titel - Ein sehr langer Untertitel, der über das Limit hinausgeht und nicht endet, nie":  "Der lange Titel",
		"Ein langer Titel：Mit fullwidth Untertitel, der weit über das erlaubte Limit hinausgeht und weiter": "Ein langer Titel",
	} {
		if got := TitleName(in); got != want {
			t.Errorf("TitleName(%q) = %q, want %q", in, got, want)
		}
	}
	// No subtitle: cut at a word boundary, never with dangling punctuation.
	noSub := strings.Repeat("Wörterbuch, ", 12)
	got := TitleName(noSub)
	if strings.HasSuffix(got, ",") || len([]rune(got)) > 120 {
		t.Errorf("no subtitle: %q", got)
	}
}
