package metadata

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Field search: ask every provider for one field of an entry, and group equal answers.

const (
	// fieldSearchHits is how many hits per provider are fetched in full.
	fieldSearchHits = 3
	// fieldSearchMinScore is the lowest score of a hit that is looked at.
	fieldSearchMinScore = 0.5
	// fieldSearchTimeout bounds the whole search.
	fieldSearchTimeout = 25 * time.Second
	// MaxFieldGroups is how many groups of values a field search returns.
	MaxFieldGroups = 10
)

// SearchableFields lists the fields a field search can be asked for.
func SearchableFields(t TargetType) []Field {
	if t == TargetSeries {
		return []Field{FieldSummary, FieldOriginalTitle, FieldAltTitles, FieldPublisher, FieldYear, FieldStatus,
			FieldTotalVolumes, FieldGenres, FieldTags, FieldAuthors, FieldAgeRating, FieldLanguage}
	}
	return []Field{FieldSummary, FieldPublisher, FieldReleaseDate, FieldYear, FieldISBN,
		FieldAuthors, FieldAgeRating, FieldLanguage}
}

// FieldSource is a hit that has a value.
type FieldSource struct {
	Provider     string  `json:"provider"`
	ProviderName string  `json:"provider_name"`
	ExternalID   string  `json:"external_id"`
	Title        string  `json:"title"`
	Score        float64 `json:"score"`
	Language     string  `json:"language,omitempty"`
}

// FieldGroup is a value that one or more hits agree on.
type FieldGroup struct {
	Value any `json:"value"`
	// SummaryKind is SummaryPlot or SummaryBlurb for a summary (plot wins if the hits differ), else "".
	SummaryKind string `json:"summary_kind"`
	// Sources are the hits with this value, best score first.
	Sources []FieldSource `json:"sources"`
	// Providers is the number of distinct providers among the sources.
	Providers     int     `json:"providers"`
	BestScore     float64 `json:"best_score"`
	SameAsCurrent bool    `json:"same_as_current"`
}

// FieldCurrent is the value an entry has now.
type FieldCurrent struct {
	Value  any    `json:"value"` // null when empty
	Origin string `json:"origin,omitempty"`
}

// FieldFailure is a provider that could not answer.
type FieldFailure struct {
	Provider     string `json:"provider"`
	ProviderName string `json:"provider_name"`
	Error        string `json:"error"`
	// Code is one of the Failure constants; RetryAfter the pause in seconds, if known.
	Code       string `json:"code"`
	RetryAfter int    `json:"retry_after,omitempty"`
}

// FieldSearchResult is the answer of SearchField.
type FieldSearchResult struct {
	Field   Field        `json:"field"`
	Current FieldCurrent `json:"current"`
	Groups  []FieldGroup `json:"groups"`
	// Asked is the number of providers asked.
	Asked  int            `json:"asked"`
	Failed []FieldFailure `json:"failed"`
}

// fieldHit is one record with a value of the searched field.
type fieldHit struct {
	src     FieldSource
	value   any
	summary string // summary kind
}

// SearchField asks the providers (all that can search for the entry, or only provider) for one field.
// q is the search text, empty for the query the matcher would use. Per provider the best hits with a
// score of at least 0.5 are fetched in full; equal values are grouped.
func (s *Service) SearchField(ctx context.Context, t Target, field Field, q, provider string) (*FieldSearchResult, error) {
	field = NormalizeField(string(field))
	if !slices.Contains(SearchableFields(t.Type), field) {
		return nil, bad("field", "%q cannot be searched for", field)
	}
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return nil, err
	}
	var asked []Active
	if provider != "" {
		a, err := s.activeProvider(ctx, info, provider)
		if err != nil {
			return nil, err
		}
		asked = []Active{a}
	} else {
		active, err := s.Registry.Active(ctx, info.Media)
		if err != nil {
			return nil, err
		}
		for _, a := range active {
			if (t.Type == TargetSeries && a.Info.Capabilities.SeriesSearch) || (t.Type == TargetBook && a.Info.Capabilities.BookSearch) {
				asked = append(asked, a)
			}
		}
	}
	query, err := s.searchQuery(ctx, t, info, q)
	if err != nil {
		return nil, err
	}
	if field == FieldAuthors {
		// Whoever looks for the right author must not lose the right hits to the library's wrong one.
		query.score.Authors, query.score.AuthorAliases = nil, nil
	}
	view, err := s.View(ctx, t)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, fieldSearchTimeout)
	defer cancel()
	hits := make([][]fieldHit, len(asked))
	errs := make([]error, len(asked))
	var wg sync.WaitGroup
	for i, a := range asked {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hits[i], errs[i] = s.fieldHits(ctx, a, t, info, query, field)
		}()
	}
	wg.Wait()

	res := &FieldSearchResult{Field: field, Asked: len(asked), Failed: []FieldFailure{}, Groups: []FieldGroup{}}
	cur := view.Values
	res.Current = FieldCurrent{Value: FieldValue(&cur, field), Origin: view.Origins[field]}
	var all []fieldHit
	for i, a := range asked {
		if errs[i] != nil {
			msg := errs[i].Error()
			var se *SearchError
			if errors.As(errs[i], &se) {
				msg = se.Err.Error()
			}
			code, retry := FailureCode(errs[i])
			s.log().Warn("metadata: field search failed", "provider", a.Info.ID, "err", errs[i])
			res.Failed = append(res.Failed, FieldFailure{Provider: a.Info.ID, ProviderName: a.Info.Name, Error: msg,
				Code: code, RetryAfter: int(math.Ceil(retry.Seconds()))})
		}
		all = append(all, hits[i]...)
	}
	if g := groupHits(all, field, FieldValue(&cur, field)); g != nil {
		res.Groups = g
	}
	return res, nil
}

