package metadata_test

import (
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func hitOf(provider, id, title string, score float64, authors []string, isbns ...string) metadata.Hit {
	c := metadata.Candidate{Provider: provider, ExternalID: id, Title: title, Authors: authors, ISBNs: isbns, Score: score}
	return metadata.Hit{Candidate: c, MediaType: metadata.MediaBook, Sources: []metadata.ProviderRef{{ID: provider, Name: provider}},
		Editions: []metadata.Edition{{Provider: provider, ExternalID: id, Title: title}}}
}

func TestMergeHits(t *testing.T) {
	rowling := []string{"J.K. Rowling"}
	for _, c := range []struct {
		name string
		a, b metadata.Hit
		want bool
	}{
		{"edition noise", hitOf("a", "1", "Der Hobbit (German Edition)", 1, []string{"J.R.R. Tolkien"}), hitOf("b", "2", "Der Hobbit [Taschenbuch]", 1, []string{"Tolkien, J.R.R."}), true},
		{"trailing words", hitOf("a", "1", "Momo Roman", 1, nil), hitOf("b", "2", "Momo", 1, nil), true},
		{"subtitle", hitOf("a", "1", "Dune: Der Wüstenplanet", 1, []string{"Frank Herbert"}), hitOf("b", "2", "Dune", 1, []string{"Frank Herbert"}), true},
		{"last first", hitOf("a", "1", "Harry Potter", 1, []string{"Rowling, J. K."}), hitOf("b", "2", "Harry Potter", 1, rowling), true},
		{"full first name", hitOf("a", "1", "Harry Potter", 1, []string{"Joanne K. Rowling"}), hitOf("b", "2", "Harry Potter", 1, rowling), true},
		{"other volume", hitOf("a", "1", "Berserk Vol. 3", 1, nil), hitOf("b", "2", "Berserk Vol. 4", 1, nil), false},
		{"volume against none", hitOf("a", "1", "Berserk Band 3", 1, nil), hitOf("b", "2", "Berserk", 1, nil), false},
		{"volume in parens", hitOf("a", "1", "Berserk Vol. 3", 1, nil), hitOf("b", "2", "Berserk (Band 3)", 1, nil), false},
		{"other author", hitOf("a", "1", "Phoenix", 1, []string{"Anna Meier"}), hitOf("b", "2", "Phoenix", 1, []string{"Bernd Schulz"}), false},
		{"two subtitles", hitOf("a", "1", "Harry Potter: Stone", 1, rowling), hitOf("b", "2", "Harry Potter: Chamber", 1, rowling), false},
		{"isbn", hitOf("a", "1", "One", 1, nil, "978-0-441-01359-3"), hitOf("b", "2", "Other", 1, nil, "0441013597"), true},
	} {
		got := metadata.MergeHits([]metadata.Hit{c.a, c.b})
		if (len(got) == 1) != c.want {
			t.Errorf("%s: %d hits, want merged=%v", c.name, len(got), c.want)
		}
	}
}

func TestMergeHitsTransitive(t *testing.T) {
	a := hitOf("a", "1", "Foo", 0.5, nil, "9780441013593")
	a.Year, a.Editions[0].Year = 2010, 2010
	b := hitOf("b", "2", "Completely Different", 0.9, nil, "9780441013593", "9783161484100")
	b.Year, b.Editions[0].Year = 1999, 1999
	c := hitOf("c", "3", "Another", 0.2, nil, "9783161484100")
	d := hitOf("d", "4", "Unrelated", 0.1, nil)
	got := metadata.MergeHits([]metadata.Hit{a, b, c, d})
	if len(got) != 2 {
		t.Fatalf("got %d hits: %+v", len(got), got)
	}
	m := got[0]
	if m.Title != "Completely Different" || len(m.Editions) != 3 || len(m.Sources) != 3 || m.Editions[0].Year != 1999 || m.Editions[1].Year != 2010 {
		t.Fatalf("merged: %+v", m)
	}
	if m.Editions[2].Year != 0 || m.Year != 1999 {
		t.Fatalf("merged years: %+v", m)
	}
}

func TestMergeHitsMediaTypes(t *testing.T) {
	book := hitOf("a", "1", "Berserk", 0.4, nil)
	manga := hitOf("b", "2", "Berserk", 0.8, nil)
	manga.MediaType = metadata.MediaManga
	comic := hitOf("c", "3", "Berserk", 0.7, nil)
	comic.MediaType = metadata.MediaComic
	if got := metadata.MergeHits([]metadata.Hit{book, manga, comic}); len(got) != 2 || got[0].MediaType != metadata.MediaManga || len(got[0].Editions) != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestMergeHitsKeepsSubtitlesApart(t *testing.T) {
	rowling := []string{"J.K. Rowling"}
	got := metadata.MergeHits([]metadata.Hit{
		hitOf("a", "1", "Harry Potter", 0.5, rowling),
		hitOf("b", "2", "Harry Potter: Der Stein der Weisen", 0.5, rowling),
		hitOf("c", "3", "Harry Potter: Die Kammer des Schreckens", 0.5, rowling),
	})
	if len(got) != 2 {
		t.Fatalf("got %d hits: %+v", len(got), got)
	}
	for _, h := range got {
		if len(h.Editions) > 2 {
			t.Fatalf("different subtitles chained: %+v", h)
		}
	}
	// Incompatible authors must not chain through a third hit without authors.
	got = metadata.MergeHits([]metadata.Hit{
		hitOf("a", "1", "Phoenix", 0.5, []string{"Anna Meier"}),
		hitOf("b", "2", "Phoenix", 0.5, nil),
		hitOf("c", "3", "Phoenix", 0.5, []string{"Bernd Schulz"}),
	})
	if len(got) != 2 {
		t.Fatalf("authors chained: %d hits", len(got))
	}
}
