package metadata

import (
	"slices"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// jaroWinkler is the Jaro-Winkler similarity of two strings (0..1), computed on runes.
func jaroWinkler(a, b string) float64 {
	if a == b {
		return 1
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 {
		return 0
	}
	window := max(max(len(ra), len(rb))/2-1, 0)
	ma, mb := make([]bool, len(ra)), make([]bool, len(rb))
	matches := 0
	for i := range ra {
		lo, hi := max(0, i-window), min(len(rb), i+window+1)
		for j := lo; j < hi; j++ {
			if mb[j] || ra[i] != rb[j] {
				continue
			}
			ma[i], mb[j] = true, true
			matches++
			break
		}
	}
	if matches == 0 {
		return 0
	}
	trans, k := 0, 0
	for i := range ra {
		if !ma[i] {
			continue
		}
		for !mb[k] {
			k++
		}
		if ra[i] != rb[k] {
			trans++
		}
		k++
	}
	m := float64(matches)
	jaro := (m/float64(len(ra)) + m/float64(len(rb)) + (m-float64(trans)/2)/m) / 3
	prefix := 0
	for prefix < min(4, min(len(ra), len(rb))) && ra[prefix] == rb[prefix] {
		prefix++
	}
	return jaro + float64(prefix)*0.1*(1-jaro)
}

// tokenScore compares the words of two normalized titles regardless of their order: the Dice
// coefficient over words, where words that are almost equal (typos, plural) count as equal. If all
// words of the shorter title occur in the longer one ("Berserk" in "Berserk Deluxe Edition") the
// score is at least 0.8, a good hint but not enough to apply it blindly.
func tokenScore(a, b string) float64 {
	ta, tb := strings.Fields(a), strings.Fields(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	short, long := ta, tb
	if len(short) > len(long) {
		short, long = long, short
	}
	used := make([]bool, len(long))
	common := 0
	for _, w := range short {
		best, bi := 0.0, -1
		for i, x := range long {
			if used[i] {
				continue
			}
			if s := jaroWinkler(w, x); s > best {
				best, bi = s, i
			}
		}
		if bi >= 0 && best >= 0.92 {
			used[bi] = true
			common++
		}
	}
	dice := 2 * float64(common) / float64(len(ta)+len(tb))
	if common == len(short) && len(short) < len(long) {
		return max(dice, 0.8+0.15*float64(len(short))/float64(len(long)))
	}
	return dice
}

// TitleSimilarity compares two titles (0..1) after normalization: the best of Jaro-Winkler on the
// whole string, the order-independent word score, and the same on the romaji-folded form.
func TitleSimilarity(a, b string) float64 {
	na, nb := NormalizeTitle(a), NormalizeTitle(b)
	if na == "" || nb == "" {
		return 0
	}
	if na == nb {
		return 1
	}
	ra, rb := romajiKey(na), romajiKey(nb)
	if ra == rb {
		return 0.98
	}
	return max(textScore(na, nb), 0.97*textScore(ra, rb))
}

// textScore is the better of Jaro-Winkler and the word score. Jaro-Winkler rewards a common prefix,
// which long titles of the same series ("Harry Potter und ...") share; for titles of three or more
// words only the word score is used, as it tolerates typos per word.
func textScore(a, b string) float64 {
	ts := tokenScore(a, b)
	if min(len(strings.Fields(a)), len(strings.Fields(b))) >= 3 {
		return ts
	}
	// Jaro-Winkler is too generous when one string is much longer than the other.
	la, lb := float64(len([]rune(a))), float64(len([]rune(b)))
	ratio := min(la, lb) / max(la, lb)
	return max(ts, jaroWinkler(a, b)*min(1, 0.4+ratio))
}

// bestTitleSimilarity compares query to the title and every alternative title of a candidate.
func bestTitleSimilarity(query string, titles ...string) float64 {
	best := 0.0
	for _, t := range titles {
		best = max(best, TitleSimilarity(query, t))
	}
	return best
}

// normalizePerson turns "Pratchett, Terry" and "Terry Pratchett" into the same sorted word list.
func normalizePerson(name string) string {
	if i := strings.Index(name, ","); i > 0 {
		name = name[i+1:] + " " + name[:i]
	}
	w := strings.Fields(fold(name))
	slices.Sort(w)
	return strings.Join(w, " ")
}

// placeholderAuthors are names that stand for "nobody in particular".
var placeholderAuthors = map[string]bool{
	"unknown": true, "unknown author": true, "unbekannt": true, "unbekannter autor": true,
	"anonymous": true, "anonym": true, "various": true, "various authors": true, "diverse": true,
	"div.": true, "verschiedene": true, "n/a": true,
}

// namedAuthors is names without blanks and placeholders.
func namedAuthors(names []string) []string {
	var out []string
	for _, n := range names {
		if key := strings.ToLower(strings.Join(strings.Fields(n), " ")); key != "" && !placeholderAuthors[key] {
			out = append(out, n)
		}
	}
	return out
}

// samePerson compares two author names like the library does (order, accents, spelling variants,
// initials).
func samePerson(a, b string) bool {
	if library.CompareAuthorNames(a, b) != library.MatchNone {
		return true
	}
	na := normalizePerson(a)
	return na != "" && na == normalizePerson(b)
}

// authorOverlap is the share of wanted authors that appear among have (0..1), under their name or one
// of their aliases (which may be nil). Placeholder names count on neither side.
func authorOverlap(want, have []string, aliases map[string][]string) float64 {
	want, have = namedAuthors(want), namedAuthors(have)
	if len(want) == 0 || len(have) == 0 {
		return 0
	}
	found := 0
	for _, w := range want {
		if slices.ContainsFunc(append([]string{w}, aliases[w]...), func(n string) bool {
			return slices.ContainsFunc(have, func(h string) bool { return samePerson(n, h) })
		}) {
			found++
		}
	}
	return float64(found) / float64(len(want))
}

// authorsUnjudgeable reports whether two author lists without a name in common cannot be called
// different: one side names nobody, the scripts differ, or one side only has a single word (usually
// the surname) of a name on the other side.
func authorsUnjudgeable(want, have []string, aliases map[string][]string) bool {
	want, have = namedAuthors(want), namedAuthors(have)
	if len(want) == 0 || len(have) == 0 || hasNonLatin(want) != hasNonLatin(have) {
		return true
	}
	all := slices.Clone(want)
	for _, w := range want {
		all = append(all, namedAuthors(aliases[w])...)
	}
	return oneWordOf(all, have) || oneWordOf(have, all)
}

// oneWordOf reports whether a single-word name of a is one of the words of a name of b.
func oneWordOf(a, b []string) bool {
	for _, n := range a {
		w := normalizePerson(n)
		if w == "" || strings.Contains(w, " ") {
			continue
		}
		for _, m := range b {
			if slices.Contains(strings.Fields(normalizePerson(m)), w) {
				return true
			}
		}
	}
	return false
}

// typedAuthors are the authors whose name (at least two words) stands completely in the text.
func typedAuthors(text string, authors []string) []string {
	words := strings.Fields(fold(text))
	var out []string
	for _, a := range namedAuthors(authors) {
		name := strings.Fields(fold(a))
		if len(name) >= 2 && !slices.ContainsFunc(name, func(w string) bool { return !slices.Contains(words, w) }) {
			out = append(out, a)
		}
	}
	return out
}
