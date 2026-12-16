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
	// is an initial ("J. R. R. Tolkien" and "John Ronald Reuel Tolkien"). A weaker suggestion.
	MatchInitials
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

// surnameAndGiven splits a name into surname and given names ("Tolkien, J. R. R." and "J. R. R. Tolkien" alike).
func surnameAndGiven(name string) (surname string, given []string) {
	if f := strings.Fields(name); !strings.Contains(name, ",") {
		if i := capitalisedSurname(f); i >= 0 {
			// "FURUDATE Haruichi": the capitalised word is the surname wherever it stands.
			if g := nameTokens(strings.Join(append(append([]string{}, f[:i]...), f[i+1:]...), " ")); len(g) > 0 {
				if s := nameTokens(f[i]); len(s) > 0 {
					return strings.Join(s, " "), g
				}
			}
		}
	}
	t := nameTokens(naturalName(name))
	if len(t) < 2 {
		return "", nil
	}
	cut := len(t) - 1
	if cut >= 2 && nameSuffixes[t[cut]] {
		cut--
	}
	return t[cut], t[:cut]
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
	sa, ga := surnameAndGiven(a)
	sb, gb := surnameAndGiven(b)
	if sa != "" && sa == sb && initialsAgree(ga, gb) {
		return MatchInitials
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
// initials ("J. R. R. Tolkien" and "John Ronald Reuel Tolkien").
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
		w := weak[ra] || weak[rb] || m == MatchInitials
		if ra != rb {
			parent[rb] = ra
		}
		weak[ra] = w
	}
	// Candidates share a set of words or a surname.
	bySet := map[string][]int{}
	bySurname := map[string][]int{}
	for i, a := range all {
		seenSet, seenSur := map[string]bool{}, map[string]bool{}
		for _, n := range a.Names {
			if k := NameSetKey(n); k != "" && !seenSet[k] {
				seenSet[k] = true
				bySet[k] = append(bySet[k], i)
			}
			if s, _ := surnameAndGiven(n); s != "" && !seenSur[s] {
				seenSur[s] = true
				bySurname[s] = append(bySurname[s], i)
			}
		}
	}
	for _, idx := range bySet {
		for _, j := range idx[1:] {
			union(idx[0], j, MatchSame)
		}
	}
	for _, idx := range bySurname {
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
