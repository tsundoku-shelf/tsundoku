package metadata_test

import (
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func cand(id, title string, year int, authors ...string) metadata.Candidate {
	return metadata.Candidate{ExternalID: id, Title: title, Year: year, Authors: authors}
}

func TestDecide(t *testing.T) {
	th := metadata.DefaultThresholds
	q := metadata.Query{Title: "Berserk v03", Authors: []string{"Kentaro Miura"}, Year: 1990, MediaType: metadata.MediaManga}

	t.Run("clear winner is applied automatically", func(t *testing.T) {
		d := metadata.Decide(q, []metadata.Candidate{
			cand("2", "Berserk Gaiden", 2012, "Kentarou Miura"),
			cand("1", "Berserk", 1989, "Miura, Kentaro"),
			cand("3", "Claymore", 2001, "Norihiro Yagi"),
		}, th)
		if d.Status != metadata.MatchAuto || d.Best.ExternalID != "1" {
			t.Fatalf("got %s %+v", d.Status, d.Best)
		}
		if d.Candidates[0].Score < th.Auto {
			t.Errorf("score %.2f", d.Candidates[0].Score)
		}
	})
	t.Run("two equally good candidates go to review", func(t *testing.T) {
		d := metadata.Decide(metadata.Query{Title: "Naruto"}, []metadata.Candidate{
			cand("a", "Naruto", 1999), cand("b", "Naruto", 1999), cand("c", "Boruto", 2016),
		}, th)
		if d.Status != metadata.MatchPending || len(d.Candidates) < 2 {
			t.Fatalf("got %s with %d candidates", d.Status, len(d.Candidates))
		}
	})
	t.Run("a known but different author is a contradiction", func(t *testing.T) {
		// Was: pending. The author is known on both sides and differs, which halves the score, so
		// the hit is not even offered for review.
		d := metadata.Decide(q, []metadata.Candidate{cand("1", "Berserk", 1989, "Somebody Else")}, th)
		if d.Status != metadata.MatchNone {
			t.Fatalf("got %s", d.Status)
		}
		if s := metadata.Score(q, cand("1", "Berserk", 1989, "Somebody Else")); s > 0.5 {
			t.Errorf("score %.2f", s)
		}
	})
	t.Run("nothing similar", func(t *testing.T) {
		d := metadata.Decide(q, []metadata.Candidate{cand("9", "Gardening for Beginners", 2001, "Jane Doe")}, th)
		if d.Status != metadata.MatchNone || len(d.Candidates) != 0 {
			t.Fatalf("got %s", d.Status)
		}
		if d := metadata.Decide(q, nil, th); d.Status != metadata.MatchNone {
			t.Fatalf("no results: %s", d.Status)
		}
	})
	t.Run("a good title alone is not enough", func(t *testing.T) {
		// Was: auto. A missing signal confirms nothing: the title is all there is, so a person decides.
		d := metadata.Decide(metadata.Query{Title: "Die Känguru-Chroniken"}, []metadata.Candidate{
			cand("1", "Die Kaenguru-Chroniken", 2009, "Marc-Uwe Kling"),
		}, th)
		if d.Status != metadata.MatchPending || d.Best.Score > 0.80 {
			t.Fatalf("got %s %.2f", d.Status, d.Best.Score)
		}
		// With the year, one more signal confirms it.
		d = metadata.Decide(metadata.Query{Title: "Die Känguru-Chroniken", Year: 2009}, []metadata.Candidate{
			cand("1", "Die Kaenguru-Chroniken", 2009, "Marc-Uwe Kling"),
		}, th)
		if d.Status != metadata.MatchAuto {
			t.Fatalf("with year: got %s", d.Status)
		}
	})
	t.Run("ISBN is certain", func(t *testing.T) {
		q := metadata.Query{Title: "completely different working title", ISBN: "9783161484100"}
		c := cand("x", "Some Title", 2000)
		c.ISBNs = []string{"3-16-148410-X"}
		d := metadata.Decide(q, []metadata.Candidate{c, cand("y", "completely different working title", 0)}, th)
		if d.Status != metadata.MatchAuto || d.Best.ExternalID != "x" || d.Best.Score != 1 {
			t.Fatalf("got %s %+v", d.Status, d.Best)
		}
	})
	t.Run("candidates are limited and sorted", func(t *testing.T) {
		var in []metadata.Candidate
		for i := range 10 {
			in = append(in, cand(string(rune('a'+i)), "Dragon Ball", 1984+i))
		}
		d := metadata.Decide(metadata.Query{Title: "Dragon Ball", Year: 1984}, in, th)
		if len(d.Candidates) != th.MaxCandidates || d.Candidates[0].ExternalID != "a" {
			t.Fatalf("%d candidates, first %q", len(d.Candidates), d.Candidates[0].ExternalID)
		}
	})
}

func TestScoreYearAndAuthors(t *testing.T) {
	q := metadata.Query{Title: "Saga", Year: 2012, Authors: []string{"Brian K. Vaughan", "Fiona Staples"}}
	full := metadata.Score(q, cand("1", "Saga", 2012, "Fiona Staples", "Brian K. Vaughan"))
	off := metadata.Score(q, cand("1", "Saga", 2005, "Fiona Staples", "Brian K. Vaughan"))
	half := metadata.Score(q, cand("1", "Saga", 2012, "Brian K. Vaughan"))
	if !(full > off && full > half) || full < 0.99 {
		t.Errorf("full %.2f, wrong year %.2f, one author %.2f", full, off, half)
	}
	// Unknown signals do not count against the candidate, but they do not confirm it either (was: 1).
	if s := metadata.Score(metadata.Query{Title: "Saga"}, cand("1", "Saga", 2012, "X")); s != 0.8 {
		t.Errorf("title only: %.2f", s)
	}
}

func TestScoreLanguage(t *testing.T) {
	q := metadata.Query{Title: "Bleach", Language: "de", MediaType: metadata.MediaManga}
	de, en, unknown := cand("de", "Bleach", 2006), cand("en", "Bleach", 2006), cand("x", "Bleach", 2006)
	de.Language, en.Language = "de", "en"
	sd, se, su := metadata.Score(q, de), metadata.Score(q, en), metadata.Score(q, unknown)
	// The title alone is capped at 0.80, so the other editions are scored from there (was 0.95 / 0.85).
	if sd != 1 || su >= sd || su < 0.75 || se >= su || se < 0.6 {
		t.Errorf("de %.2f en %.2f unknown %.2f", sd, se, su)
	}
	if other := metadata.Score(q, cand("o", "Naruto", 2006)); other >= se {
		t.Errorf("an unrelated title (%.2f) must stay below the other-language edition (%.2f)", other, se)
	}
	if s := metadata.Score(metadata.Query{Title: "Bleach"}, en); s != 0.8 {
		t.Errorf("no query language: %.2f", s)
	}
	q.ISBN = "9783551762290"
	en.ISBNs = []string{"9783551762290"}
	if s := metadata.Score(q, en); s != 1 {
		t.Errorf("an ISBN match stays certain: %.2f", s)
	}
}

func TestDecideLanguage(t *testing.T) {
	de, en := cand("de", "Bleach", 2006), cand("en", "Bleach", 2006)
	de.Language, en.Language = "de", "en"
	d := metadata.Decide(metadata.Query{Title: "Bleach", Language: "de"}, []metadata.Candidate{en, de}, metadata.DefaultThresholds)
	if d.Status != metadata.MatchAuto || d.Best.ExternalID != "de" {
		t.Errorf("%s %+v", d.Status, d.Best)
	}
}
