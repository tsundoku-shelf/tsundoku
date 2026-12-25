package metadata_test

import (
	"context"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

func fp(f float64) *float64 { return &f }

func TestSeriesFromBooks(t *testing.T) {
	found := []metadata.Candidate{
		{ExternalID: "b3", Title: "Guards! Guards!", Series: "Discworld", SeriesIndex: fp(8), Year: 1989, SeriesCount: 41},
		{ExternalID: "b1", Title: "The Colour of Magic", Series: "The Discworld", SeriesIndex: fp(1), Year: 1983, CoverURL: "c1", Authors: []string{"Terry Pratchett"}},
		{ExternalID: "b2", Title: "The Light Fantastic", Series: "discworld", SeriesIndex: fp(2)},
		{ExternalID: "s1", Title: "Dune", Year: 1965},
		{ExternalID: "", Title: "no id"},
	}
	got := metadata.SeriesFromBooks("ol", found)
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	s := got[0]
	if s.Title != "The Discworld" && s.Title != "Discworld" || s.ExternalID != "series:"+s.Title+"|book:b1" || s.Year != 1983 || s.CoverURL != "c1" ||
		s.SeriesCount != 41 || s.FromBook || s.Provider != "ol" || s.Series != "" {
		t.Errorf("series candidate: %+v", s)
	}
	if d := got[1]; d.Title != "Dune" || d.ExternalID != "book:s1" || !d.FromBook {
		t.Errorf("standalone candidate: %+v", d)
	}
	for _, c := range got {
		sn, id, ok := metadata.ParseFallbackID(c.ExternalID)
		if !ok || id == "" || (c.FromBook && sn != "") {
			t.Errorf("round trip %q -> %q %q %v", c.ExternalID, sn, id, ok)
		}
	}
	if _, _, ok := metadata.ParseFallbackID("12345"); ok {
		t.Error("native ID taken for a fallback ID")
	}
	if sn, id, ok := metadata.ParseFallbackID("series:A|book:x|book:y"); !ok || sn != "A|book:x" || id != "y" {
		t.Errorf("%q %q %v", sn, id, ok)
	}
}

func bookOnly(id string) *metadatatest.Fake {
	f := metadatatest.New(id)
	f.Media = []metadata.MediaType{metadata.MediaBook}
	f.Caps = metadata.Capabilities{BookSearch: true}
	return f
}

func TestSeriesViaBooksEndToEnd(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Discworld", 2)
	e.series(2, "Dune", 2)
	exec(t, e.db, `INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES (1, 2, '/b/1.epub', 'epub', 'Dune', 1)`)
	p := bookOnly("goodreads")
	p.AddBook(metadata.BookMetadata{
		Common: metadata.Common{ExternalID: "b1", Title: "The Colour of Magic", Summary: "Rincewind.", Publisher: "Gollancz", Year: 1983, Language: "en",
			Genres: []string{"Fantasy"}, Authors: []metadata.Person{{Name: "Terry Pratchett", Role: "author"}}, ExternalIDs: map[string]string{"isbn": "x"}},
		SeriesName: "Discworld", SeriesIndex: fp(1),
	}).AddBook(metadata.BookMetadata{Common: metadata.Common{ExternalID: "d1", Title: "Dune", Summary: "Arrakis."}})
	p.SearchBookFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		if q.ISBN != "" || q.SeriesTitle != "" {
			t.Errorf("query: %+v", q)
		}
		return []metadata.Candidate{
			{ExternalID: "b2", Title: "The Light Fantastic", Series: "Discworld", SeriesIndex: fp(2)},
			{ExternalID: "b1", Title: "The Colour of Magic", Series: "Discworld", SeriesIndex: fp(1)},
			{ExternalID: "d1", Title: "Dune", Year: 1989},
		}, nil
	}
	e.enable(p)
	ctx := context.Background()

	refs, err := e.svc.SearchProviders(ctx, series(1))
	if err != nil || len(refs) != 1 || refs[0].ID != "goodreads" || !refs[0].SeriesViaBooks {
		t.Fatalf("%+v %v", refs, err)
	}
	if refs, _ := e.svc.SearchProviders(ctx, book(1)); len(refs) != 1 || refs[0].SeriesViaBooks {
		t.Errorf("book search is native: %+v", refs)
	}

	// Manual search, then take the match and let the refresh resolve the ID.
	got, err := e.svc.Search(ctx, series(1), "goodreads", "Discworld")
	if err != nil || len(got) != 2 || got[0].Title != "Discworld" || got[0].ExternalID != "series:Discworld|book:b1" {
		t.Fatalf("%+v %v", got, err)
	}
	e.start()
	if _, err := e.svc.Resolve(ctx, series(1), "goodreads", metadata.ActionSet, got[0].ExternalID); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if v := e.str(`SELECT summary FROM series WHERE id = 1`); v != "Rincewind." {
		t.Errorf("summary %q", v)
	}
	if v := e.str(`SELECT value FROM series_provider_ids WHERE series_id = 1 AND provider = 'goodreads'`); v != "series:Discworld|book:b1" {
		t.Errorf("stored id %q", v)
	}
	if v := e.str(`SELECT COUNT(*) FROM series_provider_ids WHERE series_id = 1 AND provider = 'isbn'`); v != "0" {
		t.Errorf("book-level external IDs leaked into the series: %q", v)
	}
	// A later refresh resolves the stored ID again.
	before := p.Calls("GetBook")
	if err := e.svc.Refresh(ctx, series(1)); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if p.Calls("GetBook") <= before {
		t.Error("refresh did not fetch the book behind the stored ID")
	}

	// Automatic matching: the series name is an exact hit, the standalone book is a "Dune" hit as well
	// but is scored down, so a perfect title still applies while an inexact one needs review.
	if _, err := e.svc.Queue.Enqueue(ctx, metadata.JobMatch, 0, false, series(2)); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if v := e.str(`SELECT status FROM metadata_matches WHERE target_type = 'series' AND target_id = 2 AND provider = 'goodreads'`); v != "auto" {
		t.Errorf("status %q", v)
	}
}

