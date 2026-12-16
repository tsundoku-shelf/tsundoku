package metadata

import "slices"

// Merge precedence, per field, highest first:
//
//  1. Locked fields (series_locked_fields / book_locked_fields, e.g. from <lockedfield> in
//     series.nfo) are never changed.
//     Fields a person picked from a provider or decided to keep (MergeInput.Kept, kinds "pick" and
//     "keep" in metadata_field_sources) are left alone the same way, even when they are empty.
//  2. Values that are already there and were not written by a provider: they came from the files,
//     series.nfo or a manual edit. Ownership is recorded in metadata_field_sources: a non-empty
//     value without a row there is "local" and wins over every provider.
//  3. Providers, in the configured priority for the media type: the first one with a non-empty
//     value wins. Values written by a provider are replaced on refresh, so a provider that is
//     moved up in the priority list takes over.
//
// Summaries come in two kinds (Fields.SummaryKind): a plot summary of the story and a blurb, the
// publisher's text about the book. With MergeInput.PreferPlot the first provider with a plot summary
// wins even if a provider with a higher priority has a blurb; without a plot summary the usual order
// applies. Locked and local values win as before.
//
// Lists (genres, tags, alternative titles, authors) are taken whole from the winning provider, not
// combined.

// Source is the metadata one provider delivered.
type Source struct {
	Provider string
	Fields   Fields
}

// MergeInput is everything Merge needs; it does not touch the database.
type MergeInput struct {
	// Current is what the entry has now.
	Current Fields
	// Owners tells for each field which provider wrote the current value. Fields not in the map
	// are local (see above) if they have a value.
	Owners map[Field]string
	Locked map[Field]bool
	// Kept are fields a person decided about: a value picked from a provider, or a current value
	// (also an empty one) kept on purpose. Providers never change them, like locked fields.
	Kept map[Field]bool
	// Providers in priority order, highest priority first.
	Providers []Source
	// PreferPlot lets a plot summary win over blurbs of providers with higher priority.
	PreferPlot bool
	// Fields to consider; nil means all. Series and books use different sets.
	Fields []Field
}

// MergeResult is the outcome of a merge.
type MergeResult struct {
	// Values is Current with the changes applied.
	Values Fields
	// Changed lists the fields whose value differs from Current and has to be written.
	Changed []Field
	// Owners lists fields whose owner is set or changes, including fields whose value did not
	// change but came from a different provider now. Store these in metadata_field_sources.
	Owners map[Field]string
}

// Merge decides the value of each field. It is a pure function.
func Merge(in MergeInput) MergeResult {
	res := MergeResult{Values: in.Current, Owners: map[Field]string{}}
	// Values shares slices with Current; set always clones, so Current stays untouched.
	fields := in.Fields
	if fields == nil {
		fields = append(append([]Field{}, SeriesFields...), BookFields...)
	}
	seen := map[Field]bool{}
	for _, f := range fields {
		if seen[f] {
			continue
		}
		seen[f] = true
		if in.Locked[f] || in.Kept[f] {
			continue
		}
		owner, owned := in.Owners[f]
		if !owned && !in.Current.IsEmpty(f) {
			continue // local value
		}
		order := in.Providers
		if f == FieldSummary && in.PreferPlot {
			// Stable: plot summaries first, each group in priority order.
			order = slices.Clone(order)
			slices.SortStableFunc(order, func(a, b Source) int {
				return plotRank(a.Fields) - plotRank(b.Fields)
			})
		}
		for i := range order {
			src := &order[i]
			if src.Fields.IsEmpty(f) {
				continue
			}
			if !in.Current.Equal(&src.Fields, f) {
				res.Values.set(f, &src.Fields)
				res.Changed = append(res.Changed, f)
				res.Owners[f] = src.Provider
			} else if !owned || owner != src.Provider {
				res.Owners[f] = src.Provider
			}
			break
		}
	}
	return res
}

// plotRank is 0 for a source with a plot summary, 1 otherwise.
func plotRank(f Fields) int {
	if f.Summary != "" && f.SummaryKind == SummaryPlot {
		return 0
	}
	return 1
}
