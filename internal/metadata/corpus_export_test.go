package metadata_test

import (
	"context"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestResolveKeepsCandidatesAndExportsCorpus(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `UPDATE series SET year = NULL WHERE id = 1`)
	p := candidatesOf("a",
		metadata.Candidate{ExternalID: "1", Title: "Berserk", Authors: []string{"Somebody"}},
		metadata.Candidate{ExternalID: "2", Title: "Berserk Gaiden", Year: 1989})
	e.enable(p)
	e.start()
	ctx := context.Background()
	if _, err := e.svc.Queue.Enqueue(ctx, metadata.JobMatch, 0, false, series(1)); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if got := e.str(`SELECT status FROM metadata_matches`); got != "pending" {
		t.Fatalf("status %q", got)
	}
	if _, err := e.svc.Resolve(ctx, series(1), "a", metadata.ActionConfirm, "2"); err != nil {
		t.Fatal(err)
	}
	e.idle()
	c, err := e.svc.ExportCorpus(ctx, 0)
	if err != nil || len(c.Cases) != 1 {
		t.Fatalf("%+v %v", c, err)
	}
	cs := c.Cases[0]
	if cs.Label.Status != metadata.MatchConfirmed || cs.Label.ExternalID != "2" || len(cs.Candidates) != 2 || cs.Query.Title != "Berserk" ||
		!strings.HasPrefix(cs.Name, "series-1-") {
		t.Errorf("case: %+v", cs)
	}
	if _, err := e.svc.Resolve(ctx, series(1), "a", metadata.ActionReject, ""); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if c, _ := e.svc.ExportCorpus(ctx, 0); len(c.Cases) != 1 || c.Cases[0].Label.Status != metadata.MatchRejected || len(c.Cases[0].Candidates) != 2 {
		t.Errorf("rejected: %+v", c)
	}
}
