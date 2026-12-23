package metadata

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Free-form lookup of titles that are not in the library (yet), for the requests page. Unlike the
// manual search of the identify dialog it asks every enabled provider of a media type at once and
// merges what they find.

// Hit is a title found by one or more providers. The first provider (in priority order) that found
// it is the primary one; the others only fill gaps and are listed in Sources.
type Hit struct {
	Candidate
	MediaType MediaType     `json:"media_type"`
	Sources   []ProviderRef `json:"sources"`
	// Editions lists every candidate that was merged into the hit (one per provider and external
	// ID), oldest first. The hit itself is the one with the best score.
	Editions []Edition `json:"editions"`
	// Kind is KindSeries or KindBook. Manga and comic hits are always series.
	Kind string `json:"kind"`
	// Collection marks a collected edition (see IsCollection).
	Collection bool `json:"collection"`
	// Refs are the entries the hit stands for, one per provider, best first.
	Refs []EntryRef `json:"refs"`
}

// Kinds of a hit.
const (
	KindSeries = "series"
	KindBook   = "book"
)

// EntryRef names one entry at one provider.
type EntryRef struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
}

// Edition is one provider's entry for a work, kept when entries are merged into a Hit.
type Edition struct {
	Provider     string `json:"provider"`
	ProviderName string `json:"provider_name"`
	ExternalID   string `json:"external_id"`
	Title        string `json:"title"`
	Year         int    `json:"year,omitempty"`
	ISBN         string `json:"isbn,omitempty"`
	CoverURL     string `json:"cover_url,omitempty"`
}

// LookupResult is what Lookup found.
type LookupResult struct {
	Hits []Hit
	// Providers is how many providers were asked, Failed the names of those that did not answer.
	Providers int
	// Asked are the names of those providers, Failed of those that did not answer.
	Asked  []string
	Failed []string
}

const maxLookupHits = 24

// Lookup searches every enabled provider of the media type that can search for the kind of thing
// (single books for books, series for manga and comics). q is a title, an author with a title, or
// an ISBN.
func (s *Service) Lookup(ctx context.Context, mt MediaType, q string) (*LookupResult, error) {
	return s.lookup(ctx, mt, q, mt != MediaBook)
}

// LookupSeries searches for series of the media type at the providers that have a series search of their
// own (for books a series pieced together from a book search is no real series).
func (s *Service) LookupSeries(ctx context.Context, mt MediaType, q string) (*LookupResult, error) {
	return s.lookup(ctx, mt, q, true)
}

// searchesSeries says whether series hits of a provider count. A book series pieced together from a book
// search is no real series; for manga and comics it is, every volume there belongs to one.
func searchesSeries(c Capabilities, mt MediaType) bool {
	return c.SeriesSearch && (mt != MediaBook || !c.SeriesViaBooks)
}

func (s *Service) lookup(ctx context.Context, mt MediaType, q string, series bool) (*LookupResult, error) {
	q = strings.TrimSpace(q)
	if !mt.Valid() {
		return nil, bad("type", "unknown media type")
	}
	if q == "" {
		return nil, bad("q", "the search text is empty")
	}
	if utf8.RuneCountInString(q) > 200 {
		return nil, bad("q", "the search text is too long")
	}
	active, err := s.Registry.Active(ctx, mt)
	if err != nil {
		return nil, err
	}
	query := Query{MediaType: mt, Title: q, ISBN: NormalizeISBN(q)}
	var asked []Active
	for _, a := range active {
		c := a.Info.Capabilities
		if (series && searchesSeries(c, mt)) || (!series && c.BookSearch) {
			asked = append(asked, a)
		}
	}
	type answer struct {
		found []Candidate
		err   error
	}
	answers := make([]answer, len(asked))
	var wg sync.WaitGroup
	for i, a := range asked {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			var found []Candidate
			var err error
			if series {
				found, err = a.Provider.SearchSeries(cctx, query)
			} else {
				found, err = a.Provider.SearchBook(cctx, query)
			}
			if errors.Is(err, ErrUnsupported) || errors.Is(err, ErrNotFound) {
				err = nil
			}
			if err != nil {
				s.suspendFor(a, err)
			}
			answers[i] = answer{found, err}
		}()
	}
	wg.Wait()

	res := &LookupResult{Providers: len(asked)}
	kind := KindBook
	if series {
		kind = KindSeries
	}
	wantsCollection := IsCollection(q)
	var hits []Hit
	for i, a := range asked {
		res.Asked = append(res.Asked, a.Info.Name)
		if answers[i].err != nil {
			res.Failed = append(res.Failed, a.Info.Name)
			continue
		}
		ref := ProviderRef{ID: a.Info.ID, Name: a.Info.Name, Scraper: a.Info.Scraper}
		for _, c := range answers[i].found {
			if strings.TrimSpace(c.Title) == "" || c.ExternalID == "" || (series && c.FromBook) {
				continue
			}
			c.Provider = a.Info.ID
			c.Score = Score(query, c)
			collection := IsCollection(c.Title)
			if collection && !wantsCollection {
				c.Score *= 0.6
			}
			if r := []rune(c.Summary); len(r) > 600 {
				c.Summary = strings.TrimSpace(string(r[:600])) + "…"
			}
			hits = append(hits, Hit{Candidate: c, MediaType: mt, Sources: []ProviderRef{ref}, Editions: []Edition{editionOf(c, ref)},
				Kind: kind, Collection: collection, Refs: []EntryRef{{Provider: a.Info.ID, ID: c.ExternalID}}})
		}
	}
	hits = MergeHits(hits)
	slices.SortStableFunc(hits, func(x, y Hit) int {
		switch {
		case x.Score > y.Score:
			return -1
		case x.Score < y.Score:
			return 1
		}
		return 0
	})
	if len(hits) > maxLookupHits {
		hits = hits[:maxLookupHits]
	}
	res.Hits = hits
	return res, nil
}

// FetchLookupImage downloads the cover of a lookup hit with the image fetcher (images.go),
// with the same limits as FetchImage.
func (s *Service) FetchLookupImage(ctx context.Context, mt MediaType, provider, rawURL string) ([]byte, error) {
	return s.fetchImage(ctx, &targetInfo{Media: mt}, provider, rawURL)
}
