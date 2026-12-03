package library

import (
	"errors"
	"testing"
)

func fnum(v float64) *float64 { return &v }

func render(t *testing.T, tpl string, v Volume) string {
	t.Helper()
	p, err := ParseTemplate(tpl)
	if err != nil {
		t.Fatalf("%q: %v", tpl, err)
	}
	pl, _ := p.Render(v)
	return pl.Path(".epub")
}

func TestTemplateRender(t *testing.T) {
	full := Volume{Title: "Dune Messiah", Author: "Frank Herbert", Series: "Dune", Number: fnum(2), Year: 1969,
		Publisher: "Ace", Language: "en", ISBN: "9780441172696", SeriesYear: 1965}
	for _, c := range []struct {
		tpl  string
		v    Volume
		want string
	}{
		{"{author}/{series}/{number:00} - {title}", full, "Frank Herbert/Dune/02 - Dune Messiah.epub"},
		{"{AUTHOR}/{Series}/{Number:000} {Title}", full, "Frank Herbert/Dune/002 Dune Messiah.epub"},
		{"{author_sort}/{title} ({year})", full, "Herbert, Frank/Dune Messiah (1969).epub"},
		{"{publisher}/{language}/{isbn} {title}", full, "Ace/en/9780441172696 Dune Messiah.epub"},
		{"{series} ({series_year})/{title}", full, "Dune (1965)/Dune Messiah.epub"},
		// Padding keeps fractions.
		{"{number:00} {title}", Volume{Number: fnum(1.5), Title: "x"}, "01.5 x.epub"},
		{"{series}{number}", Volume{Series: "S", Number: fnum(12)}, "S12.epub"},
		{"{number:000} {title}", Volume{Number: fnum(7), Title: "Seven"}, "007 Seven.epub"},
		// Empty values collapse.
		{"{author}/{series}/{number:00} - {title}", Volume{Title: "Dune", Author: "Frank Herbert", Series: "Dune"}, "Frank Herbert/Dune/Dune.epub"},
		{"{author}/{title} ({year})", Volume{Title: "Dune", Author: "Frank Herbert"}, "Frank Herbert/Dune.epub"},
		{"{author}/{title} ({year})", Volume{Title: "Dune"}, "Dune.epub"},
		{"{author} - {series} - {title}", Volume{Title: "T", Author: "A"}, "A - T.epub"},
		{"{author} - {series} - {title}", Volume{Title: "T", Series: "S"}, "S - T.epub"},
		{"{author} - {series} - {title}", Volume{Title: "T"}, "T.epub"},
		{"{series} v{number:00}", Volume{Series: "Berserk"}, "Berserk.epub"},
		{"{series} v{number:00}", Volume{Number: fnum(3)}, "v03.epub"},
		{"{title} [{publisher}, {year}]", Volume{Title: "T", Publisher: "P"}, "T [P].epub"},
		{"{title} [{publisher}, {year}]", Volume{Title: "T", Year: 1999}, "T [1999].epub"},
		{"{title} [{publisher}, {year}]", Volume{Title: "T"}, "T.epub"},
		{"{title} (Special)", Volume{Title: "T"}, "T (Special).epub"},
		{"{series} ({series_year})/{series} #{number:000} ({year})", Volume{Series: "Saga", Number: fnum(7), Year: 2012}, "Saga (2012)/Saga #007 (2012).epub"},
		{"{series} ({series_year})/{series} #{number:000} ({year})", Volume{Series: "Saga"}, "Saga/Saga.epub"},
		// No empty folders, no leftovers.
		{"{publisher}/{author}/{title}", Volume{Title: "T", Author: "A"}, "A/T.epub"},
		{"{publisher}/{author}/{title}", Volume{Title: "T"}, "T.epub"},
		{"Books/{publisher}/{title}", Volume{Title: "T"}, "Books/T.epub"},
		// Unsafe values stay inside their folder.
		{"{author}/{title}", Volume{Title: "Who?", Author: "../A/B"}, "A B/Who.epub"},
		{"{author}/{title}", Volume{Title: "..", Author: "x"}, "x.epub"}, // handled below: no name
	} {
		got := render(t, c.tpl, c.v)
		if c.v.Title == ".." {
			if _, ok := mustParse(t, c.tpl).Render(c.v); ok {
				t.Errorf("%q with an empty name must not render", c.tpl)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%q %+v:\n got %q\nwant %q", c.tpl, c.v, got, c.want)
		}
	}
}

func mustParse(t *testing.T, s string) *Template {
	t.Helper()
	p, err := ParseTemplate(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTemplateEmptyNameIsNotRendered(t *testing.T) {
	if _, ok := mustParse(t, "{author}/{title}").Render(Volume{Author: "A"}); ok {
		t.Error("a folder alone is no file name")
	}
}

func TestTemplateAliasesNormalise(t *testing.T) {
	for in, want := range map[string]string{
		"{Autor}/{Serie}/{Nummer:00} - {Titel}":                       "{author}/{series}/{number:00} - {title}",
		"{Autor sortiert}/{autor_sortiert}/{Jahr} {Verlag} {Sprache}": "{author_sort}/{author_sort}/{year} {publisher} {language}{title}",
		"{AUTHOR}/{Title} ({Year})":                                   "{author}/{title} ({year})",
		"{ISBN} {Titel}":                                              "{isbn} {title}",
		"{Serie}/{Serie} #{Nummer:000} ({Jahr})":                      "{series}/{series} #{number:000} ({year})",
		"{ title }":                                                   "{title}",
		"{Serienjahr} {Titel}":                                        "{series_year} {title}",
	} {
		if in == "{Autor sortiert}/{autor_sortiert}/{Jahr} {Verlag} {Sprache}" {
			in += "{Titel}"
		}
		got, err := NormalizeTemplate(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
		// Canonical form is stable.
		if again, _ := NormalizeTemplate(got); again != got {
			t.Errorf("%q is not stable: %q", got, again)
		}
	}
	if got, err := NormalizeTemplate("  "); got != "" || err != nil {
		t.Errorf("blank is standard, got %q %v", got, err)
	}
}

func TestTemplateValidation(t *testing.T) {
	for tpl, code := range map[string]string{
		"{author}/{foo}":          "unknown_token",
		"{title}/{number:ab}":     "unknown_token",
		"{title:00}":              "unknown_token",
		"{number:0000000}{title}": "unknown_token",
		"{author}/{series}":       "missing_title",
		"{author}":                "missing_title",
		"{number}":                "missing_title",
		"/{title}":                "absolute_path",
		`C:\x\{title}`:            "absolute_path",
		"C:/{title}":              "absolute_path",
		`a\{title}`:               "absolute_path",
		"../{title}":              "parent_path",
		"{author}/../{title}":     "parent_path",
		"{author}//{title}":       "empty_segment",
		"{title}/":                "empty_segment",
		"{title":                  "unclosed_brace",
		"title}":                  "unclosed_brace",
		"":                        "empty",
	} {
		_, err := ParseTemplate(tpl)
		var te *TemplateError
		if !errors.As(err, &te) {
			t.Errorf("%q: want an error, got %v", tpl, err)
			continue
		}
		if te.Code != code {
			t.Errorf("%q: code %q, want %q (%s)", tpl, te.Code, code, te.Msg)
		}
	}
	for _, ok := range []string{"{title}", "{series}{number}", "{series} {number:00}", "{author}/{series}/{number} {title}", "A.B/{title}"} {
		if _, err := ParseTemplate(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
}

// The default templates, written out, name files like Place does.
func TestDefaultTemplatesEqualPlace(t *testing.T) {
	titles := []string{"Dune", "Dune Messiah", "Who?", "A/B: C", "  Spaces  ", "Ünïcode Title", "Ends."}
	authors := []string{"Frank Herbert", "A/B", "Ünal Özdemir", ""}
	series := []string{"", "Dune", "Saga: Vol", "x?"}
	numbers := []*float64{nil, fnum(1), fnum(2), fnum(1.5), fnum(12), fnum(100), fnum(0)}
	years := []int{0, 1965, 2012}
	for _, kind := range []Kind{KindBook, KindManga, KindComic} {
		with, without := DefaultTemplates(kind)
		tw, tn := mustParse(t, with), mustParse(t, without)
		n := 0
		for _, title := range titles {
			for _, au := range authors {
				for _, se := range series {
					for _, nu := range numbers {
						for _, y := range years {
							v := Volume{Title: title, Author: au, Series: se, Number: nu, Year: y}
							if kind != KindBook {
								v.Author = ""
							} else if au == "" {
								continue // Place ignores the series of an author-less book; the template cannot
							}
							if kind != KindBook && se == "" && title == "" {
								continue
							}
							want := Place(kind, v)
							tpl := tn
							if se != "" {
								tpl = tw
							}
							got, ok := tpl.Render(v)
							if want.Name == "" {
								if ok {
									t.Errorf("%v %+v: Place has no name but the template says %+v", kind, v, got)
								}
								continue
							}
							n++
							if got != want {
								t.Errorf("%v %+v:\n tpl %+v\nplace %+v", kind, v, got, want)
							}
						}
					}
				}
			}
		}
		if n < 100 {
			t.Errorf("%v: only %d cases", kind, n)
		}
	}
}

func TestNamerStandardIsPlace(t *testing.T) {
	n, err := NewNamer(KindBook, "", "")
	if err != nil || !n.IsDefault() {
		t.Fatal(err)
	}
	for _, v := range []Volume{
		{Title: "Dune", Author: "Frank Herbert", Year: 1965},
		{Title: "Dune Messiah", Author: "Frank Herbert", Series: "Dune", Number: fnum(2)},
		{Title: "Loose", Series: "S", Number: fnum(1)}, // no author: Place drops the series
	} {
		if got, want := n.Place(v), Place(KindBook, v); got != want {
			t.Errorf("%+v: %+v, want %+v", v, got, want)
		}
	}
	// One custom template: the other case stays standard.
	n, _ = NewNamer(KindBook, "{series}/{number:00} {title}", "")
	v := Volume{Title: "Dune", Author: "Frank Herbert", Year: 1965}
	if got := n.Place(v); got != Place(KindBook, v) {
		t.Errorf("series-less books keep the standard: %+v", got)
	}
	if got := n.Place(Volume{Title: "Messiah", Series: "Dune", Number: fnum(2)}); got.Path(".epub") != "Dune/02 Messiah.epub" {
		t.Errorf("custom: %q", got.Path(".epub"))
	}
	if _, err := NewNamer(KindBook, "{foo}", ""); err == nil {
		t.Error("an invalid stored template must be reported")
	}
}

func TestComicSeriesYearFolder(t *testing.T) {
	// Place: the folder uses the series year, the name the issue year.
	got := Place(KindComic, Volume{Title: "Saga", Number: fnum(7), Year: 2013, SeriesYear: 2012}).Path(".cbz")
	if want := "Saga (2012)/Saga #007 (2013).cbz"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
