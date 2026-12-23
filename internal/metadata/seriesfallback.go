package metadata

import (
	"context"
	"slices"
	"strings"
)

// Series search through book search. Many providers that know books (Open Library, DNB, Google Books,
// ISBNdb, Amazon, Kobo, Thalia and others) have no series endpoint. For them the registry hands out a
// provider wrapped in seriesViaBooks, for every media type they serve (only Thalia serves manga and
// comics this way; all other manga and comic providers search series themselves or no books at all),
// which advertises SeriesSearch and
// SeriesViaBooks and answers series requests from the book search:
//
//   - SearchSeries runs ONE book search with the series title (and authors). Results that carry
//     a series name are grouped by the normalized name into one candidate per series; the title is
//     the series name, cover, year, authors and summary come from the lowest-numbered volume found.
//     Results without a series name each become a candidate for a one-volume "series" titled like
//     the book (marked FromBook; see Score).
//   - The external ID says that it is a fallback ID: "series:<name>|book:<id>" or "book:<id>" (the
//     name is shortened to fit; it is only a hint). It is what gets stored as provider ID, so a
//     later refresh, a confirmed match and an ID entered by hand all resolve the same way.
//   - GetSeries fetches that one book (GetBook) and builds the series from it: title = series name
//     (from the ID, else the book's own series name) or the book title; summary = the book's
//     (series-level texts do not exist here, so the summary of the first volume stands in);
//     authors, genres, publisher, language, year and cover from the book. The total number of
//     volumes and the volume list stay unknown.

const (
	seriesIDPrefix = "series:"
	bookIDPrefix   = "book:"
	bookIDSep      = "|book:"
	maxSeriesName  = 80 // runes kept in an ID
	maxFallbackHit = 10
)

// fallbackID builds the external ID of a series candidate that comes from a book.
func fallbackID(series, bookID string) string {
	series = strings.TrimSpace(series)
	if series == "" {
		return bookIDPrefix + bookID
	}
	if r := []rune(series); len(r) > maxSeriesName {
		series = string(r[:maxSeriesName])
	}
	return seriesIDPrefix + series + bookIDSep + bookID
}

// ParseFallbackID splits an ID made by the series-via-books fallback. ok is false for a native ID.
func ParseFallbackID(id string) (series, bookID string, ok bool) {
	switch {
	case strings.HasPrefix(id, seriesIDPrefix):
		rest := id[len(seriesIDPrefix):]
		i := strings.LastIndex(rest, bookIDSep)
		if i < 0 || rest[i+len(bookIDSep):] == "" {
			return "", "", false
		}
		return rest[:i], rest[i+len(bookIDSep):], true
	case strings.HasPrefix(id, bookIDPrefix) && len(id) > len(bookIDPrefix):
		return "", id[len(bookIDPrefix):], true
	}
	return "", "", false
}

// needsSeriesFallback says whether the registry wraps the provider: it can search books but not series.
func needsSeriesFallback(i Info) bool {
	return !i.Capabilities.SeriesSearch && i.Capabilities.BookSearch
}

// withSeriesFallback wraps a provider without series search so that it can search and fetch series.
func withSeriesFallback(a Active) Active {
	a.Info.Capabilities.SeriesSearch = true
	a.Info.Capabilities.SeriesViaBooks = true
	a.Provider = &seriesViaBooks{Provider: a.Provider}
	return a
}

type seriesViaBooks struct{ Provider }

// Unwrap returns the provider that is wrapped.
func (p *seriesViaBooks) Unwrap() Provider { return p.Provider }

func (p *seriesViaBooks) SearchSeries(ctx context.Context, q Query) ([]Candidate, error) {
	bq := Query{MediaType: q.MediaType, Title: q.Title, Authors: q.Authors, Year: q.Year, Language: q.Language}
	found, err := p.Provider.SearchBook(ctx, bq)
	if err != nil {
		return nil, err
	}
	return SeriesFromBooks(p.Info().ID, found), nil
}

func (p *seriesViaBooks) GetSeries(ctx context.Context, id string) (*SeriesMetadata, error) {
	series, bookID, ok := ParseFallbackID(id)
	if !ok {
		return nil, ErrNotFound
	}
	b, err := p.Provider.GetBook(ctx, bookID)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, ErrNotFound
	}
	c := b.Common
	c.ExternalID = id
	c.ExternalIDs = nil // they identify the book at other services, not the series
	if series == "" {
		series = strings.TrimSpace(b.SeriesName)
	}
	if series != "" {
		c.Title, c.SortTitle, c.OriginalTitle, c.AltTitles = series, "", "", nil
	}
	return &SeriesMetadata{Common: c}, nil
}

// SeriesFromBooks turns book search results into series candidates (see the comment above).
func SeriesFromBooks(provider string, found []Candidate) []Candidate {
	type group struct {
		cand  Candidate
		first *float64 // index of the volume the candidate was taken from
		count int
	}
	var groups []*group
	byName := map[string]*group{}
	for _, b := range found {
		if b.ExternalID == "" || strings.TrimSpace(b.Title) == "" {
			continue
		}
		name := strings.TrimSpace(b.Series)
		key := NormalizeTitle(name)
		if name == "" || key == "" {
			c := b
			c.Provider, c.ExternalID = provider, fallbackID("", b.ExternalID)
			c.Series, c.SeriesIndex, c.FromBook = "", nil, true
			groups = append(groups, &group{cand: c})
			continue
		}
		g := byName[key]
		if g == nil {
			g = &group{}
			byName[key] = g
			groups = append(groups, g)
		} else if !lowerIndex(b.SeriesIndex, g.first) {
			g.count = max(g.count, b.SeriesCount)
			continue
		}
		g.count = max(g.count, b.SeriesCount)
		g.first = b.SeriesIndex
		c := b
		c.Provider, c.ExternalID = provider, fallbackID(name, b.ExternalID)
		c.Title, c.AltTitles = name, nil
		c.Series, c.SeriesIndex, c.FromBook = "", nil, false
		g.cand = c
	}
	out := make([]Candidate, 0, len(groups))
	for _, g := range groups {
		g.cand.SeriesCount = g.count
		out = append(out, g.cand)
	}
	if len(out) > maxFallbackHit {
		out = slices.Clone(out[:maxFallbackHit])
	}
	return out
}

// lowerIndex reports whether volume a comes before b; a volume without a number comes last.
func lowerIndex(a, b *float64) bool {
	switch {
	case a == nil:
		return false
	case b == nil:
		return true
	}
	return *a < *b
}
