package library

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// AuthorMatch tells how likely two author names are the same person.
type AuthorMatch int

const (
	// MatchNone: different names.
	MatchNone AuthorMatch = iota
	// MatchInitials: the surname is the same and the given names agree where both are given, but at least one of them
	// is an initial ("J. R. R. Tolkien" and "John Ronald Reuel Tolkien"). A weak suggestion.
	MatchInitials
	// MatchSimilar: spelling variants ("Marc-Uwe Kling" and "Mark-Uwe Kling", "Müller" and "Mueller", a missing middle
	// name, a small typo). A weak suggestion, see similarNames.
	MatchSimilar
	// MatchSame: the same words in any order, ignoring case, accents and punctuation ("FURUDATE Haruichi",
	// "Haruichi Furudate", "Furudate, Haruichi").
	MatchSame
)

// nameTokens splits a name into lower-case words without accents and punctuation.
func nameTokens(name string) []string {
	var sb strings.Builder
	for _, r := range norm.NFD.String(name) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			sb.WriteRune(unicode.ToLower(r))
		default:
			sb.WriteRune(' ')
		}
	}
	return strings.Fields(sb.String())
}

// NameSetKey is the same for names that differ only in case, accents, punctuation and the order of the words;
// "" for a name without letters.
func NameSetKey(name string) string {
	t := nameTokens(name)
	slices.Sort(t)
	return strings.Join(t, " ")
}

// OrderKey is the same for names that differ only in the order of their words, case and punctuation ("Stephen King",
// "King, Stephen", "KING Stephen", "Tolkien, J.R.R." and "J. R. R. Tolkien"): the lower-cased words, sorted. Unlike
// NameSetKey it keeps accents ("José" and "Jose" stay apart; that is only a suggestion, see CompareAuthorNames), so
// two names with the same key are safe to unify without asking. A one-word name only has the key of its case
// variants. "" for a name without letters.
func OrderKey(name string) string {
	var sb strings.Builder
	for _, r := range norm.NFC.String(name) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r):
			sb.WriteRune(unicode.ToLower(r))
		default:
			sb.WriteRune(' ')
		}
	}
	t := strings.Fields(sb.String())
	slices.Sort(t)
	return strings.Join(t, " ")
}

// surnameAndGiven splits a name into surname and given names ("Tolkien, J. R. R." and "J. R. R. Tolkien" alike) and
// reports a generational suffix ("jr") that stands behind the surname, "" if there is none.
func surnameAndGiven(name string) (surname string, given []string, suffix string) {
	if f := strings.Fields(name); !strings.Contains(name, ",") {
		if i := capitalisedSurname(f); i >= 0 {
			// "FURUDATE Haruichi": the capitalised word is the surname wherever it stands.
			if g := nameTokens(strings.Join(append(append([]string{}, f[:i]...), f[i+1:]...), " ")); len(g) > 0 {
				if s := nameTokens(f[i]); len(s) > 0 {
					return strings.Join(s, " "), g, ""
				}
			}
		}
	}
	t := nameTokens(naturalName(name))
	if len(t) < 2 {
		return "", nil, ""
	}
	cut := len(t) - 1
	if cut >= 2 && nameSuffixes[t[cut]] {
		suffix = t[cut]
		cut--
	}
	return t[cut], t[:cut], suffix
}

// vowels are the letters after which "oh" is not a long "o" of its own.
func isVowel(r rune) bool { return strings.ContainsRune("aeiou", r) }

// foldToken maps a token of nameTokens (lower case, no accents) to a spelling-independent form, so that variants of
// a name fold to the same string: "ß" to "ss", "ph" to "f", "th" to "t", "ck" and "c" to "k" ("ch" stays), "y" to "i",
// the German transliterations "ae", "oe", "ue" to "a", "o", "u" ("Müller", "Mueller", "Muller"), the Japanese long
// vowels "ou" and "oh" (before a consonant or at the end) to "o" ("Ryou", "Ohno", "Ootomo"), "mb" and "mp" to "nb" and
// "np" (Hepburn: "Shimbo", "Sampei"), and doubled letters to one ("Shuu", "Yuuki").
func foldToken(t string) string {
	r := strings.NewReplacer("ß", "ss", "ae", "a", "oe", "o", "ue", "u", "ph", "f", "th", "t", "ck", "k", "ch", "ch", "c", "k", "y", "i", "ou", "o", "mb", "nb", "mp", "np")
	t = r.Replace(t)
	// "oh" before a consonant or at the end.
	rs := []rune(t)
	out := make([]rune, 0, len(rs))
	for i := 0; i < len(rs); i++ {
		out = append(out, rs[i])
		if rs[i] == 'o' && i+1 < len(rs) && rs[i+1] == 'h' && (i+2 >= len(rs) || !isVowel(rs[i+2])) {
			i++
		}
	}
	// Doubled letters.
	res := out[:0]
	for i, c := range out {
		if i > 0 && c == out[i-1] {
			continue
		}
		res = append(res, c)
	}
	return string(res)
}

