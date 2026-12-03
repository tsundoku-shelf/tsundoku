package organise

import (
	"context"
	"errors"
	"strings"

	"github.com/Jeansy91/tsundoku/internal/convert"
	"github.com/Jeansy91/tsundoku/internal/library"
)

// Example is a book named with the templates being edited.
type Example struct {
	Title      string `json:"title"`
	Series     string `json:"series,omitempty"`
	WithSeries bool   `json:"with_series"`
	Sample     bool   `json:"sample"`            // a built-in sample, not a book of the library
	Current    string `json:"current,omitempty"` // where the book is now, relative to the library folder
	Path       string `json:"path"`              // where it would go; "" if the template gives no name
}

// PreviewResult is the answer to a preview request.
type PreviewResult struct {
	Examples []Example `json:"examples"`
	// Errors by field name ("naming_template", "naming_template_noseries").
	Errors map[string]*library.TemplateError `json:"errors"`
}

var samples = map[library.Kind][]library.Volume{
	library.KindBook: {
		{Title: "Dune Messiah", Author: "Frank Herbert", Series: "Dune", Number: ptr(2), Year: 1969, Publisher: "Putnam", Language: "en", ISBN: "9780441172696"},
		{Title: "The Hobbit", Author: "J. R. R. Tolkien", Year: 1937, Publisher: "Allen & Unwin", Language: "en", ISBN: "9780261102217"},
		{Title: "Children of Dune", Author: "Frank Herbert", Series: "Dune", Number: ptr(3), Year: 1976, Publisher: "Putnam", Language: "en"},
	},
	library.KindManga: {
		{Title: "Berserk", Series: "Berserk", Number: ptr(3), Year: 1991, Publisher: "Hakusensha", Language: "ja"},
		{Title: "One-Shot", Year: 2005, Language: "ja"},
		{Title: "Vagabond", Series: "Vagabond", Number: ptr(12.5), Year: 1999, Publisher: "Kodansha", Language: "ja"},
	},
	library.KindComic: {
		{Title: "Saga", Series: "Saga", Number: ptr(7), Year: 2012, SeriesYear: 2012, Publisher: "Image Comics", Language: "en"},
		{Title: "Maus", Year: 1991, Publisher: "Pantheon", Language: "en"},
		{Title: "Saga", Series: "Saga", Number: ptr(12), Year: 2013, SeriesYear: 2012, Publisher: "Image Comics", Language: "en"},
	},
}

func ptr(v float64) *float64 { return &v }

// Preview names up to three books with the given templates (nothing is saved): books of the library,
// one with a series and one without if it has them, else built-in samples. An empty template stands
// for the standard. A template that is not valid is reported in Errors and the standard is used for it.
func (s *Service) Preview(ctx context.Context, libID int64, with, without string) (*PreviewResult, error) {
	l, err := s.loadLibrary(ctx, libID)
	if err != nil {
		return nil, err
	}
	res := &PreviewResult{Errors: map[string]*library.TemplateError{}}
	parse := func(field, in string) string {
		out, err := library.NormalizeTemplate(in)
		if err != nil {
			var te *library.TemplateError
			if errors.As(err, &te) {
				res.Errors[field] = te
			}
			return ""
		}
		return out
	}
	with, without = parse("naming_template", with), parse("naming_template_noseries", without)
	namer, err := library.NewNamer(l.Kind, with, without)
	if err != nil {
		return nil, err
	}

	pick := func(cond, order string, n int) ([]bookRec, error) {
		rows, err := s.DB.QueryContext(ctx, recSelect+` WHERE b.library_id = ? AND `+cond+` ORDER BY `+order+` LIMIT ?`, l.ID, n)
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
	withSeries, err := pick(`b.series_id IS NOT NULL`, `(b.number IS NULL), (b.year IS NULL), b.id`, 2)
	if err != nil {
		return nil, err
	}
	noSeries, err := pick(`b.series_id IS NULL`, `(b.year IS NULL), b.id`, 1)
	if err != nil {
		return nil, err
	}

	ext := ".epub"
	switch {
	case l.Target != "":
		ext = convert.OutputExt(l.Target)
	case l.Kind != library.KindBook:
		ext = ".cbz"
	}
	add := func(b bookRec) {
		v := b.volume()
		_, rel := splitRoot(l.Roots, b.path)
		e := Example{Title: b.title, Series: b.series, WithSeries: strings.TrimSpace(b.series) != "", Current: rel}
		e.Path = namer.Place(v).Path(ext)
		res.Examples = append(res.Examples, e)
	}
	sample := func(v library.Volume) {
		e := Example{Title: v.Title, Series: v.Series, WithSeries: v.Series != "", Sample: true}
		e.Path = namer.Place(v).Path(ext)
		res.Examples = append(res.Examples, e)
	}
	sm := samples[l.Kind]
	if len(sm) < 3 {
		sm = samples[library.KindBook]
	}
	// Real books first: series, no series, series. What the library lacks comes from the samples.
	order := []struct {
		real []bookRec
		idx  int
		smp  library.Volume
	}{{withSeries, 0, sm[0]}, {noSeries, 0, sm[1]}, {withSeries, 1, sm[2]}}
	for _, o := range order {
		if o.idx < len(o.real) {
			add(o.real[o.idx])
		} else {
			sample(o.smp)
		}
	}
	return res, nil
}