func TestStandaloneFromBookNeedsHighScore(t *testing.T) {
	// The year is the second signal an automatic match needs besides the title.
	q := metadata.Query{Title: "Dune Messiah", Year: 1969}
	book := metadata.Candidate{ExternalID: "book:1", Title: "Dune Messiah", Year: 1969}
	ser := book
	book.FromBook = true
	if a, b := metadata.Score(q, ser), metadata.Score(q, book); !(b < a) || b < 0.9 {
		t.Errorf("series %v, standalone %v", a, b)
	}
	near := metadata.Candidate{ExternalID: "book:2", Title: "Dune Messiah Part Two", Year: 1969, FromBook: true}
	th := metadata.DefaultThresholds
	if d := metadata.Decide(q, []metadata.Candidate{near}, th); d.Status == metadata.MatchAuto {
		t.Errorf("an inexact standalone book was applied: %+v", d)
	}
	if d := metadata.Decide(q, []metadata.Candidate{book}, th); d.Status != metadata.MatchAuto {
		t.Errorf("an exact standalone book needs review: %+v", d)
	}
}

// A provider that only searches books is wrapped for manga and comics too; one that searches series
// itself, or no books at all, stays as it is.
func TestSeriesViaBooksForMangaAndComics(t *testing.T) {
	e := newEnv(t)
	books := metadatatest.New("bookshop")
	books.Caps = metadata.Capabilities{BookSearch: true}
	books.SearchBookFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		if q.MediaType != metadata.MediaManga && q.MediaType != metadata.MediaComic {
			t.Errorf("query: %+v", q)
		}
		return []metadata.Candidate{{ExternalID: "b1", Title: "One Piece 1", Series: "One Piece", SeriesIndex: fp(1)}}, nil
	}
	books.AddBook(metadata.BookMetadata{Common: metadata.Common{ExternalID: "b1", Title: "One Piece 1"}, SeriesName: "One Piece", SeriesIndex: fp(1)})
	banner := metadatatest.New("kitsu")
	banner.Caps = metadata.Capabilities{Banner: true}
	e.enable(books)
	e.enable(banner)
	for _, mt := range []metadata.MediaType{metadata.MediaManga, metadata.MediaComic} {
		active, err := e.svc.Registry.Active(context.Background(), mt)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range active {
			c := a.Info.Capabilities
			if wrapped := a.Info.ID == "bookshop"; c.SeriesViaBooks != wrapped || c.SeriesSearch != wrapped {
				t.Errorf("%s %s: %+v", mt, a.Info.ID, c)
			}
		}
		res, err := e.svc.Lookup(context.Background(), mt, "One Piece")
		if err != nil || len(res.Hits) != 1 || res.Hits[0].Title != "One Piece" || res.Hits[0].ExternalID != "series:One Piece|book:b1" {
			t.Fatalf("%s: %+v %v", mt, res, err)
		}
		// The hit can be opened to create the series from it.
		p, err := e.svc.ReadSeries(context.Background(), mt, res.Hits[0].Refs, "de")
		if err != nil || p.Title != "One Piece" {
			t.Errorf("%s preview: %+v %v", mt, p, err)
		}
	}
}
