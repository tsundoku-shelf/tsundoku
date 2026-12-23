package metadata_test

import (
	"math"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func fp2(n float64) *float64 { return &n }

func verdict(c metadata.Candidate, signal string) string {
	for _, r := range c.Reasons {
		if r.Signal == signal {
			return r.Verdict
		}
	}
	return ""
}

func decideOne(q metadata.Query, c metadata.Candidate) metadata.Candidate {
	// Low 0 keeps hopeless candidates for inspection.
	th := metadata.DefaultThresholds
	th.Low = 0
	return metadata.Decide(q, []metadata.Candidate{c}, th).Candidates[0]
}

func TestISBNHints(t *testing.T) {
	for isbn, want := range map[string]string{
		"9783551762290": "de", "3-16-148410-X": "de", "9780141036144": "en", "9781250301697": "en",
		"9782723456722": "fr", "9788467933017": "es", "9788891234568": "it", "9784088807690": "ja",
		"9789024561148": "nl", "9788850333455": "it",
	} {
		if got := metadata.ISBNLanguage(isbn); got != want {
			t.Errorf("%s: %q, want %q", isbn, got, want)
		}
	}
	if got := metadata.ISBNLanguage("9783161484100"); got != "de" {
		t.Errorf("de: %q", got)
	}
	if got := metadata.ISBNsLanguage([]string{"9783161484100", "9780306406157"}); got != "" {
		t.Errorf("mixed ISBNs hint at %q", got)
	}
	// Publisher prefix: 978-3-551 (Carlsen, 3 digits), 978-3-16 (2 digits), 978-3-8273 (4 digits).
	for isbn, want := range map[string]string{"9783551762290": "9783551", "9783161484100": "978316", "9780306406157": ""} {
		if got := metadata.ISBNPublisherPrefix(isbn); got != want {
			t.Errorf("prefix of %s: %q, want %q", isbn, got, want)
		}
	}
}

func TestPublisherMatch(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"Carlsen", "Carlsen Verlag GmbH", true},
		{"Panini", "Panini Comics", true},
		{"Penguin Books Ltd.", "penguin books", true},
		{"Egmont Manga", "Carlsen", false},
		{"S.A. Planeta", "Planeta", true},
		{"", "Carlsen", false},
	} {
		if got := metadata.PublisherMatch(c.a, c.b); got != c.want {
			t.Errorf("%q ~ %q: %v", c.a, c.b, got)
		}
	}
}

func TestTitleOnlyIsCappedAndNeverAuto(t *testing.T) {
	q := metadata.Query{Title: "Berserk", MediaType: metadata.MediaManga}
	c := metadata.Candidate{ExternalID: "1", Title: "Berserk"}
	if s := metadata.Score(q, c); s != 0.8 {
		t.Errorf("score %.3f", s)
	}
	// Order is kept below the cap: an exact title still beats an inexact one.
	if a, b := metadata.Score(q, c), metadata.Score(q, metadata.Candidate{Title: "Berserk Gaiden"}); a <= b {
		t.Errorf("%.3f %.3f", a, b)
	}
	if d := metadata.Decide(q, []metadata.Candidate{c}, metadata.DefaultThresholds); d.Status != metadata.MatchPending {
		t.Errorf("title only: %s", d.Status)
	}
	// Publisher equal is a second signal.
	q.Publisher = "Carlsen Verlag GmbH"
	c.Publisher = "Carlsen"
	if d := metadata.Decide(q, []metadata.Candidate{c}, metadata.DefaultThresholds); d.Status != metadata.MatchAuto {
		t.Errorf("title and publisher: %s", d.Status)
	}
}

func TestAltTitles(t *testing.T) {
	q := metadata.Query{Title: "Fullmetal Alchemist", AltTitles: []string{"鋼の錬金術師", "Hagane no Renkinjutsushi"}, Year: 2001}
	c := metadata.Candidate{ExternalID: "1", Title: "Hagane no Renkinjutsushi", Year: 2001}
	if d := metadata.Decide(q, []metadata.Candidate{c}, metadata.DefaultThresholds); d.Status != metadata.MatchAuto {
		t.Errorf("alt title of the query: %s", d.Status)
	}
	c = metadata.Candidate{ExternalID: "2", Title: "Something else", AltTitles: []string{"Fullmetal Alchemist"}, Year: 2001}
	if d := metadata.Decide(q, []metadata.Candidate{c}, metadata.DefaultThresholds); d.Status != metadata.MatchAuto {
		t.Errorf("alt title of the candidate: %s", d.Status)
	}
}

