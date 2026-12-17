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
		{"Mark-Uwe Kling", "Marc-Uwe Kling", MatchSimilar},
		{"Kling, Marc-Uwe", "Mark-Uwe Kling", MatchSimilar},
		{"Marc Uwe Kling", "Marcuwe Kling", MatchSimilar},
		{"Hans Müller", "Hans Mueller", MatchSimilar},
		{"Hans Müller", "Hans Muller", MatchSame},
		{"Müller, Hans", "Hans Mueller", MatchSimilar},
		{"Ryou Takahashi", "Ryo Takahashi", MatchSimilar},
		{"Ohno Shuu", "Ono Shu", MatchSimilar},
		{"Philip Dick", "Filip Dick", MatchSimilar},
		{"Stephen King", "Stephen Edwin King", MatchSimilar},
		{"George Martin", "George R. R. Martin", MatchSimilar},
		{"Stephan Kling", "Stephen Klinge", MatchNone},
		{"Marc-Uwe Kling", "Marc-Uwe Klinge", MatchSimilar},
		{"Alexander Hamilton", "Alexnader Hamilton", MatchSimilar},
		{"John Smith", "Jon Smyth", MatchSimilar},
		{"Marc-Uwe Kling", "Mark-Uwe Klinge", MatchSimilar},
		{"Alexander Hamilton", "Alexandre Hamiltom", MatchNone},
		{"John Smith Jr.", "John Ronald Smith Jr.", MatchSimilar},
		{"John Smith Jr.", "John Ronald Smith", MatchNone},
		{"Muller", "Mueller", MatchSimilar},
		{"Eiichiro Oda", "Eiichiro Oda Jr.", MatchNone},
		{"Ootomo Sorin", "Ohtomo Sorin", MatchSimilar},
		{"Ōtomo Sorin", "Outomo Sorin", MatchSimilar},
		{"Otomo Sorin", "Ootomo Sorin", MatchSimilar},
		{"Yūki Tanaka", "Yuuki Tanaka", MatchSimilar},
		{"Yuki Tanaka", "Yuuki Tanaka", MatchSimilar},
		{"Kyōko Sato", "Kyouko Sato", MatchSimilar},
		{"Kyouko Sato", "Kyoko Sato", MatchSimilar},
		{"Shimbo Ken", "Shinbo Ken", MatchSimilar},
		{"Sampei Shirato", "Sanpei Shirato", MatchSimilar},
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

func TestDuplicateGroupsSimilarIsWeak(t *testing.T) {
	all := []NamedAuthor{
		{1, []string{"Marc-Uwe Kling"}},
		{2, []string{"Mark-Uwe Kling"}},
		{3, []string{"Hans Müller"}},
		{4, []string{"Mueller, Hans"}},
		{5, []string{"Hans Muller"}},
		{6, []string{"Someone Else"}},
		{7, []string{"Stephen King"}},
		{8, []string{"Stephen Edwin King"}},
	}
	got := DuplicateGroups(all)
	if len(got) != 3 {
		t.Fatalf("groups = %+v", got)
	}
	if g := got[0]; len(g.IDs) != 2 || g.Likely {
		t.Errorf("kling group = %+v", g)
	}
	if g := got[1]; len(g.IDs) != 3 || g.Likely {
		t.Errorf("mueller group = %+v", g)
	}
	if g := got[2]; len(g.IDs) != 2 || g.Likely {
		t.Errorf("king group = %+v", g)
	}
}

func TestFoldToken(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"mark", "mark"}, {"marc", "mark"}, {"mueller", "muler"}, {"muller", "muler"}, {"strasse", "strase"}, {"straße", "strase"},
		{"philipp", "filip"}, {"thomas", "tomas"}, {"jack", "jak"}, {"chris", "chris"}, {"yuki", "iuki"},
		{"otomo", "otomo"}, {"ootomo", "otomo"}, {"outomo", "otomo"}, {"ohtomo", "otomo"}, {"ono", "ono"}, {"ohno", "ono"},
		{"yuki", "iuki"}, {"yuuki", "iuki"}, {"kyoko", "kioko"}, {"kyouko", "kioko"}, {"ryou", "rio"}, {"ryo", "rio"},
		{"shuu", "shu"}, {"shu", "shu"}, {"shimbo", "shinbo"}, {"sampei", "sanpei"}, {"oh", "o"}, {"ohara", "ohara"},
		{"saito", "saito"}, {"saitou", "saito"}, {"kaa", "ka"}, {"ii", "i"},
	} {
		if got := foldToken(c.in); got != c.want {
			t.Errorf("foldToken(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	for _, g := range [][]string{{"otomo", "ootomo", "outomo", "ohtomo"}, {"yuki", "yuuki"}, {"kyoko", "kyouko", "kyooko"}} {
		for _, x := range g[1:] {
			if foldToken(x) != foldToken(g[0]) {
				t.Errorf("foldToken(%q) != foldToken(%q)", x, g[0])
			}
		}
	}
}

func TestOrderKey(t *testing.T) {
	same := [][]string{
		{"Stephen King", "King, Stephen", "KING Stephen", "stephen  king", "King; Stephen"},
		{"J. R. R. Tolkien", "Tolkien, J.R.R.", "J.R.R. Tolkien"},
		{"Furudate Haruichi", "Haruichi Furudate", "FURUDATE, Haruichi"},
		{"Marc-Uwe Kling", "Kling, Marc Uwe"},
		{"Éric Müller", "MÜLLER, éric"},
	}
	for _, g := range same {
		for _, n := range g[1:] {
			if OrderKey(g[0]) != OrderKey(n) || OrderKey(n) == "" {
				t.Errorf("%q and %q: %q vs %q", g[0], n, OrderKey(g[0]), OrderKey(n))
			}
		}
	}
	for _, p := range [][2]string{
		{"José Saramago", "Jose Saramago"}, // accents only make a suggestion
		{"Hans Müller", "Hans Mueller"},
		{"Stephen King", "King"},
		{"Stephen King", "Stephen Kind"},
		{"Tolkien", "Tolkien, J. R. R."},
	} {
		if OrderKey(p[0]) == OrderKey(p[1]) {
			t.Errorf("%q and %q must differ", p[0], p[1])
		}
	}
	if OrderKey("Tolkien") != OrderKey("TOLKIEN") || OrderKey("...") != "" {
		t.Error("single word or no letters")
	}
}
