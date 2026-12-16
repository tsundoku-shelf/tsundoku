package requests

import (
	"reflect"
	"testing"
	"time"
)

var today = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func TestPlanVolumesGaps(t *testing.T) {
	plan := PlanVolumes(VolumeInfo{Total: 6, Checked: true}, []float64{1, 2, 4}, nil, today)
	if want := []float64{3, 5, 6}; !reflect.DeepEqual(plan.Missing, want) {
		t.Fatalf("missing: %v, want %v", plan.Missing, want)
	}
	if len(plan.Announced) != 0 {
		t.Fatalf("announced: %v", plan.Announced)
	}
	// An active request takes a volume out of the gaps.
	plan = PlanVolumes(VolumeInfo{Total: 6}, []float64{1, 2, 4}, []float64{5}, today)
	if want := []float64{3, 6}; !reflect.DeepEqual(plan.Missing, want) {
		t.Fatalf("missing with a request: %v", plan.Missing)
	}
	// Everything there: no gaps. More volumes than the total are no problem.
	plan = PlanVolumes(VolumeInfo{Total: 3}, []float64{1, 2, 3, 4}, nil, today)
	if len(plan.Missing) != 0 {
		t.Fatalf("complete: %v", plan.Missing)
	}
}

func TestPlanVolumesUnknownTotal(t *testing.T) {
	// Nothing known: no gaps are guessed from the numbers in the library.
	plan := PlanVolumes(VolumeInfo{}, []float64{1, 2, 4}, nil, today)
	if len(plan.Missing) != 0 || len(plan.Announced) != 0 {
		t.Fatalf("unknown total: %+v", plan)
	}
	// A list without a total: its volumes are known, gaps between them are not.
	plan = PlanVolumes(VolumeInfo{Known: []KnownVolume{{1, ""}, {2, ""}, {3, ""}}}, []float64{1}, nil, today)
	if want := []float64{2, 3}; !reflect.DeepEqual(plan.Missing, want) {
		t.Fatalf("list only: %v", plan.Missing)
	}
}

func TestPlanVolumesDecimals(t *testing.T) {
	// 10.5 in the library never counts as 10 or 11, and never follows from a total.
	plan := PlanVolumes(VolumeInfo{Total: 11}, []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10.5, 11}, nil, today)
	if want := []float64{10}; !reflect.DeepEqual(plan.Missing, want) {
		t.Fatalf("decimal owned: %v", plan.Missing)
	}
	// A provider that lists 10.5 with a date makes it a known volume; owning it clears it.
	info := VolumeInfo{Total: 11, Known: []KnownVolume{{10.5, "2020-05-01"}}}
	// A listed decimal is an extra volume, not a gap.
	if p := PlanVolumes(info, []float64{1}, nil, today); contains(p.Missing, 10.5) || len(p.Extras) != 1 || p.Extras[0].Number != 10.5 {
		t.Fatalf("listed decimal: %+v", p)
	}
	if p := PlanVolumes(info, []float64{10.5}, nil, today); contains(p.Missing, 10.5) || len(p.Extras) != 0 {
		t.Fatalf("owned decimal: %+v", p)
	}
	// An undated decimal of a list is ignored when the total is known; zero and negative numbers are no volumes.
	info = VolumeInfo{Total: 3, Known: []KnownVolume{{1.5, ""}, {0, ""}, {-1, ""}}}
	if m := PlanVolumes(info, nil, nil, today).Missing; !reflect.DeepEqual(m, []float64{1, 2, 3}) {
		t.Fatalf("undated decimal: %v", m)
	}
}

func contains(s []float64, n float64) bool {
	for _, x := range s {
		if x == n {
			return true
		}
	}
	return false
}

