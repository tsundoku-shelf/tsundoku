package library

import (
	"errors"
	"strings"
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

const (
	fgoFolder = "Fate/Grand Order -Epic of Remnant- Pseudo-Singularity III: The Stage of Carnage, Shimousa - Seven Duels of Swordmasters"
	fgoSafe   = "Fate／Grand Order -Epic of Remnant- Pseudo-Singularity III： The Stage of Carnage, Shimousa - Seven Duels of Swordmasters"
)

func TestTemplateLongFullwidthNameFitsBytes(t *testing.T) {
	long := strings.Repeat("／：", 100)
	got := cleanSegment(long + " end")
	if len(got) > maxSegmentBytes || got == "" {
		t.Errorf("%d bytes", len(got))
	}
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
		{"{author}/{title}", Volume{Title: "Who?", Author: "../A/B"}, "／A／B/Who？.epub"},
		{"{title}", Volume{Title: "CON"}, "CON_.epub"},
		{"{series} ({series_year})/{series} - {title}", Volume{Series: fgoFolder, Title: "Vol 1", SeriesYear: 2021}, fgoSafe + " (2021)/" + fgoSafe + " - Vol 1.epub"},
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
	n, err := NewNamer(KindBook, "", "", "")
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
	n, _ = NewNamer(KindBook, "{series}/{number:00} {title}", "", "")
	v := Volume{Title: "Dune", Author: "Frank Herbert", Year: 1965}
	if got := n.Place(v); got != Place(KindBook, v) {
		t.Errorf("series-less books keep the standard: %+v", got)
	}
	if got := n.Place(Volume{Title: "Messiah", Series: "Dune", Number: fnum(2)}); got.Path(".epub") != "Dune/02 Messiah.epub" {
		t.Errorf("custom: %q", got.Path(".epub"))
	}
	if _, err := NewNamer(KindBook, "{foo}", "", ""); err == nil {
		t.Error("an invalid stored template must be reported")
	}
}

func TestComicSeriesYearFolder(t *testing.T) {
	// Place: the folder uses the series year, the name the issue year.
	got := Place(KindComic, Volume{Title: "Saga", Series: "Saga", Number: fnum(7), Year: 2013, SeriesYear: 2012}).Path(".cbz")
	if want := "Saga (2012)/Saga #007 (2013).cbz"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestNamerAuthorOrder(t *testing.T) {
	tol := Volume{Title: "The Hobbit", Author: "Tolkien, J. R. R.", Year: 1937}
	dune := Volume{Title: "Dune Messiah", Author: "Frank Herbert", AuthorSort: "Herbert, Frank", Series: "Dune", Number: fnum(2)}
	for _, c := range []struct {
		with, without, order string
		v                    Volume
		want                 string
	}{
		// Standard. (SafeName drops a trailing dot, so "R." ends up as "R" at the end of a folder name.)
		{"", "", "", tol, "J. R. R. Tolkien/The Hobbit (1937).epub"},
		{"", "", AuthorNatural, tol, "J. R. R. Tolkien/The Hobbit (1937).epub"},
		{"", "", AuthorSorted, tol, "Tolkien, J. R. R/The Hobbit (1937).epub"},
		{"", "", AuthorNatural, dune, "Frank Herbert/Dune/02 - Dune Messiah.epub"},
		{"", "", AuthorSorted, dune, "Herbert, Frank/Dune/02 - Dune Messiah.epub"},
		// Custom: {author} follows the setting, {author_sort} stays sorted.
		{"{author}/{title}", "", AuthorNatural, dune, "Frank Herbert/Dune Messiah.epub"},
		{"{author}/{title}", "", AuthorSorted, dune, "Herbert, Frank/Dune Messiah.epub"},
		{"{author_sort}/{title}", "", AuthorNatural, dune, "Herbert, Frank/Dune Messiah.epub"},
		{"{author_sort}/{title}", "", AuthorSorted, dune, "Herbert, Frank/Dune Messiah.epub"},
		{"", "{author} - {title}", AuthorNatural, tol, "J. R. R. Tolkien - The Hobbit.epub"},
		{"", "{author} - {title}", AuthorSorted, tol, "Tolkien, J. R. R - The Hobbit.epub"},
		{"", "{author_sort} - {title}", AuthorNatural, tol, "Tolkien, J. R. R - The Hobbit.epub"},
		{"", "{author} {author_sort} {title}", AuthorNatural, Volume{Title: "x", Author: "A B"}, "A B B, A x.epub"},
	} {
		n, err := NewNamer(KindBook, c.with, c.without, c.order)
		if err != nil {
			t.Fatal(err)
		}
		if got := n.Place(c.v).Path(".epub"); got != c.want {
			t.Errorf("%q %q %q: %q, want %q", c.with, c.without, c.order, got, c.want)
		}
	}
	// Manga and comics ignore the setting.
	m, _ := NewNamer(KindManga, "", "", AuthorSorted)
	if got := m.Place(Volume{Title: "Berserk", Series: "Berserk", Author: "Kentaro Miura", Number: fnum(3)}).Path(".cbz"); got != "Berserk/Berserk v03.cbz" {
		t.Errorf("manga: %q", got)
	}
	if _, err := NewNamer(KindBook, "", "", "sideways"); err == nil {
		t.Error("an unknown order must be reported")
	}
}

func TestNoSeriesHasNoNumber(t *testing.T) {
	// The defaults for books without a series never mention a number.
	for _, k := range []Kind{KindBook, KindManga, KindComic} {
		if _, without := DefaultTemplates(k); strings.Contains(without, "number") {
			t.Errorf("%v: %q", k, without)
		}
	}
	// A custom template for books without a series must not use {number}.
	for _, bad := range []string{"{title} {number}", "{author}/{title} ({Nummer:00})", "{title} v{number:00}"} {
		_, err := NormalizeNoSeriesTemplate(bad)
		var te *TemplateError
		if !errors.As(err, &te) || te.Code != "number_without_series" {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if got, err := NormalizeNoSeriesTemplate("{Autor}/{Titel} ({Jahr})"); err != nil || got != "{author}/{title} ({year})" {
		t.Errorf("%q %v", got, err)
	}
	if got, err := NormalizeNoSeriesTemplate(" "); err != nil || got != "" {
		t.Errorf("%q %v", got, err)
	}
	// Standard and a stored template that still has {number}: a book without a series gets none.
	v := Volume{Title: "Loose", Author: "A B", Number: fnum(3), Year: 2001}
	for _, c := range []struct {
		kind    Kind
		without string
		want    string
	}{
		{KindBook, "", "A B/Loose (2001).epub"},
		{KindBook, "{author}/{number:00} - {title} ({year})", "A B/Loose (2001).epub"},
		{KindManga, "", "Loose/Loose.epub"},
		{KindManga, "{title}/{title} v{number:00}", "Loose/Loose.epub"},
		{KindComic, "", "Loose (2001)/Loose (2001).epub"},
	} {
		n, err := NewNamer(c.kind, "", c.without, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := n.Place(v).Path(".epub"); got != c.want {
			t.Errorf("%v %q: %q, want %q", c.kind, c.without, got, c.want)
		}
	}
	// With a series the number stays.
	v.Series = "Saga"
	n, _ := NewNamer(KindBook, "", "", "")
	if got := n.Place(v).Path(".epub"); got != "A B/Saga/03 - Loose.epub" {
		t.Errorf("%q", got)
	}
}

func TestSeriesYearToken(t *testing.T) {
	book := func(tpl string, v Volume) string {
		n, err := NewNamer(KindBook, tpl, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return n.Place(v).Path(".epub")
	}
	dune := Volume{Title: "Dune Messiah", Author: "Frank Herbert", Series: "Dune", Number: fnum(2), Year: 1969}
	// Books: the series year is the year of the series, never the year of the volume.
	if got := book("{author}/{series} ({series_year})/{number:00} - {title}", dune); got != "Frank Herbert/Dune/02 - Dune Messiah.epub" {
		t.Errorf("unknown series year collapses its group: %q", got)
	}
	dune.SeriesYear = 1965
	if got := book("{author}/{series} ({series_year})/{number:00} - {title}", dune); got != "Frank Herbert/Dune (1965)/02 - Dune Messiah.epub" {
		t.Errorf("known series year: %q", got)
	}
	if got := book("{Serienjahr} {serienjahr} {Titel}", dune); got != "1965 1965 Dune Messiah.epub" {
		t.Errorf("German names: %q", got)
	}
	// Comics keep falling back to the year of the volume.
	c, _ := NewNamer(KindComic, "", "", "")
	if got := c.Place(Volume{Title: "Saga", Series: "Saga", Number: fnum(7), Year: 2013}).Path(".cbz"); got != "Saga (2013)/Saga #007 (2013).cbz" {
		t.Errorf("comic: %q", got)
	}
	// Without a series there is none, even in a stored template.
	n, _ := NewNamer(KindBook, "", "{title} ({series_year})", "")
	if got := n.Place(Volume{Title: "Loose", Author: "A B", SeriesYear: 1999, Year: 2001}).Path(".epub"); got != "Loose.epub" {
		t.Errorf("no series: %q", got)
	}
	// ... and a new no-series template is rejected.
	_, err := NormalizeNoSeriesTemplate("{title} ({Serienjahr})")
	var te *TemplateError
	if !errors.As(err, &te) || te.Code != "series_year_without_series" {
		t.Errorf("%v", err)
	}
}
