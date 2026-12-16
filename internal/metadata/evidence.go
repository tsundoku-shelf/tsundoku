package metadata

import (
	"math"
	"regexp"
	"strings"
	"unicode"
)

// Signals of a MatchReason.
const (
	SignalTitle        = "title"
	SignalSeries       = "series"
	SignalAuthor       = "author"
	SignalYear         = "year"
	SignalISBN         = "isbn"
	SignalLanguage     = "language"
	SignalPublisher    = "publisher"
	SignalVolumes      = "volumes"
	SignalVolumeNumber = "volume_number"
	SignalMedia        = "media"
	SignalAgreement    = "agreement"
)

// Verdicts of a MatchReason.
const (
	VerdictMatch    = "match"
	VerdictPartial  = "partial"
	VerdictMismatch = "mismatch"
)

// MatchReason says what one signal found out about a candidate. Signals that are unknown on either
// side are not listed.
type MatchReason struct {
	Signal  string `json:"signal"`
	Verdict string `json:"verdict"`
}

// Factors a contradiction scales the score with. A contradiction (both sides know, and they differ)
// weighs more than a gap (one side does not know).
const (
	authorMismatchFactor = 0.5  // known authors, none in common
	mediaMismatchFactor  = 0.6  // novel or audiobook against a manga library, or the other way round
	volumeNumberFactor   = 0.6  // another volume number of the same series
	seriesMismatchFactor = 0.5  // another series that only mentions the title
	volumeCountFactor    = 0.8  // more volumes in the library than the series has
	titleOnlyCap         = 0.80 // highest score of a candidate of which only the title fits
	titleOnlyBase        = 0.60 // the soft cap is min(s, 0.6 + 0.2 s): 1.0 becomes 0.80, below 0.75 nothing changes
	autoTitleSimilarity  = 0.90 // title similarity needed for an automatic match
	maxCompleteBonus     = 0.05 // share of Completeness that goes into Rank
)

// evaluation is everything Score finds out about one candidate.
type evaluation struct {
	score    float64
	titleSim float64
	positive int // independent signals other than the title that confirm the candidate
	certain  bool
	reasons  []MatchReason
}

// Score rates how well a candidate fits the query, 0..1. An equal ISBN is certain (1.0), an
// unrelated title never scores high no matter what else fits. The score is based on evidence: a
// signal that is missing confirms nothing, so a candidate that only has a matching title stays at
// 0.80 or below, and a signal that contradicts the query lowers the score by a factor (see the
// constants above). Score does not modify c.
func Score(q Query, c Candidate) float64 { return evaluate(q, c, false).score }

