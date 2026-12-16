package metadata_test

import (
	"slices"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestMergePrecedence(t *testing.T) {
	cur := metadata.Fields{
		Title:    "Folder Title",
		Summary:  "written by hand or from series.nfo",
		Status:   "ongoing", // written by anilist earlier
		Language: "",
	}
	in := metadata.MergeInput{
		Current: cur,
		Owners:  map[metadata.Field]string{metadata.FieldStatus: "anilist"},
		Locked:  map[metadata.Field]bool{metadata.FieldPublisher: true},
		Providers: []metadata.Source{
			{Provider: "anilist", Fields: metadata.Fields{
				Title: "AniList Title", Summary: "anilist summary", Status: "ended", Publisher: "Locked Publisher",
				Genres: []string{"Action"}, Language: "ja", Year: 1989,
			}},
			{Provider: "mangadex", Fields: metadata.Fields{
				Summary: "mangadex summary", Status: "ongoing", Genres: []string{"Drama", "Fantasy"},
				Tags: []string{"Dark"}, Language: "en", AgeRating: "18",
			}},
		},
		Fields: metadata.SeriesFields,
	}
	res := metadata.Merge(in)
	v := res.Values
	check := func(name string, got, want any) {
		t.Helper()
		if !equal(got, want) {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	check("title (local value stays)", v.Title, "Folder Title")
	check("summary (local value stays)", v.Summary, "written by hand or from series.nfo")
	check("publisher (locked)", v.Publisher, "")
	check("status (provider-owned, replaced by the first provider)", v.Status, "ended")
	check("genres (first provider with a value)", v.Genres, []string{"Action"})
	check("tags (falls through to the second)", v.Tags, []string{"Dark"})
	check("language (first non-empty wins)", v.Language, "ja")
	check("age rating (only the second has it)", v.AgeRating, "18")
	check("year", v.Year, 1989)

	if slices.Contains(res.Changed, metadata.FieldTitle) || slices.Contains(res.Changed, metadata.FieldPublisher) {
		t.Errorf("changed: %v", res.Changed)
	}
	if res.Owners[metadata.FieldStatus] != "anilist" || res.Owners[metadata.FieldTags] != "mangadex" ||
		res.Owners[metadata.FieldGenres] != "anilist" {
		t.Errorf("owners: %v", res.Owners)
	}
	if _, ok := res.Owners[metadata.FieldTitle]; ok {
		t.Errorf("a local field must not get an owner: %v", res.Owners)
	}
	// Current is untouched even though lists are shared.
	if cur.Status != "ongoing" || in.Current.Genres != nil {
		t.Errorf("input modified: %+v", in.Current)
	}
}

func TestMergePriorityOrderAndOwnership(t *testing.T) {
	a := metadata.Source{Provider: "a", Fields: metadata.Fields{Summary: "from a"}}
	b := metadata.Source{Provider: "b", Fields: metadata.Fields{Summary: "from b"}}

	res := metadata.Merge(metadata.MergeInput{Providers: []metadata.Source{b, a}, Fields: metadata.SeriesFields})
	if res.Values.Summary != "from b" || res.Owners[metadata.FieldSummary] != "b" {
		t.Fatalf("b first: %+v", res)
	}

	// Priority changed: a is now first; the value b wrote is replaced because b owns it.
	res = metadata.Merge(metadata.MergeInput{
		Current: res.Values, Owners: res.Owners, Providers: []metadata.Source{a, b}, Fields: metadata.SeriesFields})
	if res.Values.Summary != "from a" || res.Owners[metadata.FieldSummary] != "a" ||
		!slices.Equal(res.Changed, []metadata.Field{metadata.FieldSummary}) {
		t.Fatalf("a first: %+v", res)
	}

	// Same value from another provider: nothing to write, but the owner changes.
	c := metadata.Source{Provider: "c", Fields: metadata.Fields{Summary: "from a"}}
	res = metadata.Merge(metadata.MergeInput{
		Current: res.Values, Owners: res.Owners, Providers: []metadata.Source{c}, Fields: metadata.SeriesFields})
	if len(res.Changed) != 0 || res.Owners[metadata.FieldSummary] != "c" {
		t.Fatalf("reattribution: %+v", res)
	}

	// A provider that has nothing leaves the old value alone.
	res = metadata.Merge(metadata.MergeInput{
		Current: res.Values, Owners: res.Owners, Providers: []metadata.Source{{Provider: "d"}}, Fields: metadata.SeriesFields})
	if res.Values.Summary != "from a" || len(res.Changed) != 0 || len(res.Owners) != 0 {
		t.Fatalf("empty provider: %+v", res)
	}
}

func TestMergeLockedAlsoBlocksProviderOwnedValues(t *testing.T) {
	res := metadata.Merge(metadata.MergeInput{
		Current:   metadata.Fields{Summary: "old"},
		Owners:    map[metadata.Field]string{metadata.FieldSummary: "a"},
		Locked:    map[metadata.Field]bool{metadata.FieldSummary: true},
		Providers: []metadata.Source{{Provider: "a", Fields: metadata.Fields{Summary: "new"}}},
	})
	if res.Values.Summary != "old" || len(res.Changed) != 0 {
		t.Fatalf("%+v", res)
	}
}

func TestMergeFieldRestriction(t *testing.T) {
	res := metadata.Merge(metadata.MergeInput{
		Providers: []metadata.Source{{Provider: "a", Fields: metadata.Fields{Summary: "s", ISBN: "9783161484100"}}},
		Fields:    []metadata.Field{metadata.FieldISBN},
	})
	if res.Values.Summary != "" || res.Values.ISBN == "" {
		t.Fatalf("%+v", res.Values)
	}
}

func TestNormalizeField(t *testing.T) {
	for in, want := range map[string]metadata.Field{
		"summary": metadata.FieldSummary, "Summary": metadata.FieldSummary, "genre": metadata.FieldGenres,
		"sorttitle": metadata.FieldSortTitle, "original-title": metadata.FieldOriginalTitle,
		"totalvolumes": metadata.FieldTotalVolumes, "agerating": metadata.FieldAgeRating,
		"author": metadata.FieldAuthors, "age_rating": metadata.FieldAgeRating,
	} {
		if got := metadata.NormalizeField(in); got != want {
			t.Errorf("NormalizeField(%q) = %q, want %q", in, got, want)
		}
	}
}

func equal(a, b any) bool {
	if sa, ok := a.([]string); ok {
		return slices.Equal(sa, b.([]string))
	}
	return a == b
}

func TestMergePrefersPlotSummary(t *testing.T) {
	blurb := metadata.Source{Provider: "dnb", Fields: metadata.Fields{Summary: "back cover text", SummaryKind: metadata.SummaryBlurb}}
	unmarked := metadata.Source{Provider: "kobo", Fields: metadata.Fields{Summary: "shop text"}}
	plot := metadata.Source{Provider: "wikipedia", Fields: metadata.Fields{Summary: "Harry learns he is a wizard.", SummaryKind: metadata.SummaryPlot}}
	emptyPlot := metadata.Source{Provider: "wikipedia", Fields: metadata.Fields{SummaryKind: metadata.SummaryPlot}}
	run := func(prefer bool, cur metadata.Fields, owners map[metadata.Field]string, locked map[metadata.Field]bool, src ...metadata.Source) metadata.MergeResult {
		return metadata.Merge(metadata.MergeInput{Current: cur, Owners: owners, Locked: locked, Providers: src,
			Fields: metadata.BookFields, PreferPlot: prefer})
	}
	if r := run(true, metadata.Fields{}, nil, nil, blurb, unmarked, plot); r.Values.Summary != plot.Fields.Summary || r.Owners[metadata.FieldSummary] != "wikipedia" {
		t.Fatalf("plot should win: %+v", r)
	}
	if r := run(false, metadata.Fields{}, nil, nil, blurb, plot); r.Values.Summary != "back cover text" {
		t.Fatalf("priority without the setting: %+v", r)
	}
	if r := run(true, metadata.Fields{}, nil, nil, blurb, emptyPlot, unmarked); r.Values.Summary != "back cover text" {
		t.Fatalf("no plot available: %+v", r)
	}
	if r := run(true, metadata.Fields{Summary: "mine"}, nil, nil, blurb, plot); r.Values.Summary != "mine" {
		t.Fatalf("local value must stay: %+v", r)
	}
	if r := run(true, metadata.Fields{Summary: "old"}, map[metadata.Field]string{metadata.FieldSummary: "dnb"}, map[metadata.Field]bool{metadata.FieldSummary: true}, plot); r.Values.Summary != "old" {
		t.Fatalf("locked value must stay: %+v", r)
	}
	if r := run(true, metadata.Fields{Summary: "back cover text"}, map[metadata.Field]string{metadata.FieldSummary: "dnb"}, nil, blurb, plot); r.Values.Summary != plot.Fields.Summary {
		t.Fatalf("provider-owned blurb is replaced: %+v", r)
	}
}

func TestMergeSkipsKeptFields(t *testing.T) {
	src := metadata.Source{Provider: "p", Fields: metadata.Fields{Summary: "from p", Publisher: "Pub", Status: "ended", Year: 2000}}
	res := metadata.Merge(metadata.MergeInput{
		Current: metadata.Fields{Summary: "picked value", Year: 1999},
		// summary was picked, publisher kept while empty, year kept with its provider as owner.
		Owners:    map[metadata.Field]string{metadata.FieldYear: "p"},
		Kept:      map[metadata.Field]bool{metadata.FieldSummary: true, metadata.FieldPublisher: true, metadata.FieldYear: true},
		Providers: []metadata.Source{src}, Fields: metadata.SeriesFields})
	if res.Values.Summary != "picked value" || res.Values.Publisher != "" || res.Values.Year != 1999 {
		t.Errorf("kept fields changed: %+v", res.Values)
	}
	if res.Values.Status != "ended" || !slices.Equal(res.Changed, []metadata.Field{metadata.FieldStatus}) {
		t.Errorf("an open field must still be filled: %+v %v", res.Values, res.Changed)
	}
}
