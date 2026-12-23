package metadata

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Merging of search hits that name the same work: other editions, translations or the same entry at
// another provider.

func editionOf(c Candidate, ref ProviderRef) Edition {
	e := Edition{Provider: c.Provider, ProviderName: ref.Name, ExternalID: c.ExternalID, Title: c.Title, Year: c.Year, CoverURL: c.CoverURL}
	for _, s := range c.ISBNs {
		if e.ISBN = NormalizeISBN(s); e.ISBN != "" {
			break
		}
	}
	return e
}

// MergeHits merges hits that are the same work, transitively (A~B by ISBN and B~C by title merges
// all three). The hit with the best score stays primary, the others fill its gaps and are listed as
// editions. Hits of different non-book media types (manga against comic) are never merged. The
// result keeps the order of the first member of each group.
func MergeHits(hits []Hit) []Hit {
	parent := make([]int, len(hits))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	// kind is the manga or comic type of a group, "" while it only has books.
	kind := make([]MediaType, len(hits))
	for i, h := range hits {
		if h.MediaType != MediaBook {
			kind[i] = h.MediaType
		}
	}
	members := make([][]int, len(hits))
	titles := make([]workTitle, len(hits))
	collected := make([]bool, len(hits))
	for i, h := range hits {
		members[i], collected[i] = []int{i}, IsCollection(h.Title)
		titles[i] = splitWorkTitle(ParseTitle(h.Title).Title)
	}
	// conflict reports whether two groups hold members that must not end up together: different
	// subtitles or incompatible authors.
	conflict := func(a, b []int) bool {
		for _, x := range a {
			for _, y := range b {
				if titles[x].sub && titles[y].sub && titles[x].full != titles[y].full {
					return true
				}
				if !authorsCompatible(hits[x].Authors, hits[y].Authors) {
					return true
				}
				// A collected edition is another thing than the work, and a series another than a book;
				// series of different media types are different ones.
				if collected[x] != collected[y] {
					return true
				}
				if hits[x].Kind != hits[y].Kind || (hits[x].Kind == KindSeries && hits[x].MediaType != hits[y].MediaType) {
					return true
				}
			}
		}
		return false
	}
	for i := range hits {
		for j := i + 1; j < len(hits); j++ {
			ri, rj := find(i), find(j)
			if ri == rj || !sameWork(hits[i].Candidate, hits[j].Candidate) {
				continue
			}
			// A manga and a comic are never the same work, not even through a book.
			if kind[ri] != "" && kind[rj] != "" && kind[ri] != kind[rj] {
				continue
			}
			if conflict(members[ri], members[rj]) {
				continue
			}
			parent[rj] = ri
			members[ri] = append(members[ri], members[rj]...)
			if kind[ri] == "" {
				kind[ri] = kind[rj]
			}
		}
	}
	groups := map[int][]int{}
	var roots []int
	for i := range hits {
		r := find(i)
		if _, ok := groups[r]; !ok {
			roots = append(roots, r)
		}
		groups[r] = append(groups[r], i)
	}
	out := make([]Hit, 0, len(roots))
	for _, r := range roots {
		group := groups[r]
		best := group[0]
		for _, m := range group[1:] {
			if hits[m].Score > hits[best].Score {
				best = m
			}
		}
		h := hits[best]
		h.Sources = slices.Clone(h.Sources)
		h.Editions = slices.Clone(h.Editions)
		if len(h.Editions) == 0 {
			h.Editions = []Edition{editionOf(h.Candidate, ProviderRef{})}
		}
		for _, m := range group {
			if m != best {
				mergeHit(&h, hits[m])
			}
		}
		// Count, status and the order of the refs follow the score: editions disagree on the count, so
		// the best hit that states one wins, not the largest.
		ranked := slices.Clone(group)
		slices.SortStableFunc(ranked, func(x, y int) int { return cmp.Compare(hits[y].Score, hits[x].Score) })
		h.Refs = nil
		for _, m := range ranked {
			if h.SeriesCount == 0 {
				h.SeriesCount = hits[m].SeriesCount
			}
			if h.Status == "" {
				h.Status = hits[m].Status
			}
			for _, ref := range hits[m].Refs {
				if !slices.ContainsFunc(h.Refs, func(r EntryRef) bool { return r.Provider == ref.Provider }) {
					h.Refs = append(h.Refs, ref)
				}
			}
		}
		slices.SortStableFunc(h.Editions, func(x, y Edition) int {
			switch {
			case x.Year == y.Year:
				return 0
			case x.Year == 0:
				return 1
			case y.Year == 0:
				return -1
			}
			return x.Year - y.Year
		})
		out = append(out, h)
	}
	return out
}

func mergeHit(h *Hit, o Hit) {
	for _, ref := range o.Sources {
		if !slices.ContainsFunc(h.Sources, func(r ProviderRef) bool { return r.ID == ref.ID }) {
			h.Sources = append(h.Sources, ref)
		}
	}
	eds := o.Editions
	if len(eds) == 0 {
		eds = []Edition{editionOf(o.Candidate, ProviderRef{})}
	}
	for _, e := range eds {
		if !slices.ContainsFunc(h.Editions, func(x Edition) bool { return x.Provider == e.Provider && x.ExternalID == e.ExternalID }) {
			h.Editions = append(h.Editions, e)
		}
	}
	if h.CoverURL == "" {
		h.CoverURL = o.CoverURL
	}
	if h.Summary == "" {
		h.Summary = o.Summary
	}
	if h.Year == 0 {
		h.Year = o.Year
	}
	if len(h.Authors) == 0 {
		h.Authors = o.Authors
	}
	for _, i := range o.ISBNs {
		if !slices.Contains(h.ISBNs, i) {
			h.ISBNs = append(h.ISBNs, i)
		}
	}
}