// evaluate rates c against q. agree says that another provider returned the same entry (an extra
// positive signal, see Agrees).
func evaluate(q Query, c Candidate, agree bool) evaluation {
	var ev evaluation
	add := func(signal, verdict string) {
		ev.reasons = append(ev.reasons, MatchReason{Signal: signal, Verdict: verdict})
	}

	// Title: the best of the query's titles against the candidate's titles.
	qt := firstN(q.AltTitles, 8)
	if _, generic := GenericVolumeLabel(q.Title, ""); !generic || q.SeriesTitle == "" {
		// A title that only says "Band 1" compares against nothing: the series title does it below.
		qt = append([]string{q.Title}, qt...)
	}
	ct := append([]string{c.Title}, firstN(c.AltTitles, 20)...)
	title := 0.0
	for _, a := range qt {
		title = max(title, bestTitleSimilarity(a, ct...))
	}
	if q.SeriesTitle != "" {
		// A volume may be found under its own title or under the series title plus number.
		title = max(title, 0.95*bestTitleSimilarity(q.SeriesTitle, ct...))
	}
	ev.titleSim = title
	switch {
	case title >= autoTitleSimilarity:
		add(SignalTitle, VerdictMatch)
	case title >= 0.6:
		add(SignalTitle, VerdictPartial)
	default:
		add(SignalTitle, VerdictMismatch)
	}

	sum, weight := title*weightTitle, weightTitle
	factor := 1.0
	positive := func() { ev.positive++ }

	// Series of the candidate against the series title of the query. A candidate of another series
	// that only mentions the title ("Biser Strip #41: Asterix") must not profit from its number.
	otherSeries := false
	if cs := CandidateSeries(c); q.SeriesTitle != "" && cs != "" {
		sim := bestTitleSimilarity(q.SeriesTitle, cs)
		for _, a := range firstN(q.AltTitles, 8) {
			sim = max(sim, bestTitleSimilarity(a, cs))
		}
		switch {
		case sim >= autoTitleSimilarity:
			add(SignalSeries, VerdictMatch)
		case sim < 0.6 && len(q.Authors) > 0 && len(c.Authors) > 0 && authorOverlap(q.Authors, c.Authors) >= 0.5:
			// The same author: the series name is a translation, not another series.
			add(SignalSeries, VerdictPartial)
		case sim < 0.6:
			add(SignalSeries, VerdictMismatch)
			factor *= seriesMismatchFactor
			otherSeries = true
		default:
			add(SignalSeries, VerdictPartial)
		}
	}

	// ISBN: an equal one is certain; the publisher prefix of the ISBNs is a weaker hint.
	if ev.certain = isbnMatch(q, c); ev.certain {
		add(SignalISBN, VerdictMatch)
		positive()
	}

	// Authors.
	if len(q.Authors) > 0 && len(c.Authors) > 0 {
		o := authorOverlap(q.Authors, c.Authors)
		switch {
		case o >= 0.5:
			add(SignalAuthor, VerdictMatch)
			positive()
			sum, weight = sum+o*weightAuthor, weight+weightAuthor
		case o > 0:
			add(SignalAuthor, VerdictPartial)
			sum, weight = sum+o*weightAuthor, weight+weightAuthor
		case hasNonLatin(q.Authors) == hasNonLatin(c.Authors):
			// Known and different: a contradiction, not a gap. (Names in another script cannot be
			// compared, so they are no contradiction.)
			add(SignalAuthor, VerdictMismatch)
			factor *= authorMismatchFactor
		}
	}

	// Year.
	if q.Year > 0 && c.Year > 0 {
		var y float64
		switch d := abs(q.Year - c.Year); {
		case d == 0:
			y = 1
			add(SignalYear, VerdictMatch)
			positive()
		case d == 1:
			y = 0.8
			add(SignalYear, VerdictMatch)
			positive()
		case d == 2:
			y = 0.5
			add(SignalYear, VerdictPartial)
		default:
			add(SignalYear, VerdictMismatch)
		}
		sum, weight = sum+y*weightYear, weight+weightYear
	}

	s := sum / weight
	// A poor title cannot be rescued by matching author and year alone.
	if title < 0.5 {
		s = min(s, title)
	}

	// Language: the candidate's own, else the one its ISBNs hint at.
	if ql := LanguageCode(q.Language); ql != "" {
		cl := LanguageCode(c.Language)
		if cl == "" {
			cl = ISBNsLanguage(c.ISBNs)
		}
		switch {
		case cl == "":
			// A candidate of unknown language is not certain either: it stays below a confirmed match,
			// so it never shows as 100 %.
			factor *= languageUnknownFactor
		case cl == ql:
			add(SignalLanguage, VerdictMatch)
			positive()
		default:
			// The same title in another language is another edition: it ranks below the one in the
			// library's language, but far above unrelated titles.
			add(SignalLanguage, VerdictMismatch)
			factor *= languageMismatchFactor
		}
	}

	// Publisher: by name, else by the registrant of the ISBNs.
	switch {
	case q.Publisher != "" && c.Publisher != "":
		if PublisherMatch(q.Publisher, c.Publisher) {
			add(SignalPublisher, VerdictMatch)
			positive()
		} else {
			// Editions of one work have many publishers: shown, but no reason to lower the score.
			add(SignalPublisher, VerdictMismatch)
		}
	case sharesPublisherPrefix(append([]string{q.ISBN}, q.ISBNs...), c.ISBNs):
		add(SignalPublisher, VerdictMatch)
		positive()
	}

	// Volumes: how many the library has against how many the series has.
	if v, f, pos := volumeCountVerdict(q, c); v != "" {
		add(SignalVolumes, v)
		factor *= f
		if pos {
			positive()
		}
	}

	// Volume number of a single book.
	cidx := c.SeriesIndex
	if cidx == nil {
		// Not every provider fills the position: "Vol. 27" in the title says it as well.
		cidx = TitleVolume(c.Title)
	}
	if q.VolumeNumber != nil && cidx != nil && !otherSeries {
		if math.Abs(*q.VolumeNumber-*cidx) < 0.001 {
			add(SignalVolumeNumber, VerdictMatch)
			positive()
		} else {
			add(SignalVolumeNumber, VerdictMismatch)
			factor *= volumeNumberFactor
		}
	}

	// Media type.
	switch mediaVerdict(q.MediaType, c.Format) {
	case VerdictMatch:
		add(SignalMedia, VerdictMatch)
	case VerdictMismatch:
		add(SignalMedia, VerdictMismatch)
		factor *= mediaMismatchFactor
	}

	if agree {
		add(SignalAgreement, VerdictMatch)
		positive()
	}

	if ev.positive == 0 {
		// Nothing but the title fits: at most titleOnlyCap, without flattening the order of the hits.
		s = min(s, titleOnlyBase+(titleOnlyCap-titleOnlyBase)*s)
	}
	s *= factor
	if c.FromBook {
		// A single book standing in for a series must match the title nearly exactly to be applied.
		s *= fromBookFactor
	}
	if ev.certain {
		s = 1
	}
	ev.score = s
	return ev
}

func firstN(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// hasNonLatin reports whether any of the names has a letter outside the Latin script.
func hasNonLatin(names []string) bool {
	for _, n := range names {
		for _, r := range n {
			if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
				return true
			}
		}
	}
	return false
}

