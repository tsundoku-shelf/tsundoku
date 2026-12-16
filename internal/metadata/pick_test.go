package metadata_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

func pickEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `UPDATE series SET publisher = 'From Files', summary = 'File summary' WHERE id = 1`)
	exec(t, e.db, `INSERT INTO series_tags (series_id, kind, value) VALUES (1, 'genre', 'Drama')`)
	e.enable(metadatatest.New("anilist").AddSeries(berserk()))
	return e
}

func TestApplyTakeKeepAndRefresh(t *testing.T) {
	e := pickEnv(t)
	e.start()
	ctx := context.Background()
	err := e.svc.Apply(ctx, series(1), metadata.ApplyRequest{Provider: "anilist", ExternalID: "30002",
		Take: []metadata.TakeField{{Field: "summary"}, {Field: "genres", Mode: "add"}, {Field: "original_title"}},
		Keep: []metadata.Field{"publisher", "status", "age_rating"}})
	if err != nil {
		t.Fatal(err)
	}
	v := e.view(series(1))
	if v.Values.Summary != "Guts, a lone mercenary." || v.Origins[metadata.FieldSummary] != "anilist" {
		t.Errorf("summary: %q %q", v.Values.Summary, v.Origins[metadata.FieldSummary])
	}
	if !slices.Equal(v.Values.Genres, []string{"Drama", "Action", "Fantasy"}) {
		t.Errorf("add mode: %v", v.Values.Genres)
	}
	if e.str(`SELECT kind FROM metadata_field_sources WHERE target_type = 'series' AND target_id = 1 AND field = 'summary'`) != "pick" {
		t.Error("summary is not a pick")
	}
	// Local value: no row. Empty fields: keep rows with no provider.
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_field_sources WHERE field = 'publisher'`); n != 0 {
		t.Errorf("a local value gets no keep row: %d", n)
	}
	if e.str(`SELECT kind || ':' || provider FROM metadata_field_sources WHERE field = 'status'`) != "keep:" {
		t.Error("empty status is not kept")
	}
	// A refresh changes none of it, but fills open fields.
	e.refresh(series(1))
	v = e.view(series(1))
	if v.Values.Summary != "Guts, a lone mercenary." || v.Values.Status != "" || v.Values.AgeRating != "" || v.Values.Publisher != "From Files" {
		t.Errorf("refresh overwrote a decision: %+v", v.Values)
	}
	if v.Values.Year != 1989 || v.Values.TotalVolumes != 41 {
		t.Errorf("open fields are filled: %+v", v.Values)
	}
	// Reset opens the field again.
	if err := e.svc.Reset(ctx, series(1), metadata.FieldStatus); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if e.view(series(1)).Values.Status != "ongoing" {
		t.Error("a reset field is open for providers")
	}
}

func TestApplyKeepsOwnerAndReplaces(t *testing.T) {
	e := pickEnv(t)
	e.start()
	e.refresh(series(1)) // anilist owns the fields that were empty
	ctx := context.Background()
	if err := e.svc.Apply(ctx, series(1), metadata.ApplyRequest{Provider: "anilist", ExternalID: "30002",
		Keep: []metadata.Field{"status"}, Take: []metadata.TakeField{{Field: "genres"}}}); err != nil {
		t.Fatal(err)
	}
	if got := e.str(`SELECT kind || ':' || provider FROM metadata_field_sources WHERE field = 'status'`); got != "keep:anilist" {
		t.Errorf("status: %q", got)
	}
	v := e.view(series(1))
	if v.Origins[metadata.FieldStatus] != "anilist" || !slices.Equal(v.Values.Genres, []string{"Action", "Fantasy"}) {
		t.Errorf("%v %v", v.Origins, v.Values.Genres)
	}
}

func TestApplyLockedAndInvalid(t *testing.T) {
	e := pickEnv(t)
	ctx := context.Background()
	exec(t, e.db, `INSERT INTO series_locked_fields (series_id, field) VALUES (1, 'summary')`)
	var le *metadata.LockedError
	err := e.svc.Apply(ctx, series(1), metadata.ApplyRequest{Provider: "anilist", ExternalID: "30002",
		Take: []metadata.TakeField{{Field: "year"}, {Field: "summary"}}})
	if !errors.As(err, &le) {
		t.Fatalf("locked: %v", err)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_field_sources`); n != 0 {
		t.Errorf("nothing may be written: %d rows", n)
	}
	var inv *metadata.InvalidError
	for name, req := range map[string]metadata.ApplyRequest{
		"empty":        {Provider: "anilist", ExternalID: "30002"},
		"unknown":      {Provider: "anilist", ExternalID: "30002", Take: []metadata.TakeField{{Field: "colour"}}},
		"book field":   {Provider: "anilist", ExternalID: "30002", Take: []metadata.TakeField{{Field: "isbn"}}},
		"add scalar":   {Provider: "anilist", ExternalID: "30002", Take: []metadata.TakeField{{Field: "year", Mode: "add"}}},
		"both":         {Provider: "anilist", ExternalID: "30002", Take: []metadata.TakeField{{Field: "year"}}, Keep: []metadata.Field{"year"}},
		"unknown prov": {Provider: "nope", ExternalID: "30002", Take: []metadata.TakeField{{Field: "year"}}},
	} {
		if err := e.svc.Apply(ctx, series(1), req); !errors.As(err, &inv) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := e.svc.Apply(ctx, series(1), metadata.ApplyRequest{Provider: "anilist", ExternalID: "zzz",
		Take: []metadata.TakeField{{Field: "year"}}}); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("unknown record: %v", err)
	}
}