func TestPlanVolumesAnnounced(t *testing.T) {
	info := VolumeInfo{Total: 6, Known: []KnownVolume{{7, "2027-01-06"}, {6, "2026-12-01"}, {8, "2026-12-03"}, {9, "2026-12"}, {10, "2027"}}}
	plan := PlanVolumes(info, []float64{1, 2, 3, 4, 5}, nil, today)
	// 6 and 8 are out (a date of today counts), 9 is in the running month and 10 in a later year.
	if want := []float64{6, 8}; !reflect.DeepEqual(plan.Missing, want) {
		t.Fatalf("missing: %v", plan.Missing)
	}
	want := []KnownVolume{{7, "2027-01-06"}, {9, "2026-12"}, {10, "2027"}}
	if !reflect.DeepEqual(plan.Announced, want) {
		t.Fatalf("announced: %v", plan.Announced)
	}
	// A listed volume beyond the total without a date is not invented.
	plan = PlanVolumes(VolumeInfo{Total: 3, Known: []KnownVolume{{7, ""}}}, []float64{1, 2, 3}, nil, today)
	if len(plan.Missing) != 0 {
		t.Fatalf("undated beyond total: %v", plan.Missing)
	}
	// A date in the future moves a number of the total from missing to announced.
	plan = PlanVolumes(VolumeInfo{Total: 3, Known: []KnownVolume{{3, "2027-02-01"}}}, []float64{1, 2}, nil, today)
	if len(plan.Missing) != 0 || len(plan.Announced) != 1 || plan.Announced[0].Number != 3 {
		t.Fatalf("future 3: %+v", plan)
	}
}

func TestVolumePlanBaseline(t *testing.T) {
	info := VolumeInfo{Total: 6, Known: []KnownVolume{{7, "2027-01-06"}}}
	plan := PlanVolumes(info, []float64{1, 2, 4}, nil, today)
	if b := plan.Baseline([]float64{1, 2, 4}); b != 6 {
		t.Fatalf("baseline: %v", b)
	}
	if b := PlanVolumes(VolumeInfo{Checked: true}, nil, nil, today).Baseline([]float64{12}); b != 12 {
		t.Fatalf("baseline of the library: %v", b)
	}
}

func TestPlanVolumesExtras(t *testing.T) {
	// A finished series of 7: 0.5, 1.5 (released) and 8 (released), 9 (announced) are extras, not gaps.
	info := VolumeInfo{Total: 7, Finished: true, Known: []KnownVolume{{0.5, "2001-11-01"}, {1.5, "2001-03-01"}, {8, "2016-07-31"}, {9, "2999-01-01"}}}
	owned := []float64{1, 2, 3, 4, 5, 6, 7}
	plan := PlanVolumes(info, owned, nil, today)
	if len(plan.Missing) != 0 || len(plan.Announced) != 0 {
		t.Fatalf("extras leaked into gaps: %+v", plan)
	}
	if want := []KnownVolume{{0.5, "2001-11-01"}, {1.5, "2001-03-01"}, {8, "2016-07-31"}, {9, "2999-01-01"}}; !reflect.DeepEqual(plan.Extras, want) {
		t.Fatalf("extras: %v", plan.Extras)
	}
	if !plan.Complete(info) {
		t.Fatal("a series with only extras left is complete")
	}
	// Owned or requested extras are not listed again.
	plan = PlanVolumes(info, append([]float64{8}, owned...), []float64{0.5}, today)
	if len(plan.Extras) != 2 || plan.Extras[0].Number != 1.5 || plan.Extras[1].Number != 9 {
		t.Fatalf("owned or requested extras: %v", plan.Extras)
	}
	// A running series: its total may lag, so a whole number beyond it is a normal volume.
	info.Finished = false
	plan = PlanVolumes(info, owned, nil, today)
	if want := []float64{8}; !reflect.DeepEqual(plan.Missing, want) || len(plan.Announced) != 1 || plan.Announced[0].Number != 9 || len(plan.Extras) != 2 {
		t.Fatalf("running series: %+v", plan)
	}
	// Unknown total: whole numbers stay as they are, fractions are extras.
	plan = PlanVolumes(VolumeInfo{Known: []KnownVolume{{1, ""}, {2, ""}, {2.5, ""}}}, []float64{1}, nil, today)
	if !reflect.DeepEqual(plan.Missing, []float64{2}) || len(plan.Extras) != 1 || plan.Extras[0].Number != 2.5 {
		t.Fatalf("unknown total: %+v", plan)
	}
}

func TestVolumeAuthor(t *testing.T) {
	for _, c := range []struct{ current, series, volume, want string }{
		{"Douglas Adams", "Douglas Adams", "John Lloyd, Jon Canter", "John Lloyd, Jon Canter"},
		{"douglas adams", "Douglas Adams", "John Lloyd", "John Lloyd"},
		{"", "Douglas Adams", "John Lloyd", "John Lloyd"},
		{"Someone Else", "Douglas Adams", "John Lloyd", ""}, // chosen by the requester
		{"Douglas Adams", "Douglas Adams", "", ""},          // unknown: fallback to the series author
		{"John Lloyd", "Douglas Adams", "John Lloyd", ""},
	} {
		if got := volumeAuthor(c.current, c.series, c.volume); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}