// volumeCountVerdict compares the volumes in the library with the volume count of the candidate's
// series. More volumes than the series has is a contradiction, but a running series may have grown
// since the provider last counted: it only counts as one if the series has ended or the library is
// more than two volumes ahead. A count within 20 % is evidence for the candidate.
func volumeCountVerdict(q Query, c Candidate) (verdict string, factor float64, positive bool) {
	if c.SeriesCount <= 0 || (q.LocalVolumes <= 0 && q.HighestVolume <= 0) {
		return "", 1, false
	}
	count, local := float64(c.SeriesCount), float64(q.LocalVolumes)
	have := local
	if q.HighestVolume > have && q.HighestVolume < 1000 {
		have = q.HighestVolume
	}
	ended := c.Status == StatusEnded || c.Status == StatusCancelled
	switch {
	case have > count && (ended || have > count+2):
		return VerdictMismatch, volumeCountFactor, false
	case local > 0 && count >= 2 && local >= 0.8*count && local <= 1.2*count:
		return VerdictMatch, 1, true
	}
	return VerdictPartial, 1, false
}

var reComicFormat = regexp.MustCompile(`(?i)manga|comic|graphic novel|tank[oō]bon|\bbd\b|bande dessin`)
var reProseFormat = regexp.MustCompile(`(?i)light ?novel|\bnovel\b|\broman\b|audio|h[oö]r ?buch|\bcd\b|narrat`)

// mediaVerdict compares the format of a candidate with the media type of the library. A novel or an
// audiobook in a manga or comic library, or a manga in a book library, is a contradiction.
func mediaVerdict(m MediaType, format string) string {
	if strings.TrimSpace(format) == "" {
		return ""
	}
	comic := reComicFormat.MatchString(format)
	prose := !comic && reProseFormat.MatchString(format)
	switch {
	case (m == MediaManga || m == MediaComic) && prose:
		return VerdictMismatch
	case m == MediaBook && comic:
		return VerdictMismatch
	case (m == MediaManga || m == MediaComic) && comic:
		return VerdictMatch
	}
	return ""
}

var reLegal = regexp.MustCompile(`(?i)\b(s\.\s?a\.|s\.\s?r\.\s?l\.|gmbh|co\.?\s?kg|kg|ag|ohg|verlags?|verlag|inc|ltd|llc|limited|publishing|publishers?|corp|corporation|company|co|sa|srl)\b\.?`)

// publisherTokens folds case and punctuation and drops legal forms and filler words: "Carlsen
// Verlag GmbH" becomes "carlsen".
func publisherTokens(s string) []string {
	s = reLegal.ReplaceAllString(s, " ")
	return strings.Fields(fold(s))
}

// PublisherMatch reports whether two publisher names are the same after normalization, or one is
// contained in the other ("Panini" in "Panini Comics").
func PublisherMatch(a, b string) bool {
	ta, tb := publisherTokens(a), publisherTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return false
	}
	short, long := ta, tb
	if len(short) > len(long) {
		short, long = long, short
	}
	for _, w := range short {
		found := false
		for _, x := range long {
			if w == x {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Agrees reports whether one of the candidates of other providers is the same entry as c: they
// share an ISBN, or have the same normalized title and overlapping authors.
func Agrees(c Candidate, others []Candidate) bool {
	for _, o := range others {
		if o.Provider == c.Provider && o.ExternalID == c.ExternalID {
			continue
		}
		for _, a := range c.ISBNs {
			if na := NormalizeISBN(a); na != "" {
				for _, b := range o.ISBNs {
					if NormalizeISBN(b) == na {
						return true
					}
				}
			}
		}
		nt := NormalizeTitle(c.Title)
		if nt != "" && nt == NormalizeTitle(o.Title) && len(c.Authors) > 0 && len(o.Authors) > 0 &&
			authorOverlap(c.Authors, o.Authors) >= 0.5 {
			return true
		}
	}
	return false
}

// Completeness is how much a candidate says about itself, 0..1: summary, cover, authors, publisher,
// year, pages, series and position, volume count, status, language and ISBNs. It only breaks ties
// between equally good matches (see Rank); it is no evidence for the match.
func Completeness(c Candidate) float64 {
	var sum float64
	if n := len([]rune(c.Summary)); n > 0 {
		// A plot summary tells more than a blurb. Without the kind, the length decides.
		w := min(float64(n)/200, 1)
		switch c.SummaryKind {
		case SummaryPlot:
			w = max(w, 0.8)
		case SummaryBlurb:
			w = min(w, 0.7)
		}
		sum += 0.20 * w
	}
	for _, f := range []struct {
		ok bool
		w  float64
	}{
		{c.CoverURL != "", 0.12},
		{len(c.Authors) > 0, 0.12},
		{c.Publisher != "", 0.08},
		{c.Year > 0, 0.08},
		{c.Pages > 0, 0.06},
		{c.Series != "" && c.SeriesIndex != nil, 0.08},
		{c.SeriesCount > 0, 0.06},
		{c.Status != "", 0.04},
		{LanguageCode(c.Language) != "", 0.06},
		{len(c.ISBNs) > 0, 0.10},
	} {
		if f.ok {
			sum += f.w
		}
	}
	return math.Round(min(sum, 1)*1000) / 1000
}
