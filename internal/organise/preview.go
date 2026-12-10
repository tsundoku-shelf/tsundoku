package organise

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// Example is a book named with the templates being edited.
type Example struct {
	// Case names what the example shows: "series", "noseries", "author" (a different author) or
	// "fraction" (a fractional volume number, see Number).
	Case       string   `json:"case"`
	Number     *float64 `json:"number,omitempty"`
	Title      string   `json:"title"`
	Series     string   `json:"series,omitempty"`
	WithSeries bool     `json:"with_series"`
	Sample     bool     `json:"sample"`            // a built-in sample, not a book of the library
	Current    string   `json:"current,omitempty"` // where the book is now, relative to the library folder
	Path       string   `json:"path"`              // where it would go; "" if the template gives no name
}

// PreviewResult is the answer to a preview request.
type PreviewResult struct {
	Examples []Example `json:"examples"`
	// Errors by field name ("naming_template", "naming_template_noseries").
	Errors map[string]*library.TemplateError `json:"errors"`
}

// Preview cases.
const (
	caseSeries   = "series"
	caseNoSeries = "noseries"
	caseAuthor   = "author"
	caseFraction = "fraction"
)

// previewCase is one kind of example. A core case that the library has no book for is shown with a
// built-in sample; an optional one is left out (and shown as a sample only for a library without books).
type previewCase struct {
	name  string
	core  bool
	where string // SQL condition on books b, series s
	order string
	args  func(libID int64) []any
}

var casesByKind = map[library.Kind][]previewCase{
	library.KindBook: {
		{name: caseSeries, core: true, where: `b.series_id IS NOT NULL AND b.number IS NOT NULL`, order: `(b.number <> CAST(b.number AS INTEGER)), (COALESCE(s.year, 0) = 0), (b.year IS NULL), b.id`},
		{name: caseNoSeries, core: true, where: `b.series_id IS NULL`, order: `(b.year IS NULL), b.id`},
		// One book per author, so that a library of a few authors still finds another one.
		{name: caseAuthor, where: `b.id IN (SELECT MIN(ba.book_id) FROM book_authors ba JOIN books b2 ON b2.id = ba.book_id WHERE b2.library_id = ? GROUP BY ba.author_id)`, order: `b.id`,
			args: func(id int64) []any { return []any{id} }},
		{name: caseFraction, where: `b.series_id IS NOT NULL AND b.number IS NOT NULL AND b.number <> CAST(b.number AS INTEGER)`, order: `b.id`},
	},
	library.KindManga: {
		{name: caseSeries, core: true, where: `b.series_id IS NOT NULL AND b.number IS NOT NULL`, order: `(b.number <> CAST(b.number AS INTEGER)), b.id`},
		{name: caseFraction, where: `b.series_id IS NOT NULL AND b.number IS NOT NULL AND b.number <> CAST(b.number AS INTEGER)`, order: `b.id`},
		{name: caseNoSeries, core: true, where: `b.series_id IS NULL`, order: `(b.year IS NULL), b.id`},
	},
	library.KindComic: {
		{name: caseSeries, core: true, where: `b.series_id IS NOT NULL AND b.number IS NOT NULL`, order: `(b.number <> CAST(b.number AS INTEGER)), (COALESCE(s.year, 0) = 0), (b.year IS NULL), b.id`},
		{name: caseNoSeries, core: true, where: `b.series_id IS NULL`, order: `(b.year IS NULL), b.id`},
	},
}

// samples are shown for cases the library has no book for. Authors of the "author" sample are stored
// as "Last, First" on purpose, as file metadata often has them.
var samples = map[library.Kind]map[string]library.Volume{
	library.KindBook: {
		caseSeries:   {Title: "Dune Messiah", Author: "Frank Herbert", Series: "Dune", Number: ptr(2), Year: 1969, Publisher: "Putnam", Language: "en", ISBN: "9780441172696"},
		caseNoSeries: {Title: "The Hobbit", Author: "J. R. R. Tolkien", Year: 1937, Publisher: "Allen & Unwin", Language: "en", ISBN: "9780261102217"},
		caseAuthor:   {Title: "The Salmon of Doubt", Author: "Adams, Douglas", Year: 2002, Publisher: "Macmillan", Language: "en"},
		caseFraction: {Title: "The Mayors", Author: "Isaac Asimov", Series: "Foundation", Number: ptr(10.5), Year: 1950, Publisher: "Gnome Press", Language: "en"},
	},
	library.KindManga: {
		caseSeries:   {Title: "Berserk", Series: "Berserk", Number: ptr(3), Year: 1991, Publisher: "Hakusensha", Language: "ja"},
		caseFraction: {Title: "Vagabond", Series: "Vagabond", Number: ptr(12.5), Year: 1999, Publisher: "Kodansha", Language: "ja"},
		caseNoSeries: {Title: "One-Shot", Year: 2005, Language: "ja"},
	},
	library.KindComic: {
		caseSeries:   {Title: "Saga", Series: "Saga", Number: ptr(7), Year: 2013, SeriesYear: 2012, Publisher: "Image Comics", Language: "en"},
		caseNoSeries: {Title: "Maus", Year: 1991, Publisher: "Pantheon", Language: "en"},
	},
}

func ptr(v float64) *float64 { return &v }

