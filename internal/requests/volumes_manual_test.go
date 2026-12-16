package requests

import (
	"reflect"
	"testing"
)

// manualSeries makes series 1 with the given total and the provider volumes of volumes_test.
func manualSeries(t *testing.T, f *fixture, total int, extra ...string) {
	t.Helper()
	stmts := append([]string{
		`INSERT INTO libraries (id, name, root_path, kind, mode) VALUES (1, 'M', '/x', 'manga', 'managed')`,
		`INSERT INTO series (id, library_id, title, total_volumes, volumes_checked_at) VALUES (1, 1, 'Berserk', ` + string(rune('0'+total)) + `, datetime('now'))`,
	}, extra...)
	for _, q := range stmts {
		if _, err := f.store.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

func TestManualHiddenVolumeIsNotMissing(t *testing.T) {
	f := newFixture(t, false)
	manualSeries(t, f, 5,
		`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (1, 3, '', 'p', 'Box Set')`,
		`INSERT INTO series_manual_volumes (series_id, number, hidden) VALUES (1, 3, 1)`)
	v, err := f.store.SeriesVolumes(ctx(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Info.Titles[3]; ok || !v.Info.Hidden[3] {
		t.Fatalf("hidden volume still known: %+v", v.Info)
	}
	if got := v.Plan(today).Missing; !reflect.DeepEqual(got, []float64{1, 2, 4, 5}) {
		t.Fatalf("missing: %v", got)
	}
}

func TestManualAddedVolumeBeyondTotal(t *testing.T) {
	f := newFixture(t, false)
	manualSeries(t, f, 3,
		`INSERT INTO series_manual_volumes (series_id, number, title, author, release_date, added) VALUES (1, 5, 'Fünf', 'A, B', '2020-01-01', 1), (1, 6, '', '', '2999-01-01', 1)`)
	v, err := f.store.SeriesVolumes(ctx(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	plan := v.Plan(today)
	if !reflect.DeepEqual(plan.Missing, []float64{1, 2, 3, 5}) || len(plan.Announced) != 1 || plan.Announced[0].Number != 6 {
		t.Fatalf("plan: %+v", plan)
	}
	if v.Info.Titles[5] != "Fünf" || v.Info.ManualAuthors[5] != "A, B" {
		t.Fatalf("info: %+v", v.Info)
	}
}

func TestManualTitleAndDateWinOverProviderAndLookup(t *testing.T) {
	f := newFixture(t, false)
	manualSeries(t, f, 3,
		`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (1, 2, '2999-05-01', 'p', 'Provider Title')`,
		`INSERT INTO series_volume_lookups (series_id, number, language, title, release_date, provider) VALUES (1, 2, 'de', 'Lookup Titel', '2999-06-01', 'dnb')`,
		`INSERT INTO series_manual_volumes (series_id, number, title, release_date) VALUES (1, 2, 'Von Hand', '2001-02-03')`)
	v, err := f.store.SeriesVolumes(ctx(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	if v.Info.Titles[2] != "Von Hand" {
		t.Fatalf("title: %q", v.Info.Titles[2])
	}
	if _, ok := v.Info.Sources[2]; ok {
		t.Fatalf("sources: %v", v.Info.Sources)
	}
	// The date is in the past: the volume is a gap, not announced.
	plan := v.Plan(today)
	if !reflect.DeepEqual(plan.Missing, []float64{1, 2, 3}) || len(plan.Announced) != 0 {
		t.Fatalf("plan: %+v", plan)
	}
}

// A metadata run replaces series_known_volumes; the hand-kept table is not touched by that.
func TestManualVolumesSurviveReplacedKnownVolumes(t *testing.T) {
	f := newFixture(t, false)
	manualSeries(t, f, 3,
		`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (1, 2, '', 'p', 'Old')`,
		`INSERT INTO series_manual_volumes (series_id, number, title, hidden) VALUES (1, 2, 'Mine', 0), (1, 3, '', 1)`)
	for _, q := range []string{`DELETE FROM series_known_volumes WHERE series_id = 1`,
		`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (1, 2, '', 'p', 'New'), (1, 3, '', 'p', 'Box')`} {
		if _, err := f.store.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	v, err := f.store.SeriesVolumes(ctx(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	if v.Info.Titles[2] != "Mine" || !v.Info.Hidden[3] {
		t.Fatalf("info: %+v", v.Info)
	}
}