// FoldNameWord is the spelling-independent form of one word of a name (lower case, no accents), see foldToken.
func FoldNameWord(word string) string { return foldToken(word) }

// foldTokens folds every token.
func foldTokens(t []string) []string {
	out := make([]string, len(t))
	for i, x := range t {
		out[i] = foldToken(x)
	}
	return out
}

// foldedSetKey is NameSetKey of the folded words.
func foldedSetKey(name string) string {
	t := foldTokens(nameTokens(name))
	slices.Sort(t)
	return strings.Join(t, " ")
}

// foldedConcatKey is the folded words of the name in natural order without spaces ("Marc Uwe Kling" and "Marcuwe
// Kling" alike).
func foldedConcatKey(name string) string {
	return strings.Join(foldTokens(nameTokens(naturalName(name))), "")
}

// foldedSurnameAndGiven is surnameAndGiven with folded words; "" if the name has no surname and given name.
func foldedSurnameAndGiven(name string) (surname string, given []string, suffix string) {
	s, g, suf := surnameAndGiven(name)
	if s == "" {
		return "", nil, ""
	}
	return strings.Join(foldTokens(strings.Fields(s)), " "), foldTokens(g), suf
}

// editDistance is the Damerau-Levenshtein distance (adjacent swaps count one) of two words.
func editDistance(a, b string) int {
	x, y := []rune(a), []rune(b)
	d := make([][]int, len(x)+1)
	for i := range d {
		d[i] = make([]int, len(y)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(x); i++ {
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(x)][len(y)]
}

// closeWords reports whether two folded words are equal or a small typo apart: no difference is allowed for words
// shorter than 5 letters, one for 5 to 8 and two from 9 letters on. The first letters must agree.
func closeWords(a, b string) bool {
	if a == b {
		return true
	}
	x, y := []rune(a), []rune(b)
	if len(x) == 0 || len(y) == 0 || x[0] != y[0] {
		return false
	}
	allowed := 0
	switch n := min(len(x), len(y)); {
	case n >= 9:
		allowed = 2
	case n >= 5:
		allowed = 1
	}
	return editDistance(a, b) <= allowed
}

// closeLists reports whether two lists of folded words have the same length and every pair is close.
func closeLists(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !closeWords(a[i], b[i]) {
			return false
		}
	}
	return true
}

// isSubsequence reports whether the words of short appear in long in the same order.
func isSubsequence(short, long []string) bool {
	i := 0
	for _, w := range long {
		if i < len(short) && short[i] == w {
			i++
		}
	}
	return i == len(short)
}

// similarNames reports whether two names (both with letters) are spelling variants of each other:
// the same folded words in any order; the same folded words ignoring spaces; the same folded surname and given names
// that are close; the same folded given names and close surnames (never both fuzzy); or the same folded surname and
// first given name where one name lacks some of the other's further given names. Names with different suffixes
// ("Jr.") never match, nor do single words except for the first two rules.
func similarNames(a, b string) bool {
	sa, ga, xa := foldedSurnameAndGiven(a)
	sb, gb, xb := foldedSurnameAndGiven(b)
	if xa != xb {
		return false
	}
	if foldedSetKey(a) == foldedSetKey(b) || foldedConcatKey(a) == foldedConcatKey(b) {
		return true
	}
	if sa == "" || sb == "" || len(ga) == 0 || len(gb) == 0 {
		return false
	}
	if sa == sb {
		if closeLists(ga, gb) {
			return true
		}
		if ga[0] == gb[0] {
			if len(ga) <= len(gb) {
				return isSubsequence(ga, gb)
			}
			return isSubsequence(gb, ga)
		}
		return false
	}
	return slices.Equal(ga, gb) && closeWords(sa, sb)
}

// initialsAgree reports whether two lists of given names fit together: in the common length every pair is the same
// word or one of them is an initial with the same letter, and at least one pair has an initial.
func initialsAgree(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	sawInitial := false
	for i := 0; i < min(len(a), len(b)); i++ {
		x, y := a[i], b[i]
		if x == y {
			continue
		}
		xi, yi := len([]rune(x)) == 1, len([]rune(y)) == 1
		if !xi && !yi {
			return false
		}
		if string([]rune(x)[0]) != string([]rune(y)[0]) {
			return false
		}
		sawInitial = true
	}
	return sawInitial
}

// CompareAuthorNames compares two names of authors.
func CompareAuthorNames(a, b string) AuthorMatch {
	ka, kb := NameSetKey(a), NameSetKey(b)
	if ka == "" || kb == "" {
		return MatchNone
	}
	if ka == kb {
		return MatchSame
	}
	sa, ga, _ := surnameAndGiven(a)
	sb, gb, _ := surnameAndGiven(b)
	if sa != "" && sa == sb && initialsAgree(ga, gb) {
		return MatchInitials
	}
	if similarNames(a, b) {
		return MatchSimilar
	}
	return MatchNone
}

// CompareAuthors compares two authors by their names and all their alternative spellings; the best match counts.
func CompareAuthors(namesA, namesB []string) AuthorMatch {
	best := MatchNone
	for _, a := range namesA {
		for _, b := range namesB {
			if m := CompareAuthorNames(a, b); m > best {
				best = m
				if best == MatchSame {
					return best
				}
			}
		}
	}
	return best
}

// NamedAuthor is an author with every name it is known by (its name and its alternative spellings).
type NamedAuthor struct {
	ID    int64
	Names []string
}

// FindDuplicates returns the authors of all that are likely the same person as target, with how sure that is.
func FindDuplicates(target NamedAuthor, all []NamedAuthor) map[int64]AuthorMatch {
	out := map[int64]AuthorMatch{}
	for _, o := range all {
		if o.ID == target.ID {
			continue
		}
		if m := CompareAuthors(target.Names, o.Names); m != MatchNone {
			out[o.ID] = m
		}
	}
	return out
}

// DuplicateGroup is a set of authors that are likely one person. Likely is false if some of them are only linked by
// initials ("J. R. R. Tolkien" and "John Ronald Reuel Tolkien") or similar spelling.
type DuplicateGroup struct {
	IDs    []int64
	Likely bool
}

// DuplicateGroups finds the groups of likely duplicates among authors, in the order of their first member.
func DuplicateGroups(all []NamedAuthor) []DuplicateGroup {
	parent := make([]int, len(all))
	weak := make([]bool, len(all)) // by root: a link of the group is weak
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
	union := func(a, b int, m AuthorMatch) {
		ra, rb := find(a), find(b)
		w := weak[ra] || weak[rb] || m != MatchSame
		if ra != rb {
			parent[rb] = ra
		}
		weak[ra] = w
	}
	// Candidates share a set of words (exactly: the same person; folded, without spaces, by folded surname or by
	// folded given names: to be compared).
	bySet := map[string][]int{}
	buckets := map[string][]int{}
	add := func(m map[string][]int, seen map[string]bool, k string, i int) {
		if k != "" && !seen[k] {
			seen[k] = true
			m[k] = append(m[k], i)
		}
	}
	for i, a := range all {
		seen := map[string]bool{}
		for _, n := range a.Names {
			add(bySet, seen, NameSetKey(n), i)
			if NameSetKey(n) == "" {
				continue
			}
			add(buckets, seen, "s:"+foldedSetKey(n), i)
			add(buckets, seen, "c:"+foldedConcatKey(n), i)
			if s, g, _ := foldedSurnameAndGiven(n); s != "" {
				add(buckets, seen, "n:"+s, i)
				if len(g) > 0 {
					add(buckets, seen, "g:"+strings.Join(g, " "), i)
				}
			}
		}
	}
	for _, idx := range bySet {
		for _, j := range idx[1:] {
			union(idx[0], j, MatchSame)
		}
	}
	for _, idx := range buckets {
		for x, i := range idx {
			for _, j := range idx[x+1:] {
				if find(i) == find(j) {
					continue
				}
				if m := CompareAuthors(all[i].Names, all[j].Names); m != MatchNone {
					union(i, j, m)
				}
			}
		}
	}
	members := map[int][]int64{}
	var roots []int
	for i, a := range all {
		r := find(i)
		if _, ok := members[r]; !ok {
			roots = append(roots, r)
		}
		members[r] = append(members[r], a.ID)
	}
	var out []DuplicateGroup
	for _, r := range roots {
		if len(members[r]) > 1 {
			out = append(out, DuplicateGroup{IDs: members[r], Likely: !weak[r]})
		}
	}
	return out
}
