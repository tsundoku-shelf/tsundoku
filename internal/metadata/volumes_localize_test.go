package metadata_test

import (
	"context"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

func f64(f float64) *float64 { return &f }

// A German series whose known volumes have English titles: the missing volumes are looked up per volume.
func TestLocalizeVolumes(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `UPDATE series SET language = 'de', total_volumes = 4 WHERE id = 1`)
	exec(t, e.db, `INSERT INTO series_known_volumes (series_id, number, release_date, provider, title, language) VALUES
		(1, 1, '', 'anilist', 'The Black Swordsman', 'en'), (1, 2, '', 'anilist', 'The Brand', 'en'),
		(1, 3, '', 'anilist', 'The Guardian', 'en'), (1, 4, '', 'anilist', 'The Golden Age', 'en')`)
	exec(t, e.db, `INSERT INTO books (library_id, series_id, path, format, title, size_bytes, number) VALUES (1, 1, '/m/b1.cbz', 'cbz', 'Berserk 1', 1, 1)`)
	dnb := metadatatest.New("dnb")
	dnb.SearchBookFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		if q.Language != "de" || q.SeriesTitle != "Berserk" || q.VolumeNumber == nil {
			t.Errorf("query: %+v", q)
			return nil, nil
		}
		switch *q.VolumeNumber {
		case 3:
			return []metadata.Candidate{
				{ExternalID: "en3", Title: "Berserk, Vol. 3: The Guardian", Language: "en", Series: "Berserk", SeriesIndex: f64(3)},
				{ExternalID: "de3", Title: "Berserk 3: Der Wächter", Language: "de", Series: "Berserk", SeriesIndex: f64(3), Year: 2020, ISBNs: []string{"9783551762153"}},
			}, nil
		case 4:
			return []metadata.Candidate{{ExternalID: "x", Title: "Berserk 5", Language: "de", Series: "Berserk", SeriesIndex: f64(5)}}, nil
		}
		return nil, nil
	}
	e.enable(dnb)
	if err := e.svc.LocalizeVolumes(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if got := e.str(`SELECT title || '|' || release_date || '|' || isbn || '|' || provider FROM series_volume_lookups WHERE number = 3`); got != "Der Wächter|2020|9783551762153|dnb" {
		t.Errorf("volume 3: %q", got)
	}
	// Wrong position and no result: recorded as looked up, nothing found; the owned volume 1 is not asked.
	if got := e.str(`SELECT group_concat(number || '=' || provider, ',') FROM (SELECT * FROM series_volume_lookups ORDER BY number)`); got != "2.0=,3.0=dnb,4.0=" {
		t.Errorf("lookups: %q", got)
	}
	// Looked up again only after a month.
	calls := dnb.Calls("SearchBook")
	if err := e.svc.LocalizeVolumes(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if dnb.Calls("SearchBook") != calls {
		t.Error("volumes were asked again within the month")
	}
}

// Known volumes of a German series pass through the cleanup: no junk, no English duplicate, one per number.
func TestKnownVolumesCleanedForLanguage(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `UPDATE series SET language = 'de' WHERE id = 1`)
	md := berserk()
	md.Volumes = []metadata.VolumeMetadata{
		{Number: 1, Title: "Berserk Box Set 1-3", Language: "de"},
		{Number: 1, Title: "Berserk 1: The Black Swordsman", Language: "en"},
		{Number: 1, Title: "Berserk 1: Der schwarze Schwertkämpfer", Language: "de", ReleaseDate: "2002-03-01"},
		{Number: 2, Title: "Berserk 2: The Brand", Language: "en"},
	}
	e.enable(metadatatest.New("anilist").AddSeries(md))
	e.start()
	if _, err := e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1}); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if got := e.str(`SELECT group_concat(number || '=' || title || '@' || release_date || '/' || language, '|') FROM (SELECT * FROM series_known_volumes ORDER BY number)`); got != "1.0=Der schwarze Schwertkämpfer@2002-03-01/de" {
		t.Errorf("known volumes: %q", got)
	}
}

// Volumes staff hid or titled by hand are not looked up, and a metadata run keeps the hand-kept list.
func TestLocalizeSkipsManualVolumesAndRunKeepsThem(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `UPDATE series SET language = 'de', total_volumes = 3 WHERE id = 1`)
	exec(t, e.db, `INSERT INTO series_known_volumes (series_id, number, release_date, provider, title, language) VALUES
		(1, 1, '', 'anilist', 'The Black Swordsman', 'en'), (1, 2, '', 'anilist', 'The Brand', 'en'), (1, 3, '', 'anilist', 'The Guardian', 'en')`)
	exec(t, e.db, `INSERT INTO series_manual_volumes (series_id, number, title, hidden) VALUES (1, 1, '', 1), (1, 2, 'Das Brandzeichen', 0)`)
	dnb := metadatatest.New("dnb")
	var asked []float64
	dnb.SearchBookFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		asked = append(asked, *q.VolumeNumber)
		return nil, nil
	}
	e.enable(dnb)
	if err := e.svc.LocalizeVolumes(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != 3 {
		t.Errorf("asked %v, want only volume 3", asked)
	}
	// A metadata run replaces the provider's list; the hand-kept rows stay.
	e.enable(metadatatest.New("anilist").AddSeries(berserk()))
	e.start()
	if _, err := e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1}); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if got := e.str(`SELECT group_concat(number || '=' || title || '=' || hidden, ',') FROM (SELECT * FROM series_manual_volumes ORDER BY number)`); got != "1.0==1,2.0=Das Brandzeichen=0" {
		t.Errorf("manual volumes after a run: %q", got)
	}
}

// A provider that serves books is asked for a book, also for a manga series.
func TestLocalizeMangaVolumesAsksForBooks(t *testing.T) {
	e := newEnv(t)
	e.series(1, "One Piece", 1) // library 1 is a manga library
	exec(t, e.db, `UPDATE series SET language = 'de', total_volumes = 1 WHERE id = 1`)
	var asked metadata.MediaType
	wiki := metadatatest.New("wikipedia")
	wiki.SearchBookFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		asked = q.MediaType
		return nil, nil
	}
	e.enable(wiki)
	if err := e.svc.LocalizeVolumes(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if asked != metadata.MediaBook {
		t.Errorf("asked for %q", asked)
	}
}

// A title found by a provider that is no longer built in stays when the volume is looked up again and
// nothing is found.
func TestLocalizeVolumesKeepsRemovedProvidersTitle(t *testing.T) {
	e := newEnv(t)
	e.series(1, "One Piece", 1)
	exec(t, e.db, `UPDATE series SET language = 'de', total_volumes = 1 WHERE id = 1`)
	exec(t, e.db, `INSERT INTO series_volume_lookups (series_id, number, language, title, provider, checked_at)
		VALUES (1, 1, 'de', 'Romance Dawn', 'thalia', '2000-01-01 00:00:00')`)
	wiki := metadatatest.New("wikipedia")
	e.enable(wiki)
	for range 2 { // the second run is within the lookup age and asks nothing
		if err := e.svc.LocalizeVolumes(context.Background(), 1); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.str(`SELECT provider || ':' || title FROM series_volume_lookups`); got != "thalia:Romance Dawn" || wiki.Calls("SearchBook") != 1 {
		t.Errorf("lookup %q after %d searches", got, wiki.Calls("SearchBook"))
	}
}
