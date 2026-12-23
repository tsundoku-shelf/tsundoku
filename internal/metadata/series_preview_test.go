package metadata_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

func TestLookupSeriesAndCollections(t *testing.T) {
	e := newEnv(t)
	native := metadatatest.New("native")
	native.SearchSeriesFn = func(context.Context, metadata.Query) ([]metadata.Candidate, error) {
		return []metadata.Candidate{
			{ExternalID: "o", Title: "Saga Omnibus"},
			{ExternalID: "s", Title: "Saga"},
			{ExternalID: "f", Title: "Saga Tales", FromBook: true},
		}, nil
	}
	native.SearchBookFn = func(context.Context, metadata.Query) ([]metadata.Candidate, error) {
		return []metadata.Candidate{{ExternalID: "b", Title: "Saga"}}, nil
	}
	second := metadatatest.New("second")
	second.SearchSeriesFn = func(context.Context, metadata.Query) ([]metadata.Candidate, error) {
		return []metadata.Candidate{{ExternalID: "s2", Title: "Saga", SeriesCount: 9, Status: metadata.StatusEnded}}, nil
	}
	books := bookOnly("books") // its series are pieced together from books: not asked
	e.enable(native)
	e.enable(second)
	e.enable(books)
	ctx := context.Background()

	res, err := e.svc.LookupSeries(ctx, metadata.MediaBook, "Saga")
	if err != nil {
		t.Fatal(err)
	}
	if res.Providers != 2 || books.Calls("SearchBook") != 0 || len(res.Hits) != 2 {
		t.Fatalf("%+v", res)
	}
	s, o := res.Hits[0], res.Hits[1]
	if s.Title != "Saga" || s.Kind != metadata.KindSeries || s.Collection || s.SeriesCount != 9 || s.Status != metadata.StatusEnded ||
		len(s.Refs) != 2 || s.Refs[0].Provider != "native" || s.Refs[1] != (metadata.EntryRef{Provider: "second", ID: "s2"}) {
		t.Errorf("series: %+v", s)
	}
	if !o.Collection || o.Score >= s.Score {
		t.Errorf("collection: %+v", o)
	}
	// Looked for by name, a collection is not ranked down.
	res, err = e.svc.LookupSeries(ctx, metadata.MediaBook, "Saga Omnibus")
	if err != nil || res.Hits[0].Title != "Saga Omnibus" {
		t.Fatalf("%+v %v", res.Hits, err)
	}
	// A book and a series of the same name stay apart.
	books2, err := e.svc.Lookup(ctx, metadata.MediaBook, "Saga")
	if err != nil {
		t.Fatal(err)
	}
	all := metadata.MergeHits(append(books2.Hits, s))
	if len(all) != 2 || all[0].Kind != metadata.KindBook {
		t.Errorf("merged: %+v", all)
	}
}

func TestReadAndStoreSeries(t *testing.T) {
	e := newEnv(t)
	first := metadatatest.New("first").AddSeries(metadata.SeriesMetadata{
		Common:  metadata.Common{ExternalID: "1:a", Title: "Saga", Year: 2012, Authors: []metadata.Person{{Name: "Ann", Role: metadata.RoleWriter}, {Name: "Ed", Role: metadata.RoleArtist}}},
		Volumes: []metadata.VolumeMetadata{{Number: 1, Title: "Saga, Vol. 1: Begin"}, {Number: 2, Title: "Saga Vol. 1-3"}, {Number: 3, ReleaseDate: "2999-01-01"}},
	})
	second := metadatatest.New("second").AddSeries(metadata.SeriesMetadata{
		Common: metadata.Common{ExternalID: "2", Title: "Saga (en)", Summary: "A story.", ExternalIDs: map[string]string{"MAL": "7"}},
		Status: metadata.StatusOngoing, TotalVolumes: 4,
	})
	e.enable(first)
	e.enable(second)
	ctx := context.Background()
	refs := []metadata.EntryRef{{Provider: "first", ID: "1:a"}, {Provider: "second", ID: "2"}}

	p, err := e.svc.ReadSeries(ctx, metadata.MediaComic, refs, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Saga" || p.Year != 2012 || p.Summary != "A story." || p.Total != 4 || p.Status != metadata.StatusOngoing ||
		len(p.Authors) != 1 || len(p.Refs) != 2 || len(p.Volumes) != 2 || p.Volumes[0].Title != "Begin" || p.Volumes[1].Number != 3 {
		t.Fatalf("%+v", p)
	}

	var inv *metadata.InvalidError
	for _, bad := range [][]metadata.EntryRef{nil, {{Provider: "nope", ID: "1"}}, make([]metadata.EntryRef, 6)} {
		if _, err := e.svc.ReadSeries(ctx, metadata.MediaComic, bad, ""); !errors.As(err, &inv) || inv.Field != "refs" {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if _, err := e.svc.ReadSeries(ctx, metadata.MediaComic, []metadata.EntryRef{{Provider: "first", ID: "x"}}, ""); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("unknown entry: %v", err)
	}
	second.SetErr(context.DeadlineExceeded)
	if p, err := e.svc.ReadSeries(ctx, metadata.MediaComic, refs, ""); err != nil || len(p.Failed) != 1 || len(p.Refs) != 1 {
		t.Errorf("one provider down: %+v %v", p, err)
	}
	var se *metadata.SearchError
	if _, err := e.svc.ReadSeries(ctx, metadata.MediaComic, refs[1:], ""); !errors.As(err, &se) {
		t.Errorf("all down: %v", err)
	}
	second.SetErr(nil)

	exec(t, e.db, `INSERT INTO series (id, library_id, title, total_volumes, year, status, language, wanted) VALUES (1, 1, 'Saga', 4, 2012, 'ongoing', 'de', 1)`)
	tx, err := e.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.StoreSeries(ctx, tx, 1, p, "de"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_matches WHERE target_id = 1 AND status = 'confirmed'`); n != 2 {
		t.Errorf("matches: %d", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM series_provider_ids WHERE series_id = 1`); n != 3 {
		t.Errorf("ids: %d", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM series_known_volumes WHERE series_id = 1`); n != 2 {
		t.Errorf("volumes: %d", n)
	}

	// The summary is there before any refresh, and the providers may replace it.
	if got := e.str(`SELECT summary FROM series WHERE id = 1`); got != "A story." {
		t.Errorf("summary: %q", got)
	}
	if got := e.str(`SELECT provider || ' ' || kind FROM metadata_field_sources WHERE target_type = 'series' AND target_id = 1 AND field = 'summary'`); got != "second provider" {
		t.Errorf("summary source: %q", got)
	}

	// The queued refresh copes with a series without books and keeps the values up to date.
	second.AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "2", Title: "Saga (en)", Summary: "A new story.", Language: "en"},
		Status: metadata.StatusEnded, TotalVolumes: 5})
	e.start()
	if err := e.svc.QueueSeriesRefresh(ctx, 1); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if got := e.str(`SELECT status || ' ' || total_volumes || ' ' || language || ' ' || title || ' ' || summary FROM series WHERE id = 1`); got != "ended 5 de Saga A new story." {
		t.Errorf("after the refresh: %q", got)
	}
}
