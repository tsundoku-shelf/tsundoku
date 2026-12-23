package metadata_test

import (
	"context"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

// match queues the match job of series 1.
func (e *env) match() {
	e.t.Helper()
	if _, err := e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1}); err != nil {
		e.t.Fatal(err)
	}
}

// waitError waits until a job recorded an error.
func (e *env) waitError() {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for count(e.t, e.db, `SELECT COUNT(*) FROM metadata_jobs WHERE COALESCE(last_error, '') <> ''`) == 0 {
		if time.Now().After(deadline) {
			e.t.Fatal("the job did not fail")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// untouched checks that nothing of the job's result was written.
func (e *env) untouched() {
	e.t.Helper()
	for _, q := range []string{
		`SELECT COUNT(*) FROM metadata_matches`,
		`SELECT COUNT(*) FROM metadata_field_sources`,
		`SELECT COUNT(*) FROM series WHERE metadata_refreshed_at IS NOT NULL OR summary IS NOT NULL`,
	} {
		if n := count(e.t, e.db, q); n != 0 {
			e.t.Errorf("%s = %d", q, n)
		}
	}
}

func TestJobWithoutProvidersDoesNothing(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	p := metadatatest.New("anilist")
	p.Caps.SeriesSearch, p.Caps.BookSearch = false, false
	e.enable(p)
	e.start()
	e.match()
	e.idle()
	e.untouched()
}

func TestJobSkipsProvidersThatCannotHelp(t *testing.T) {
	for name, searchErr := range map[string]error{"unsupported": metadata.ErrUnsupported, "failing": &metadata.HTTPError{Status: 400, URL: "https://example.invalid"}} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.series(1, "Berserk", 1)
			bad := metadatatest.New("mangadex")
			bad.SearchSeriesFn = func(context.Context, metadata.Query) ([]metadata.Candidate, error) { return nil, searchErr }
			e.enable(bad)
			e.enable(metadatatest.New("anilist").AddSeries(berserk()))
			e.start()
			e.match()
			e.idle()
			if got := e.str(`SELECT group_concat(provider) FROM metadata_matches`); got != "anilist" {
				t.Errorf("matches of %q", got)
			}
			if got := e.str(`SELECT summary FROM series WHERE id = 1`); got == "" {
				t.Error("metadata not applied")
			}
		})
	}
}

func TestJobGoesOnWhenTheEntryIsGone(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `INSERT INTO series_provider_ids VALUES (1, 'anilist', 'gone')`)
	e.enable(metadatatest.New("anilist"))
	e.start()
	e.match()
	e.idle()
	if got := e.str(`SELECT status || ' ' || external_id FROM metadata_matches`); got != "confirmed gone" {
		t.Errorf("match %q", got)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM series WHERE metadata_refreshed_at IS NOT NULL`); n != 1 {
		t.Error("the run was not recorded")
	}
}

func TestJobFailingFetchWritesNothing(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `INSERT INTO series_provider_ids VALUES (1, 'anilist', '30002')`) // no search, only the fetch
	p := metadatatest.New("anilist").AddSeries(berserk())
	p.SetErr(&metadata.HTTPError{Status: 503, URL: "https://example.invalid"})
	e.enable(p)
	e.start()
	e.match()
	e.waitError()
	if got := e.str(`SELECT last_error FROM metadata_jobs`); got[:16] != "anilist: fetch: " {
		t.Errorf("last_error %q", got)
	}
	e.untouched()
}

func TestJobFailingWriteRollsBack(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `CREATE TRIGGER test_fail BEFORE INSERT ON series_provider_ids BEGIN SELECT RAISE(ABORT, 'boom'); END`)
	e.enable(metadatatest.New("anilist").AddSeries(berserk()))
	e.start()
	e.match()
	e.waitError()
	e.untouched()
}

func TestShutdownDuringPictureLookupWritesNothing(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	started := make(chan struct{})
	p := metadatatest.New("anilist").AddSeries(berserk())
	p.Caps.Banner = true
	p.BannerFn = func(ctx context.Context, _ metadata.Query) (string, error) {
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	}
	e.enable(p)
	e.start()
	e.match()
	<-started
	e.stop()
	e.svc.Wait()
	e.untouched()
	if got := e.str(`SELECT state || ' ' || attempts FROM metadata_jobs`); got != "queued 0" {
		t.Errorf("job after shutdown: %s", got)
	}
}
