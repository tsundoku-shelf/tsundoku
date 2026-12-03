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
}

// LookupResult is what Lookup found.
type LookupResult struct {
	Hits []Hit
	// Providers is how many providers were asked, Failed the names of those that did not answer.
	Providers int
	Failed    []string
}

const maxLookupHits = 24

// Lookup searches every enabled provider of the media type that can search for the kind of thing
// (single books for books, series for manga and comics). q is a title, an author with a title, or
// an ISBN.
func (s *Service) Lookup(ctx context.Context, mt MediaType, q string) (*LookupResult, error) {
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
		if (mt == MediaBook && c.BookSearch) || (mt != MediaBook && c.SeriesSearch) {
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
			if mt == MediaBook {
				found, err = a.Provider.SearchBook(cctx, query)
			} else {
				found, err = a.Provider.SearchSeries(cctx, query)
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
	var hits []Hit
	for i, a := range asked {
		if answers[i].err != nil {
			res.Failed = append(res.Failed, a.Info.Name)
			continue
		}
		ref := ProviderRef{ID: a.Info.ID, Name: a.Info.Name, Scraper: a.Info.Scraper}
		for _, c := range answers[i].found {
			if strings.TrimSpace(c.Title) == "" || c.ExternalID == "" {
				continue
			}
			c.Provider = a.Info.ID
			c.Score = Score(query, c)
			if r := []rune(c.Summary); len(r) > 600 {
				c.Summary = strings.TrimSpace(string(r[:600])) + "…"
			}
			if j := slices.IndexFunc(hits, func(h Hit) bool { return sameHit(h.Candidate, c) }); j >= 0 {
				mergeHit(&hits[j], c, ref)
				continue
			}
			hits = append(hits, Hit{Candidate: c, MediaType: mt, Sources: []ProviderRef{ref}})
		}
	}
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

func sameHit(a, b Candidate) bool {
	for _, x := range a.ISBNs {
		x = NormalizeISBN(x)
		if x != "" && slices.ContainsFunc(b.ISBNs, func(y string) bool { return NormalizeISBN(y) == x }) {
			return true
		}
	}
	ta, tb := NormalizeTitle(a.Title), NormalizeTitle(b.Title)
	if ta == "" || ta != tb {
		return false
	}
	if len(a.Authors) == 0 || len(b.Authors) == 0 {
		return true
	}
	return NormalizeTitle(a.Authors[0]) == NormalizeTitle(b.Authors[0]) ||
		slices.ContainsFunc(b.Authors, func(n string) bool { return NormalizeTitle(n) == NormalizeTitle(a.Authors[0]) })
}

func mergeHit(h *Hit, c Candidate, ref ProviderRef) {
	if !slices.ContainsFunc(h.Sources, func(r ProviderRef) bool { return r.ID == ref.ID }) {
		h.Sources = append(h.Sources, ref)
	}
	if h.CoverURL == "" {
		h.CoverURL = c.CoverURL
	}
	if h.Summary == "" {
		h.Summary = c.Summary
	}
	if h.Year == 0 {
		h.Year = c.Year
	}
	if len(h.Authors) == 0 {
		h.Authors = c.Authors
	}
	for _, i := range c.ISBNs {
		if !slices.Contains(h.ISBNs, i) {
			h.ISBNs = append(h.ISBNs, i)
		}
	}
}

// FetchLookupImage downloads the cover of a lookup hit through the client of the provider it came
// from, with the same limits as FetchImage.
func (s *Service) FetchLookupImage(ctx context.Context, mt MediaType, provider, rawURL string) ([]byte, error) {
	return s.fetchImage(ctx, &targetInfo{Media: mt}, provider, rawURL)
}
