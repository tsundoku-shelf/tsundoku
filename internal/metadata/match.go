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

// Weights of the signals in the weighted part of the score. Signals that are unknown on either
// side are left out and the remaining weights are scaled up; evidence and contradictions are then
// applied on top of it (see Score).
const (
	weightTitle  = 0.70
	weightAuthor = 0.20
	weightYear   = 0.10
)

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
	if q.ISBN == "" && len(q.ISBNs) == 0 {
		return false
	}
	for _, i := range c.ISBNs {
		n := NormalizeISBN(i)
		if n != "" && (n == q.ISBN || slices.ContainsFunc(q.ISBNs, func(x string) bool { return NormalizeISBN(x) == n })) {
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

// rate scores c against q and fills Score, Completeness, Rank and Reasons. agree says that another
// provider found the same entry.
func (c *Candidate) rate(q Query, agree bool) evaluation {
	ev := evaluate(q, c.withHints(), agree)
	c.Score, c.Reasons = ev.score, ev.reasons
	c.Completeness = Completeness(*c)
	c.Rank = c.Score + maxCompleteBonus*c.Completeness
	return ev
}

// withHints is c with the language its ISBNs hint at, where it has none of its own.
func (c Candidate) withHints() Candidate {
	if LanguageCode(c.Language) == "" {
		c.Language = ISBNsLanguage(c.ISBNs)
	}
	return c
}

// Decide scores the candidates and decides: auto-apply a clear winner, ask for review if there are
// plausible but ambiguous candidates, and give up if nothing is similar enough. A candidate with
// score 1 because of an ISBN match wins even if another one is also perfect by title.
//
// A match is applied automatically only on evidence: the title is at least 0.90 similar and at
// least one more independent signal confirms it (an ISBN, an author in common, the year, a
// plausible volume count, the publisher, the language, the volume number, another provider's
// agreement), besides a score of Thresholds.Auto and a lead of Thresholds.Margin over the runner-up.
// Candidates are sorted by Rank, which is the score plus a little for complete records.
func Decide(q Query, found []Candidate, th Thresholds) Decision {
	return DecideWith(q, found, nil, th)
}

// DecideWith is Decide where the candidates that other providers found for the same entry are
// known: a candidate they agree with (see Agrees) has one more positive signal.
func DecideWith(q Query, found, others []Candidate, th Thresholds) Decision {
	type rated struct {
		c  Candidate
		ev evaluation
	}
	var all []rated
	for _, c := range found {
		ev := c.rate(q, Agrees(c, others))
		if c.Score >= th.Low {
			all = append(all, rated{c, ev})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.c.Rank != b.c.Rank {
			return a.c.Rank > b.c.Rank
		}
		return a.ev.certain && !b.ev.certain
	})
	if len(all) == 0 {
		return Decision{Status: MatchNone}
	}
	n := min(len(all), max(th.MaxCandidates, 1))
	all = all[:n]
	cands := make([]Candidate, n)
	for i, r := range all {
		cands[i] = r.c
	}
	d := Decision{Status: MatchPending, Candidates: slices.Clone(cands), Best: &cands[0]}
	best := all[0].ev
	switch {
	case best.certain && (n == 1 || !all[1].ev.certain):
		d.Status = MatchAuto // the ISBN says it is this one
	case cands[0].Score >= th.Auto && best.titleSim >= autoTitleSimilarity && best.positive > 0 &&
		(n == 1 || cands[0].Score-cands[1].Score >= th.Margin):
		d.Status = MatchAuto
	}
	return d
}
