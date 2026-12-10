package metadata_test

import (
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestParseTitle(t *testing.T) {
	f := func(n float64) *float64 { return &n }
	for _, c := range []struct {
		in   string
		want string
		vol  *float64
		year int
	}{
		{"Berserk v01", "Berserk", f(1), 0},
		{"Berserk v03 (2019) [Digital]", "Berserk", f(3), 2019},
		{"One Piece Vol. 12", "One Piece", f(12), 0},
		{"Fullmetal Alchemist Volume 4", "Fullmetal Alchemist", f(4), 0},
		{"Die Känguru-Chroniken Band 2", "Die Känguru-Chroniken", f(2), 0},
		{"Astérix Tome 7", "Astérix", f(7), 0},
		{"Saga #54 (2018)", "Saga", f(54), 2018},
		{"Berserk v03 Deluxe", "Berserk", f(3), 0},
		{"Fahrenheit 451", "Fahrenheit 451", nil, 0},
		{"No. 6", "No. 6", nil, 0},
		{"Terry Pratchett", "Terry Pratchett", nil, 0},
	} {
		got := metadata.ParseTitle(c.in)
		if got.Title != c.want || got.Year != c.year || (got.Volume == nil) != (c.vol == nil) ||
			(c.vol != nil && *got.Volume != *c.vol) {
			t.Errorf("ParseTitle(%q) = %+v, want %q vol=%v year=%d", c.in, got, c.want, c.vol, c.year)
		}
	}
}

func TestNormalizeTitle(t *testing.T) {
	same := [][]string{
		{"The Hobbit", "Hobbit, The", "hobbit", "THE  HOBBIT!"},
		{"Der Herr der Ringe", "Herr der Ringe, Der", "Herr der Ringe Band 1"},
		{"Müller & Söhne", "Mueller and Soehne", "Müller and Söhne"},
		{"Straße der Helden", "Strasse der Helden", "STRASSE DER HELDEN (2020)"},
		{"Die Känguru-Chroniken", "Die Kaenguru Chroniken", "Känguru Chroniken"},
		{"Café Noir", "Cafe Noir"},
		{"Don't Look", "Dont Look"},
		{"Yotsuba&!", "Yotsuba and", "yotsuba and  "},
		{"Berserk v01", "Berserk", "Berserk Vol. 1", "Berserk (2019)"},
		{"進撃の巨人", "進撃の巨人 v01"},
	}
	for _, group := range same {
		want := metadata.NormalizeTitle(group[0])
		if want == "" {
			t.Errorf("NormalizeTitle(%q) is empty", group[0])
		}
		for _, s := range group[1:] {
			if got := metadata.NormalizeTitle(s); got != want {
				t.Errorf("NormalizeTitle(%q) = %q, want %q (like %q)", s, got, want, group[0])
			}
		}
	}
	if a, b := metadata.NormalizeTitle("かぐや様"), metadata.NormalizeTitle("かくや様"); a == b {
		t.Errorf("dakuten must stay: %q == %q", a, b)
	}
	if got := metadata.NormalizeTitle("A"); got != "a" {
		t.Errorf("a single article stays: %q", got)
	}
}

func TestTitleSimilarity(t *testing.T) {
	for _, c := range []struct {
		a, b     string
		min, max float64
	}{
		{"Shingeki no Kyojin", "Shingeki no Kyojin v01", 1, 1},
		{"Shōnen Jump", "Shonen Jump", 1, 1},
		{"Yūsha no Kenkyū", "Yuusha no Kenkyuu", 0.95, 1},
		{"Ōoku", "Ooku", 0.95, 1},
		{"Berserk", "Berserk Deluxe Edition", 0.8, 0.9},
		{"Berserk", "Bersek", 0.9, 1},
		{"Harry Potter und der Stein der Weisen", "Harry Potter und der Stein der Weisen (Band 1)", 1, 1},
		{"Harry Potter und der Stein der Weisen", "Harry Potter und die Kammer des Schreckens", 0, 0.8},
		{"Naruto", "Bleach", 0, 0.6},
		{"one piece", "ONE PIECE", 1, 1},
		{"Kaguya-sama: Love Is War", "Love Is War: Kaguya-sama", 0.9, 1},
	} {
		got := metadata.TitleSimilarity(c.a, c.b)
		if got < c.min || got > c.max {
			t.Errorf("TitleSimilarity(%q, %q) = %.3f, want %.2f..%.2f", c.a, c.b, got, c.min, c.max)
		}
	}
}

func TestNormalizeISBN(t *testing.T) {
	for in, want := range map[string]string{
		"978-3-16-148410-0":    "9783161484100",
		"ISBN 9783161484100":   "9783161484100",
		"3-16-148410-X":        "9783161484100",
		"0-306-40615-2":        "9780306406157",
		"080442957X":           "9780804429573",
		"9783161484101":        "", // wrong check digit
		"12345":                "",
		"":                     "",
		"978-3-16-148410-0 !!": "",
	} {
		if got := metadata.NormalizeISBN(in); got != want {
			t.Errorf("NormalizeISBN(%q) = %q, want %q", in, got, want)
		}
	}
}