// sameWork tells whether two candidates are the same work: the same ISBN, or the same work title
// and volume by compatible authors.
func sameWork(a, b Candidate) bool {
	for _, x := range a.ISBNs {
		x = NormalizeISBN(x)
		if x != "" && slices.ContainsFunc(b.ISBNs, func(y string) bool { return NormalizeISBN(y) == x }) {
			return true
		}
	}
	pa, pb := ParseTitle(a.Title), ParseTitle(b.Title)
	if (pa.Volume == nil) != (pb.Volume == nil) || (pa.Volume != nil && *pa.Volume != *pb.Volume) {
		return false
	}
	ta, tb := splitWorkTitle(pa.Title), splitWorkTitle(pb.Title)
	if ta.main == "" || tb.main == "" {
		return false
	}
	// With subtitles on both sides the whole titles must agree ("Harry Potter: A" is not
	// "Harry Potter: B"); otherwise the main title of one is the title of the other.
	if ta.sub && tb.sub {
		if ta.full != tb.full {
			return false
		}
	} else if ta.main != tb.main {
		return false
	}
	return authorsCompatible(a.Authors, b.Authors)
}

type workTitle struct {
	main, full string
	sub        bool
}

// editionNoise are words at the end of a title that name the edition, not the work.
var editionNoise = []string{
	"kindle edition", "german edition", "english edition", "special edition", "illustrated edition",
	"roman", "paperback", "hardcover", "taschenbuch", "gebundene ausgabe", "ebook", "illustrated",
	"neuausgabe", "sonderausgabe", "jubilaeumsausgabe", "jubilaeumsedition", "edition", "ausgabe",
}

var subtitleSeps = []string{": ", " – ", " — ", " - "}

func splitWorkTitle(s string) workTitle {
	cut := -1
	for _, sep := range subtitleSeps {
		if i := strings.Index(s, sep); i > 0 && (cut < 0 || i < cut) {
			cut = i
		}
	}
	w := workTitle{full: cleanWorkTitle(s)}
	if cut > 0 {
		w.main = cleanWorkTitle(s[:cut])
		w.sub = w.full != w.main && w.main != ""
	}
	if w.main == "" {
		w.main = w.full
	}
	return w
}

// cleanWorkTitle normalizes a title and strips trailing edition words.
func cleanWorkTitle(s string) string {
	n := NormalizeTitle(s)
	for changed := true; changed; {
		changed = false
		for _, w := range editionNoise {
			if n == w {
				continue
			}
			if rest, ok := strings.CutSuffix(n, " "+w); ok {
				n, changed = rest, true
			}
		}
	}
	return n
}

// authorKey is the surname and first initial of a name written "Last, First" or "First Last".
func authorKey(name string) (surname, initial string) {
	var first string
	if i := strings.Index(name, ","); i >= 0 {
		surname, first = fold(name[:i]), fold(name[i+1:])
		if f := strings.Fields(surname); len(f) > 0 {
			surname = f[len(f)-1]
		}
	} else {
		toks := strings.Fields(fold(name))
		if len(toks) == 0 {
			return "", ""
		}
		surname = toks[len(toks)-1]
		first = strings.Join(toks[:len(toks)-1], " ")
	}
	if r, _ := utf8.DecodeRuneInString(first); r != utf8.RuneError {
		initial = string(r)
	}
	return surname, initial
}

// authorsCompatible is true when one side has no authors or two names share the surname and, if both
// have one, the first initial.
func authorsCompatible(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	for _, x := range a {
		sx, ix := authorKey(x)
		if sx == "" {
			continue
		}
		for _, y := range b {
			sy, iy := authorKey(y)
			if sx == sy && (ix == "" || iy == "" || ix == iy) {
				return true
			}
		}
	}
	return false
}

// StripEdition removes bracketed parts, a volume suffix and trailing edition words ("German Edition",
// "Taschenbuch") from a title, keeping its case and spelling.
func StripEdition(s string) string {
	s = ParseTitle(s).Title
	for changed := true; changed; {
		changed = false
		low := strings.ToLower(s)
		for _, w := range editionNoise {
			if len(low) != len(s) || low == w {
				continue
			}
			if strings.HasSuffix(low, " "+w) {
				s = strings.TrimRight(s[:len(s)-len(w)-1], " -–—:,._")
				changed = true
				break
			}
		}
	}
	return s
}

// SearchTitle is a title as a search term: without edition words and without a subtitle after ":" or a
// dash ("Dune: Roman" -> "Dune"), keeping its case and spelling.
func SearchTitle(s string) string {
	s = StripEdition(s)
	cut := -1
	for _, sep := range subtitleSeps {
		if i := strings.Index(s, sep); i > 0 && (cut < 0 || i < cut) {
			cut = i
		}
	}
	if cut > 0 {
		s = s[:cut]
	}
	return strings.TrimSpace(s)
}
