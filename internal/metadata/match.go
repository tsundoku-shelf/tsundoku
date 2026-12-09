package metadata

import (
	"slices"
	"sort"
)

// Match status values, as stored in metadata_matches.status.
const (
	MatchAuto      = "auto"
	MatchConfirmed = "confirmed"
	MatchPending   = "pending"
	MatchRejected  = "rejected"
	MatchNone      = "none"
)

// Thresholds decide what happens with scored candidates.
type Thresholds struct {
	// Auto: a best candidate at or above this score is applied without asking, provided it is
	// ahead of the runner-up by at least Margin.
	Auto   float64
	Margin float64
	// Low: below this, nothing is similar enough to bother a person: status "none".
	Low float64
	// MaxCandidates is how many candidates are kept for review.
	MaxCandidates int
}

// DefaultThresholds are used unless the runner is configured otherwise.
var DefaultThresholds = Thresholds{Auto: 0.90, Margin: 0.05, Low: 0.60, MaxCandidates: 5}

// Weights of the signals in the score. Signals that are unknown on either side are left out and the
// remaining weights are scaled up, so a title-only query can still reach 1.0.
const (
	weightTitle  = 0.70
	weightAuthor = 0.20
	weightYear   = 0.10
)

// Score rates how well a candidate fits the query, 0..1. An equal ISBN is certain (1.0), an
// unrelated title never scores high no matter what else fits. Score does not modify c.
func Score(q Query, c Candidate) float64 {
	if isbnMatch(q, c) {
		return 1
	}
	titles := append([]string{c.Title}, c.AltTitles...)
	title := bestTitleSimilarity(q.Title, titles...)
	if q.SeriesTitle != "" {
		// A volume may be found under its own title or under the series title plus number.
		title = max(title, 0.95*bestTitleSimilarity(q.SeriesTitle, titles...))
	}
	sum, weight := title*weightTitle, weightTitle
	if len(q.Authors) > 0 && len(c.Authors) > 0 {
		sum += authorOverlap(q.Authors, c.Authors) * weightAuthor
		weight += weightAuthor
	}
	if q.Year > 0 && c.Year > 0 {
		var y float64
		switch d := abs(q.Year - c.Year); {
		case d == 0:
			y = 1
		case d == 1:
			y = 0.8
		case d == 2:
			y = 0.5
		}
		sum += y * weightYear
		weight += weightYear
	}
	s := sum / weight
	// A poor title cannot be rescued by matching author and year alone.
	if title < 0.5 {
		s = min(s, title)
	}
	if ql, cl := LanguageCode(q.Language), LanguageCode(c.Language); ql != "" && cl != ql {
		// The same title in another language is another edition: it ranks below the one in the
		// library's language, but far above unrelated titles. A candidate of unknown language is
		// not certain either: it stays below a confirmed match, so it never shows as 100 %.
		if cl == "" {
			s *= languageUnknownFactor
		} else {
			s *= languageMismatchFactor
		}
	}
	if c.FromBook {
		// A single book standing in for a series must match the title nearly exactly to be applied.
		s *= fromBookFactor
	}
	return s
}

// languageMismatchFactor scales the score of a candidate known to be in another language than the
// query. It keeps an exact title (1.0) below the auto-apply threshold of 0.90, so that a hit in the
// right language wins or the person decides, but above the "none" threshold.
const languageMismatchFactor = 0.85

// languageUnknownFactor scales the score of a candidate whose language is unknown while the query's
// is known. It stays above the auto-apply threshold, so a lone exact title is still applied, but a
// confirmed match in the right language ranks above it.
const languageUnknownFactor = 0.95

// fromBookFactor scales the score of a standalone book found by series search: with Auto at 0.90
// the title has to be about 95% similar.
const fromBookFactor = 0.95

func isbnMatch(q Query, c Candidate) bool {
	if q.ISBN == "" {
		return false
	}
	for _, i := range c.ISBNs {
		if NormalizeISBN(i) == q.ISBN {
			return true
		}
	}
	return false
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// Decision is the outcome of matching one provider's search results.
type Decision struct {
	Status string // MatchAuto, MatchPending or MatchNone
	Best   *Candidate
	// Candidates are the best results, highest score first, for review (MatchPending).
	Candidates []Candidate
}

// Decide scores the candidates and decides: auto-apply a clear winner, ask for review if there are
// plausible but ambiguous candidates, and give up if nothing is similar enough. A candidate with
// score 1 because of an ISBN match wins even if another one is also perfect by title.
func Decide(q Query, found []Candidate, th Thresholds) Decision {
	cands := make([]Candidate, 0, len(found))
	certain := map[string]bool{} // by external ID
	for _, c := range found {
		c.Score = Score(q, c)
		certain[c.ExternalID] = certain[c.ExternalID] || isbnMatch(q, c)
		cands = append(cands, c)
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].Score != cands[j].Score {
			return cands[i].Score > cands[j].Score
		}
		return certain[cands[i].ExternalID] && !certain[cands[j].ExternalID]
	})
	if len(cands) == 0 || cands[0].Score < th.Low {
		return Decision{Status: MatchNone}
	}
	i := 0
	for i < len(cands) && cands[i].Score >= th.Low {
		i++
	}
	cands = cands[:min(i, max(th.MaxCandidates, 1))]
	d := Decision{Status: MatchPending, Candidates: slices.Clone(cands), Best: &cands[0]}
	switch {
	case certain[cands[0].ExternalID] && (len(cands) == 1 || !certain[cands[1].ExternalID]):
		d.Status = MatchAuto // the ISBN says it is this one
	case cands[0].Score >= th.Auto && (len(cands) == 1 || cands[0].Score-cands[1].Score >= th.Margin):
		d.Status = MatchAuto
	}
	return d
}
