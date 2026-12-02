package metadata

import (
	"slices"
	"strings"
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

// authorOverlap is the share of wanted authors that appear among have (0..1). Names are compared
// ignoring order and diacritics, with some tolerance for typos.
func authorOverlap(want, have []string) float64 {
	if len(want) == 0 || len(have) == 0 {
		return 0
	}
	hn := make([]string, len(have))
	for i, h := range have {
		hn[i] = normalizePerson(h)
	}
	found := 0
	for _, w := range want {
		wn := normalizePerson(w)
		if wn == "" {
			continue
		}
		for _, h := range hn {
			if jaroWinkler(wn, h) >= 0.92 {
				found++
				break
			}
		}
	}
	return float64(found) / float64(len(want))
}
