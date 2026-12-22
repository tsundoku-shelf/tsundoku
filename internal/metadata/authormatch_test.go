package metadata_test

import (
	"context"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

func TestAuthorNames(t *testing.T) {
	const match, mismatch, unknown = metadata.VerdictMatch, metadata.VerdictMismatch, ""
	for _, tc := range []struct{ a, b, want string }{
		{"J. K. Rowling", "Joanne K. Rowling", match},
		{"J.R.R. Tolkien", "John Ronald Reuel Tolkien", match},
		{"Pratchett, Terry", "Terry Pratchett", match},
		{"Hergé", "Herge", match},
		{"Peter Müller", "Petra Müller", mismatch},
		{"Christopher Paolini", "Christopher Golden", mismatch},
		{"Brandon Sanderson", "Brandon Sandford", mismatch},
		{"Joe Hill", "Joe Hall", mismatch},
		{"Unknown", "Unknown", unknown},
		{"Unbekannter Autor", "Joe Hill", unknown},
		{"VARIOUS", "Joe Hill", unknown},
		{"n/a", "Joe Hill", unknown},
		{"div.", "Joe Hill", unknown},
		{"Uderzo", "Albert Uderzo", unknown},
		{"Uderzo", "Albert Goscinny", mismatch},
		{"Eiichiro Oda", "尾田栄一郎", unknown},
	} {
		for _, p := range [][2]string{{tc.a, tc.b}, {tc.b, tc.a}} {
			q := metadata.Query{Title: "Dune", Authors: []string{p[0]}}
			c := decideOne(q, metadata.Candidate{Title: "Dune", Authors: []string{p[1]}})
			if v := verdict(c, metadata.SignalAuthor); v != tc.want {
				t.Errorf("%q / %q: verdict %q, want %q", p[0], p[1], v, tc.want)
			}
			// Without a verdict the author neither confirms nor contradicts.
			if tc.want == unknown && c.Score != 0.8 {
				t.Errorf("%q / %q: score %.3f", p[0], p[1], c.Score)
			}
		}
	}
	// A placeholder next to a name does not dilute the overlap.
	q := metadata.Query{Title: "Dune", Authors: []string{"Unknown", "Frank Herbert"}}
	if c := decideOne(q, metadata.Candidate{Title: "Dune", Authors: []string{"Frank Herbert"}}); verdict(c, metadata.SignalAuthor) != match {
		t.Errorf("placeholder beside a name: %v", c.Reasons)
	}
}

func TestAuthorAliases(t *testing.T) {
	q := metadata.Query{Title: "Carrie", Authors: []string{"Stephen King"}}
	c := metadata.Candidate{Title: "Carrie", Authors: []string{"Richard Bachman"}}
	if v := verdict(decideOne(q, c), metadata.SignalAuthor); v != metadata.VerdictMismatch {
		t.Errorf("without alias: %q", v)
	}
	q.AuthorAliases = map[string][]string{"Stephen King": {"Richard Bachman"}}
	if v := verdict(decideOne(q, c), metadata.SignalAuthor); v != metadata.VerdictMatch {
		t.Errorf("with alias: %q", v)
	}
}

func TestWrongAuthorRanksLast(t *testing.T) {
	q := metadata.Query{Title: "The Hobbit", Authors: []string{"J. R. R. Tolkien"}, Year: 1937, Language: "en", Publisher: "Allen & Unwin"}
	wrong := metadata.Candidate{ExternalID: "wrong", Title: "The Hobbit", Authors: []string{"David Wyatt"}, Year: 1937,
		Language: "en", Publisher: "Allen & Unwin"}
	for name, edit := range map[string]func(c *metadata.Candidate){
		"weaker title":   func(c *metadata.Candidate) { c.Title = "The Hobbit, or There and Back Again" },
		"other language": func(c *metadata.Candidate) { c.Language = "de" },
		"unknown year":   func(c *metadata.Candidate) { c.Year = 0 },
	} {
		right := wrong
		right.ExternalID, right.Authors = "right", []string{"J.R.R. Tolkien"}
		edit(&right)
		th := metadata.DefaultThresholds
		th.Low = 0
		d := metadata.Decide(q, []metadata.Candidate{wrong, right}, th)
		if d.Best.ExternalID != "right" {
			t.Errorf("%s: %.3f %.3f", name, d.Candidates[0].Score, d.Candidates[1].Score)
		}
	}
}

func TestManualSearchScoresWithLibraryAuthors(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Carrie", 1)
	exec(t, e.db, `INSERT INTO authors (id, name) VALUES (1, 'Stephen King')`)
	exec(t, e.db, `INSERT INTO series_authors (series_id, author_id) VALUES (1, 1)`)
	exec(t, e.db, `INSERT INTO author_aliases (name, author_id) VALUES ('Richard Bachman', 1)`)
	p := metadatatest.New("a")
	var sent metadata.Query
	p.SearchSeriesFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		sent = q
		return []metadata.Candidate{
			{ExternalID: "wrong", Title: "Carrie", Authors: []string{"Joe Hill"}},
			{ExternalID: "right", Title: "Carrie", Authors: []string{"Stephen King"}},
			{ExternalID: "pen", Title: "Carrie", Authors: []string{"Richard Bachman"}},
		}, nil
	}
	for id, author := range map[string]string{"wrong": "Joe Hill", "right": "Stephen King", "pen": "Richard Bachman"} {
		p.AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: id, Title: "Carrie", Summary: id,
			Authors: []metadata.Person{{Name: author, Role: metadata.RoleAuthor}}}})
	}
	e.enable(p)
	ctx := context.Background()
	search := func(text string) map[string]metadata.Candidate {
		t.Helper()
		got, err := e.svc.Search(ctx, series(1), "a", text)
		if err != nil || len(got) != 3 {
			t.Fatalf("%v %+v", err, got)
		}
		out := map[string]metadata.Candidate{"last": got[2]}
		for _, c := range got {
			out[c.ExternalID] = c
		}
		return out
	}

	got := search("Carrie")
	if len(sent.Authors) != 0 || len(sent.AuthorAliases) != 0 {
		t.Errorf("sent authors: %v %v", sent.Authors, sent.AuthorAliases)
	}
	if got["last"].ExternalID != "wrong" || verdict(got["wrong"], metadata.SignalAuthor) != metadata.VerdictMismatch {
		t.Errorf("wrong author: %+v", got["last"])
	}
	for _, id := range []string{"right", "pen"} {
		if v := verdict(got[id], metadata.SignalAuthor); v != metadata.VerdictMatch {
			t.Errorf("%s: %q", id, v)
		}
	}
	// An author typed into the text counts.
	if got = search("carrie hill, joe"); verdict(got["wrong"], metadata.SignalAuthor) != metadata.VerdictMatch {
		t.Errorf("typed author: %v", got["wrong"].Reasons)
	}

	ids := func(field metadata.Field, text string) map[string]bool {
		t.Helper()
		res, err := e.svc.SearchField(ctx, series(1), field, text, "a")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, g := range res.Groups {
			for _, src := range g.Sources {
				out[src.ExternalID] = true
			}
		}
		return out
	}
	for _, text := range []string{"", "Carrie"} {
		if got := ids(metadata.FieldAuthors, text); !got["wrong"] {
			t.Errorf("authors %q: %v", text, got)
		}
		if got := ids(metadata.FieldSummary, text); got["wrong"] || !got["right"] {
			t.Errorf("summary %q: %v", text, got)
		}
	}
}