func TestApplyMatchOption(t *testing.T) {
	e := pickEnv(t)
	ctx := context.Background()
	req := metadata.ApplyRequest{Provider: "anilist", ExternalID: "30002", Take: []metadata.TakeField{{Field: "summary"}}}
	if err := e.svc.Apply(ctx, series(1), req); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_matches WHERE target_id = 1`); n != 0 {
		t.Errorf("match false records no match: %d", n)
	}
	if c, _ := e.svc.Queue.Counts(ctx); c.Queued != 0 {
		t.Errorf("match false queues no refresh: %+v", c)
	}
	req.Match = true
	if err := e.svc.Apply(ctx, series(1), req); err != nil {
		t.Fatal(err)
	}
	if got := e.str(`SELECT status || ':' || external_id FROM metadata_matches WHERE target_id = 1 AND provider = 'anilist'`); got != "confirmed:30002" {
		t.Errorf("match: %q", got)
	}
	if c, _ := e.svc.Queue.Counts(ctx); c.Queued != 1 {
		t.Errorf("refresh queued: %+v", c)
	}
}

func TestFieldSearchGroups(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	rec := func(id, title string, year int, summary, kind string) metadata.SeriesMetadata {
		return metadata.SeriesMetadata{Common: metadata.Common{ExternalID: id, Title: title, Year: year, Summary: summary, SummaryKind: kind,
			Genres: []string{"Action", "Fantasy"}}}
	}
	exact := func(f *metadatatest.Fake) {
		f.SearchSeriesFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
			return []metadata.Candidate{{ExternalID: "x", Title: q.Title, Year: 1989}, {ExternalID: "far", Title: "Completely Different Thing"}}, nil
		}
	}
	a := metadatatest.New("a").AddSeries(rec("x", "Berserk", 1989, "Guts.", metadata.SummaryBlurb)).
		AddSeries(rec("far", "Completely Different Thing", 1900, "No.", ""))
	b := metadatatest.New("b").AddSeries(rec("x", "Berserk", 1989, "  guts. ", metadata.SummaryPlot))
	c := metadatatest.New("c").AddSeries(rec("x", "Berserk", 2002, "Other", ""))
	d := metadatatest.New("d")
	d.SetErr(errors.New("boom"))
	for _, f := range []*metadatatest.Fake{a, b, c, d} {
		exact(f)
		e.enable(f)
	}
	ctx := context.Background()

	res, err := e.svc.SearchField(ctx, series(1), "year", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Asked != 4 || len(res.Failed) != 1 || res.Failed[0].Provider != "d" || len(res.Groups) != 2 {
		t.Fatalf("%+v", res)
	}
	g := res.Groups[0]
	if g.Value != 1989 || g.Providers != 2 || !g.SameAsCurrent || res.Groups[1].Value != 2002 || res.Groups[1].SameAsCurrent {
		t.Errorf("groups: %+v", res.Groups)
	}
	if res.Current.Value != 1989 || res.Current.Origin != "file" {
		t.Errorf("current: %+v", res.Current)
	}
	// Texts are grouped ignoring case and spacing; plot wins over blurb.
	res, err = e.svc.SearchField(ctx, series(1), "summary", "", "")
	if err != nil || len(res.Groups) != 2 || res.Groups[0].Providers != 2 || res.Groups[0].SummaryKind != metadata.SummaryPlot {
		t.Fatalf("%v %+v", err, res.Groups)
	}
	// Lists as sets; one provider only.
	res, err = e.svc.SearchField(ctx, series(1), "genres", "", "a")
	if err != nil || res.Asked != 1 || len(res.Groups) != 1 || len(res.Groups[0].Sources) != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	var inv *metadata.InvalidError
	if _, err := e.svc.SearchField(ctx, series(1), "title", "", ""); !errors.As(err, &inv) {
		t.Errorf("title: %v", err)
	}
	if _, err := e.svc.SearchField(ctx, series(1), "isbn", "", ""); !errors.As(err, &inv) {
		t.Errorf("isbn on series: %v", err)
	}
}
