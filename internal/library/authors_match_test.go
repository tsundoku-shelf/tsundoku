package library

import "testing"

func TestCompareAuthorNames(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want AuthorMatch
	}{
		{"FURUDATE Haruichi", "Haruichi Furudate", MatchSame},
		{"Furudate, Haruichi", "Haruichi Furudate", MatchSame},
		{"Furudate, Haruichi", "FURUDATE Haruichi", MatchSame},
		{"Brontë, Charlotte", "Charlotte Bronte", MatchSame},
		{"J.R.R. Tolkien", "J. R. R. Tolkien", MatchSame},
		{"Tolkien, J. R. R.", "J. R. R. Tolkien", MatchSame},
		{"J. R. R. Tolkien", "John Ronald Reuel Tolkien", MatchInitials},
		{"Tolkien, John Ronald Reuel", "J. R. R. Tolkien", MatchInitials},
		{"J. Tolkien", "John Ronald Reuel Tolkien", MatchInitials},
		{"Stephen King", "S. King", MatchInitials},
		{"FURUDATE Haruichi", "H. Furudate", MatchInitials},
		{"H. Furudate", "FURUDATE Haruichi", MatchInitials},
		{"FURUDATE Haruichi", "Haruichi Oda", MatchNone},
		{"John Tolkien", "Jack Tolkien", MatchNone},
		{"J. R. R. Tolkien", "J. K. Rowling", MatchNone},
		{"J. R. R. Tolkien", "Christopher Tolkien", MatchNone},
		{"John Smith", "John Smith Jr.", MatchNone},
		{"Oda", "Eiichiro Oda", MatchNone},
		{"", "", MatchNone},
		{"...", "---", MatchNone},
	} {
		if got := CompareAuthorNames(c.a, c.b); got != c.want {
			t.Errorf("CompareAuthorNames(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestCompareAuthorsUsesAliases(t *testing.T) {
	if got := CompareAuthors([]string{"Haruichi Furudate", "Furudate Haruichi"}, []string{"FURUDATE Haruichi"}); got != MatchSame {
		t.Errorf("got %d", got)
	}
	if got := CompareAuthors([]string{"A B"}, []string{"C D"}); got != MatchNone {
		t.Errorf("got %d", got)
	}
}

func TestDuplicateGroups(t *testing.T) {
	all := []NamedAuthor{
		{1, []string{"FURUDATE Haruichi"}},
		{2, []string{"Stephen King"}},
		{3, []string{"Haruichi Furudate"}},
		{4, []string{"J. R. R. Tolkien"}},
		{5, []string{"Furudate, Haruichi"}},
		{6, []string{"John Ronald Reuel Tolkien"}},
		{7, []string{"Oda Eiichiro", "Eiichiro Oda"}},
		{8, []string{"Eiichiro Oda"}},
		{9, []string{"Someone Else"}},
	}
	got := DuplicateGroups(all)
	if len(got) != 3 {
		t.Fatalf("groups = %+v", got)
	}
	if g := got[0]; len(g.IDs) != 3 || !g.Likely {
		t.Errorf("furudate group = %+v", g)
	}
	if g := got[1]; len(g.IDs) != 2 || g.Likely {
		t.Errorf("tolkien group = %+v", g)
	}
	if g := got[2]; len(g.IDs) != 2 || !g.Likely {
		t.Errorf("oda group = %+v", g)
	}
	d := FindDuplicates(all[3], all)
	if len(d) != 1 || d[6] != MatchInitials {
		t.Errorf("duplicates of tolkien = %v", d)
	}
}