// Preview names up to three books with the given templates (nothing is saved): books of the library,
// one with a series and one without if it has them, else built-in samples. An empty template stands
// for the standard; authorOrder "" means the one saved for the library. A template that is not valid is reported in Errors and the standard is used for it.
func (s *Service) Preview(ctx context.Context, libID int64, with, without, authorOrder string) (*PreviewResult, error) {
	l, err := s.loadLibrary(ctx, libID)
	if err != nil {
		return nil, err
	}
	res := &PreviewResult{Errors: map[string]*library.TemplateError{}}
	parse := func(field string, norm func(string) (string, error), in string) string {
		out, err := norm(in)
		if err != nil {
			var te *library.TemplateError
			if errors.As(err, &te) {
				res.Errors[field] = te
			}
			return ""
		}
		return out
	}
	with, without = parse("naming_template", library.NormalizeTemplate, with), parse("naming_template_noseries", library.NormalizeNoSeriesTemplate, without)
	if authorOrder == "" {
		authorOrder = l.AuthorOrder
	}
	namer, err := library.NewNamer(l.Kind, with, without, authorOrder)
	if err != nil {
		return nil, err
	}

	pick := func(c previewCase) ([]bookRec, error) {
		args := []any{l.ID}
		if c.args != nil {
			args = append(args, c.args(l.ID)...)
		}
		rows, err := s.DB.QueryContext(ctx, recSelect+` WHERE b.library_id = ? AND `+c.where+` ORDER BY `+c.order+` LIMIT 200`, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []bookRec
		for rows.Next() {
			b, err := scanRec(rows)
			if err != nil {
				return nil, err
			}
			out = append(out, b)
		}
		return out, rows.Err()
	}

	ext := ".epub"
	switch {
	case l.Target != "":
		ext = convert.OutputExt(l.Target)
	case l.Kind != library.KindBook:
		ext = ".cbz"
	}
	// No two examples share a series, an author (for the "author" case) or a result.
	usedSeries, usedAuthors, usedPaths := map[string]bool{}, map[string]bool{}, map[string]bool{}
	authorKey := func(a string) string {
		return strings.ToLower(library.AuthorName(library.AuthorName(a, "", library.AuthorSorted), "", library.AuthorNatural))
	}
	seriesKey := func(v library.Volume) string {
		if strings.TrimSpace(v.Series) == "" {
			return ""
		}
		return strings.ToLower(strings.TrimSpace(v.Series))
	}
	// fits says whether v may become an example of this case, given the earlier ones.
	fits := func(c previewCase, v library.Volume) bool {
		if k := seriesKey(v); k != "" && usedSeries[k] {
			return false
		}
		if c.name == caseAuthor && (strings.TrimSpace(v.Author) == "" || usedAuthors[authorKey(v.Author)]) {
			return false
		}
		return !usedPaths[namer.Place(v).Path(ext)]
	}
	take := func(c previewCase, v library.Volume, current, title string, sample bool) {
		e := Example{Case: c.name, Title: title, Series: v.Series, WithSeries: strings.TrimSpace(v.Series) != "", Sample: sample, Current: current}
		if c.name == caseFraction {
			e.Number = v.Number
		}
		e.Path = namer.Place(v).Path(ext)
		if k := seriesKey(v); k != "" {
			usedSeries[k] = true
		}
		if v.Author != "" {
			usedAuthors[authorKey(v.Author)] = true
		}
		usedPaths[e.Path] = true
		res.Examples = append(res.Examples, e)
	}

	cases := casesByKind[l.Kind]
	if cases == nil {
		cases = casesByKind[library.KindBook]
	}
	sm := samples[l.Kind]
	if sm == nil {
		sm = samples[library.KindBook]
	}
	// Real books first; what the library lacks comes from the samples (core cases), and only an
	// empty library shows the optional ones as samples too.
	missing := []previewCase{}
	real := 0
	for _, c := range cases {
		recs, err := pick(c)
		if err != nil {
			return nil, err
		}
		if c.name == caseAuthor { // a name stored as "Last, First" shows the order setting
			sort.SliceStable(recs, func(i, j int) bool {
				return strings.Contains(recs[i].author, ",") && !strings.Contains(recs[j].author, ",")
			})
		}
		found := false
		for _, b := range recs {
			if v := b.volume(); fits(c, v) {
				_, rel := splitRoot(l.Roots, b.path)
				take(c, v, rel, b.title, false)
				found, real = true, real+1
				break
			}
		}
		if !found {
			missing = append(missing, c)
		}
	}
	// Samples are placed in the order of the cases.
	byCase := map[string]Example{}
	for _, c := range missing {
		v, ok := sm[c.name]
		if !ok || !(c.core || real == 0) || !fits(c, v) {
			continue
		}
		take(c, v, "", v.Title, true)
		byCase[c.name] = res.Examples[len(res.Examples)-1]
		res.Examples = res.Examples[:len(res.Examples)-1]
	}
	out := make([]Example, 0, len(res.Examples)+len(byCase))
	have := map[string]Example{}
	for _, e := range res.Examples {
		have[e.Case] = e
	}
	for _, c := range cases {
		if e, ok := have[c.name]; ok {
			out = append(out, e)
		} else if e, ok := byCase[c.name]; ok {
			out = append(out, e)
		}
	}
	res.Examples = out
	return res, nil
}