func TestContradictions(t *testing.T) {
	base := metadata.Query{Title: "Berserk", Year: 1989, Authors: []string{"Kentaro Miura"}, MediaType: metadata.MediaManga, Language: "de"}
	good := metadata.Candidate{ExternalID: "1", Title: "Berserk", Year: 1989, Authors: []string{"Kentaro Miura"}, Language: "de"}
	ref := metadata.Score(base, good)
	if ref != 1 {
		t.Fatalf("reference %.3f", ref)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

	t.Run("author", func(t *testing.T) {
		c := good
		c.Authors = []string{"Somebody Else"}
		// The author is a contradiction, not a gap: title and year at full weight, then scaled down.
		if s := metadata.Score(base, c); !near(s, 0.3) {
			t.Errorf("%.3f", s)
		}
		if v := verdict(decideOne(base, c), metadata.SignalAuthor); v != metadata.VerdictMismatch {
			t.Errorf("verdict %q", v)
		}
		// Names in another script cannot be compared: no contradiction.
		c.Authors = []string{"三浦建太郎"}
		if s := metadata.Score(base, c); s < 0.9 {
			t.Errorf("other script %.3f", s)
		}
	})
	t.Run("media type", func(t *testing.T) {
		c := good
		c.Format = "Light Novel"
		if s := metadata.Score(base, c); !near(s, 0.6) {
			t.Errorf("novel in a manga library %.3f", s)
		}
		c.Format = "Audiobook"
		if s := metadata.Score(base, c); !near(s, 0.6) {
			t.Errorf("audiobook %.3f", s)
		}
		c.Format = "Graphic Novel"
		if s := metadata.Score(base, c); s != 1 {
			t.Errorf("graphic novel in a manga library %.3f", s)
		}
		b := base
		b.MediaType = metadata.MediaBook
		c.Format = "Manga"
		if s := metadata.Score(b, c); !near(s, 0.6) {
			t.Errorf("manga in a book library %.3f", s)
		}
	})
	t.Run("volume number", func(t *testing.T) {
		b := metadata.Query{Title: "Berserk 3", SeriesTitle: "Berserk", VolumeNumber: fp2(3), Year: 1990}
		c := metadata.Candidate{ExternalID: "1", Title: "Berserk 3", Year: 1990, SeriesIndex: fp2(3)}
		if s := metadata.Score(b, c); s != 1 {
			t.Errorf("same volume %.3f", s)
		}
		c.SeriesIndex = fp2(4)
		if s := metadata.Score(b, c); !near(s, 0.6) {
			t.Errorf("other volume %.3f", s)
		}
	})
	t.Run("volume count", func(t *testing.T) {
		b := metadata.Query{Title: "Berserk", LocalVolumes: 41, HighestVolume: 41}
		c := metadata.Candidate{ExternalID: "1", Title: "Berserk", SeriesCount: 41}
		if cc := decideOne(b, c); cc.Score != 1 || verdict(cc, metadata.SignalVolumes) != metadata.VerdictMatch {
			t.Errorf("same count: %.3f %v", cc.Score, cc.Reasons)
		}
		// Within 20 %: evidence.
		c.SeriesCount = 40
		if cc := decideOne(b, c); verdict(cc, metadata.SignalVolumes) != metadata.VerdictMatch {
			t.Errorf("close count: %v", cc.Reasons)
		}
		// More volumes than the series has: a contradiction, for an ended series right away ...
		b = metadata.Query{Title: "Berserk", LocalVolumes: 12, Year: 1989}
		c = metadata.Candidate{ExternalID: "1", Title: "Berserk", Year: 1989, SeriesCount: 10, Status: "ended"}
		if s := metadata.Score(b, c); !near(s, 0.8) {
			t.Errorf("ended: %.3f", s)
		}
		// ... for a running series only when far ahead.
		c.Status = "ongoing"
		c.SeriesCount = 11
		if s := metadata.Score(b, c); s != 1 {
			t.Errorf("running series one ahead: %.3f", s)
		}
		c.SeriesCount = 8
		if s := metadata.Score(b, c); !near(s, 0.8) {
			t.Errorf("running series far behind: %.3f", s)
		}
		// Fewer in the library than the series has is normal.
		c.SeriesCount = 60
		if cc := decideOne(b, c); cc.Score != 1 || verdict(cc, metadata.SignalVolumes) != metadata.VerdictPartial {
			t.Errorf("fewer volumes: %.3f %v", cc.Score, cc.Reasons)
		}
	})
}

func TestISBNLanguageHint(t *testing.T) {
	q := metadata.Query{Title: "Bleach", Language: "de"}
	de := metadata.Candidate{ExternalID: "1", Title: "Bleach", ISBNs: []string{"9783161484100"}}
	en := metadata.Candidate{ExternalID: "2", Title: "Bleach", ISBNs: []string{"9780306406157"}}
	if v := verdict(decideOne(q, de), metadata.SignalLanguage); v != metadata.VerdictMatch {
		t.Errorf("de: %q", v)
	}
	if v := verdict(decideOne(q, en), metadata.SignalLanguage); v != metadata.VerdictMismatch {
		t.Errorf("en: %q", v)
	}
	if metadata.Score(q, de) <= metadata.Score(q, en) {
		t.Error("the edition in the library's language must rank first")
	}
	// Same publisher prefix as a volume the library has.
	q = metadata.Query{Title: "Bleach", ISBNs: []string{"9783551762290"}}
	c := metadata.Candidate{ExternalID: "3", Title: "Bleach", ISBNs: []string{"9783551762306"}}
	if v := verdict(decideOne(q, c), metadata.SignalPublisher); v != metadata.VerdictMatch {
		t.Errorf("registrant prefix: %q", v)
	}
}

func TestAgreement(t *testing.T) {
	q := metadata.Query{Title: "Dune"}
	a := metadata.Candidate{Provider: "a", ExternalID: "1", Title: "Dune", Authors: []string{"Frank Herbert"}}
	b := metadata.Candidate{Provider: "b", ExternalID: "x", Title: "Dune", Authors: []string{"Herbert, Frank"}}
	if d := metadata.Decide(q, []metadata.Candidate{a}, metadata.DefaultThresholds); d.Status != metadata.MatchPending {
		t.Fatalf("alone: %s", d.Status)
	}
	d := metadata.DecideWith(q, []metadata.Candidate{a}, []metadata.Candidate{b}, metadata.DefaultThresholds)
	if d.Status != metadata.MatchAuto || verdict(*d.Best, metadata.SignalAgreement) != metadata.VerdictMatch {
		t.Errorf("with agreement: %s %v", d.Status, d.Best.Reasons)
	}
	// Same title, other author: no agreement.
	b.Authors = []string{"Somebody"}
	if metadata.Agrees(a, []metadata.Candidate{b}) {
		t.Error("agreement without common author")
	}
	b.ISBNs, a.ISBNs = []string{"9783161484100"}, []string{"3-16-148410-X"}
	if !metadata.Agrees(a, []metadata.Candidate{b}) {
		t.Error("an equal ISBN is agreement")
	}
}

func TestCompletenessOnlyOrders(t *testing.T) {
	q := metadata.Query{Title: "Saga", Year: 2012}
	poor := metadata.Candidate{ExternalID: "poor", Title: "Saga", Year: 2012}
	rich := metadata.Candidate{ExternalID: "rich", Title: "Saga", Year: 2012, Summary: "A long summary of the story that goes on.",
		CoverURL: "c", Authors: []string{"Brian K. Vaughan"}, Publisher: "Image", Pages: 160, ISBNs: []string{"9781607066019"}, Language: "en", SeriesCount: 10}
	d := metadata.Decide(q, []metadata.Candidate{poor, rich}, metadata.DefaultThresholds)
	if d.Candidates[0].ExternalID != "rich" {
		t.Fatalf("order %s", d.Candidates[0].ExternalID)
	}
	for _, c := range d.Candidates {
		if c.Rank < c.Score || c.Rank > c.Score+0.05+1e-9 {
			t.Errorf("rank %.3f score %.3f", c.Rank, c.Score)
		}
	}
	if d.Candidates[0].Score != d.Candidates[1].Score {
		t.Errorf("completeness changed the score: %.3f %.3f", d.Candidates[0].Score, d.Candidates[1].Score)
	}
	if c := metadata.Completeness(rich); c <= metadata.Completeness(poor) || c > 1 {
		t.Errorf("completeness %.2f", c)
	}
	if metadata.Completeness(metadata.Candidate{Summary: "short", SummaryKind: metadata.SummaryPlot}) <= metadata.Completeness(metadata.Candidate{Summary: "short", SummaryKind: metadata.SummaryBlurb}) {
		t.Error("a plot counts more than a blurb")
	}
}

func TestSeriesMismatchOutweighsTitleAndNumber(t *testing.T) {
	for _, title := range []string{"Asterix 41", "Band 41", "Asterix in Lusitanien"} {
		q := metadata.Query{Title: title, SeriesTitle: "Asterix", VolumeNumber: fp2(41), Language: "de", MediaType: metadata.MediaComic}
		good := metadata.Candidate{Title: "Asterix #41: Asterix in Lusitanien", Language: "de"}
		bad := metadata.Candidate{Title: "Biser Strip #41: Asterix", Language: "de"}
		gs, bs := metadata.Score(q, good), metadata.Score(q, bad)
		t.Logf("%q: good %.2f bad %.2f", title, gs, bs)
		if bs >= 0.5 || gs < bs+0.2 {
			t.Errorf("%q: good %.2f, bad %.2f", title, gs, bs)
		}
		g, b := decideOne(q, good), decideOne(q, bad)
		if verdict(g, metadata.SignalVolumeNumber) != metadata.VerdictMatch || verdict(g, metadata.SignalSeries) != metadata.VerdictMatch {
			t.Errorf("%q: good reasons %v", title, g.Reasons)
		}
		if verdict(b, metadata.SignalSeries) != metadata.VerdictMismatch || verdict(b, metadata.SignalVolumeNumber) != "" {
			t.Errorf("%q: bad reasons %v", title, b.Reasons)
		}
	}
}

func TestSeriesFromCandidateSeries(t *testing.T) {
	q := metadata.Query{Title: "Asterix 41", SeriesTitle: "Asterix", VolumeNumber: fp2(41), Language: "de"}
	good := decideOne(q, metadata.Candidate{Title: "Asterix in Lusitanien", Series: "Asterix", SeriesIndex: fp2(41), Language: "de"})
	bad := decideOne(q, metadata.Candidate{Title: "Asterix: Biser", Series: "Biser Strip", SeriesIndex: fp2(41), Language: "de"})
	if verdict(good, metadata.SignalSeries) != metadata.VerdictMatch || verdict(good, metadata.SignalVolumeNumber) != metadata.VerdictMatch {
		t.Errorf("good %v", good.Reasons)
	}
	if verdict(bad, metadata.SignalSeries) != metadata.VerdictMismatch || verdict(bad, metadata.SignalVolumeNumber) != "" || bad.Score >= good.Score {
		t.Errorf("bad %v %.2f", bad.Reasons, bad.Score)
	}
}

func TestNoSeriesTitleNoSeriesSignal(t *testing.T) {
	q := metadata.Query{Title: "Biser Strip #41: Asterix", VolumeNumber: fp2(41)}
	c := decideOne(q, metadata.Candidate{Title: "Biser Strip #41: Asterix"})
	if verdict(c, metadata.SignalSeries) != "" || verdict(c, metadata.SignalVolumeNumber) != metadata.VerdictMatch {
		t.Errorf("%v", c.Reasons)
	}
}

func TestTranslatedSeriesNameWithSameAuthor(t *testing.T) {
	q := metadata.Query{Title: "Das Lied von Eis und Feuer 1", SeriesTitle: "Das Lied von Eis und Feuer", Authors: []string{"George R. R. Martin"}, VolumeNumber: fp2(1)}
	c := decideOne(q, metadata.Candidate{Title: "A Game of Thrones", Series: "A Song of Ice and Fire", SeriesIndex: fp2(1), Authors: []string{"George R.R. Martin"}})
	if verdict(c, metadata.SignalSeries) != metadata.VerdictPartial || verdict(c, metadata.SignalVolumeNumber) != metadata.VerdictMatch {
		t.Errorf("%v", c.Reasons)
	}
	o := q
	o.Authors = []string{"Someone Else"}
	if got := decideOne(o, metadata.Candidate{Title: "A Game of Thrones", Series: "A Song of Ice and Fire", SeriesIndex: fp2(1), Authors: []string{"George R.R. Martin"}}); verdict(got, metadata.SignalSeries) != metadata.VerdictMismatch {
		t.Errorf("other author: %v", got.Reasons)
	}
}