// fieldHits searches one provider and fetches its best hits. An error is returned only if the provider
// gave no hit with a record at all.
func (s *Service) fieldHits(ctx context.Context, a Active, t Target, info *targetInfo, query manualQuery, field Field) ([]fieldHit, error) {
	found, err := s.searchProvider(ctx, a, t, query)
	if err != nil {
		return nil, err
	}
	var out []fieldHit
	var firstErr error
	n := 0
	for _, c := range found {
		if n >= fieldSearchHits || c.Score < fieldSearchMinScore {
			continue
		}
		n++
		p, err := s.proposal(ctx, a, info, c.ExternalID)
		if err != nil {
			if firstErr == nil && !errors.Is(err, ErrNotFound) {
				firstErr = err
			}
			continue
		}
		v := FieldValue(&p.Fields, field)
		if v == nil {
			continue
		}
		h := fieldHit{value: v, src: FieldSource{Provider: a.Info.ID, ProviderName: a.Info.Name, ExternalID: c.ExternalID,
			Title: c.Title, Score: c.Score, Language: cmp.Or(p.Fields.Language, c.Language)}}
		if field == FieldSummary {
			h.summary = p.SummaryKind()
		}
		out = append(out, h)
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// groupHits groups hits with equal values, most providers first, then best score.
func groupHits(hits []fieldHit, field Field, current any) []FieldGroup {
	slices.SortStableFunc(hits, func(a, b fieldHit) int { return cmp.Compare(b.src.Score, a.src.Score) })
	curKey := ""
	if current != nil {
		curKey = valueKey(field, current)
	}
	var groups []FieldGroup
	index := map[string]int{}
	for _, h := range hits {
		k := valueKey(field, h.value)
		i, ok := index[k]
		if !ok {
			i = len(groups)
			index[k] = i
			groups = append(groups, FieldGroup{Value: h.value, BestScore: h.src.Score, SameAsCurrent: current != nil && k == curKey})
		}
		g := &groups[i]
		g.Sources = append(g.Sources, h.src)
		if h.summary == SummaryPlot || (g.SummaryKind == "" && h.summary != "") {
			g.SummaryKind = h.summary
		}
	}
	for i := range groups {
		g := &groups[i]
		seen := map[string]bool{}
		for _, src := range g.Sources {
			seen[src.Provider] = true
		}
		g.Providers = len(seen)
	}
	slices.SortStableFunc(groups, func(a, b FieldGroup) int {
		if c := cmp.Compare(b.Providers, a.Providers); c != 0 {
			return c
		}
		return cmp.Compare(b.BestScore, a.BestScore)
	})
	if len(groups) > MaxFieldGroups {
		groups = groups[:MaxFieldGroups]
	}
	return groups
}

// valueKey is equal for values that count as the same: text ignoring case and spacing, numbers by value,
// lists as case-insensitive sets, people by name.
func valueKey(field Field, v any) string {
	switch x := v.(type) {
	case string:
		return strings.ToLower(strings.Join(strings.Fields(x), " "))
	case int:
		return strconv.Itoa(x)
	case []string:
		return setKey(x)
	case []Person:
		names := make([]string, len(x))
		for i, p := range x {
			names[i] = p.Name
		}
		return setKey(names)
	}
	return ""
}

func setKey(l []string) string {
	keys := make([]string, 0, len(l))
	for _, e := range l {
		keys = append(keys, strings.ToLower(strings.Join(strings.Fields(e), " ")))
	}
	sort.Strings(keys)
	return strings.Join(slices.Compact(keys), "\x00")
}
