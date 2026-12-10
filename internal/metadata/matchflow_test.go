package metadata_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

// candidatesOf makes a provider that always returns the same series candidates.
func candidatesOf(id string, cands ...metadata.Candidate) *metadatatest.Fake {
	f := metadatatest.New(id)
	f.SearchSeriesFn = func(context.Context, metadata.Query) ([]metadata.Candidate, error) { return cands, nil }
	return f
}

func TestProvidersConfirmEachOther(t *testing.T) {
	hit := metadata.Candidate{ExternalID: "1", Title: "Dune", Authors: []string{"Frank Herbert"}}
	run := func(e *env) {
		e.series(1, "Dune", 2)
		exec(t, e.db, `UPDATE series SET year = NULL WHERE id = 1`) // nothing but the title to go on
		e.start()
		if _, err := e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, series(1)); err != nil {
			t.Fatal(err)
		}
		e.idle()
	}
	e := newEnv(t)
	e.enable(candidatesOf("a", hit))
	run(e)
	if got := e.str(`SELECT status FROM metadata_matches WHERE provider = 'a'`); got != "pending" {
		t.Errorf("a lone provider with a title match: %q", got)
	}

	e = newEnv(t)
	other := hit
	other.ExternalID, other.Authors = "x9", []string{"Herbert, Frank"}
	e.enable(candidatesOf("a", hit))
	e.enable(candidatesOf("b", other))
	run(e)
	for _, p := range []string{"a", "b"} {
		if got := e.str(`SELECT status FROM metadata_matches WHERE provider = ?`, p); got != "auto" {
			t.Errorf("%s: %q, want auto (the other provider agrees)", p, got)
		}
	}
	// The candidates stay with the decision, for the match corpus.
	var cands []metadata.Candidate
	if err := json.Unmarshal([]byte(e.str(`SELECT candidates FROM metadata_matches WHERE provider = 'a'`)), &cands); err != nil || len(cands) != 1 {
		t.Fatalf("stored candidates: %v %v", cands, err)
	}
	if v := verdict(cands[0], metadata.SignalAgreement); v != metadata.VerdictMatch || cands[0].Rank <= cands[0].Score {
		t.Errorf("stored reasons: %+v", cands[0])
	}
}

func TestQueryCarriesLocalFacts(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Bleach", 1)
	exec(t, e.db, `UPDATE series SET publisher = NULL WHERE id = 1`)
	exec(t, e.db, `INSERT INTO books (id, library_id, series_id, path, format, title, size_bytes, number, isbn, publisher) VALUES
		(1, 1, 1, '/m/1.cbz', 'cbz', 'Bleach 1', 1, 1, '9783551762290', 'Carlsen'),
		(2, 1, 1, '/m/2.cbz', 'cbz', 'Bleach 2', 1, 2, '9783551762306', 'Carlsen'),
		(3, 1, 1, '/m/9.cbz', 'cbz', 'Bleach 9', 1, 9, NULL, NULL)`)
	var got metadata.Query
	p := metadatatest.New("a")
	p.SearchSeriesFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		got = q
		return nil, nil
	}
	e.enable(p)
	if _, err := e.svc.Search(context.Background(), series(1), "a", ""); err != nil {
		t.Fatal(err)
	}
	if got.LocalVolumes != 3 || got.HighestVolume != 9 || got.Publisher != "Carlsen" || len(got.ISBNs) != 2 {
		t.Errorf("query: %+v", got)
	}
	if got.Language != "de" {
		t.Errorf("language from the ISBNs: %q", got.Language)
	}
}
