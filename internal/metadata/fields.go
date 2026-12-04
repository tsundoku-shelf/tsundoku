package metadata

import (
	"slices"
	"strings"
)

// Field names a piece of metadata that can be merged, locked and attributed to a provider. The names
// are the ones stored in *_locked_fields and metadata_field_sources.
type Field string

const (
	FieldTitle         Field = "title"
	FieldSortTitle     Field = "sort_title"
	FieldOriginalTitle Field = "original_title"
	FieldAltTitles     Field = "alt_titles"
	FieldSummary       Field = "summary"
	FieldPublisher     Field = "publisher"
	FieldReleaseDate   Field = "release_date"
	FieldYear          Field = "year"
	FieldLanguage      Field = "language"
	FieldGenres        Field = "genres"
	FieldTags          Field = "tags"
	FieldAgeRating     Field = "age_rating"
	FieldStatus        Field = "status"
	FieldTotalVolumes  Field = "total_volumes"
	FieldAuthors       Field = "authors"
	FieldCover         Field = "cover"
	FieldISBN          Field = "isbn"
	FieldPageCount     Field = "page_count"
	FieldNumber        Field = "number" // volume number / series index
)

// SeriesFields are the fields that apply to series, BookFields those that apply to single volumes.
var (
	SeriesFields = []Field{FieldTitle, FieldSortTitle, FieldOriginalTitle, FieldAltTitles, FieldSummary,
		FieldPublisher, FieldYear, FieldLanguage, FieldGenres, FieldTags, FieldAgeRating, FieldStatus,
		FieldTotalVolumes, FieldAuthors, FieldCover}
	BookFields = []Field{FieldTitle, FieldSummary, FieldPublisher, FieldReleaseDate, FieldYear, FieldLanguage,
		FieldAgeRating, FieldAuthors, FieldCover, FieldISBN, FieldPageCount, FieldNumber}
)

var fieldAliases = map[string]Field{
	"sorttitle": FieldSortTitle, "sort-title": FieldSortTitle, "originaltitle": FieldOriginalTitle,
	"original-title": FieldOriginalTitle, "alttitles": FieldAltTitles, "alt-titles": FieldAltTitles,
	"releasedate": FieldReleaseDate, "release-date": FieldReleaseDate, "genre": FieldGenres,
	"tag": FieldTags, "agerating": FieldAgeRating, "age-rating": FieldAgeRating,
	"totalvolumes": FieldTotalVolumes, "total-volumes": FieldTotalVolumes, "author": FieldAuthors,
	"creators": FieldAuthors, "poster": FieldCover, "pagecount": FieldPageCount, "pages": FieldPageCount,
	"index": FieldNumber,
}

// NormalizeField maps the name of a locked field as written in series.nfo (<lockedfield>) or by the
// UI to a Field: case and "-" / "_" are ignored, and common singular forms are accepted.
func NormalizeField(s string) Field {
	s = strings.ToLower(strings.TrimSpace(s))
	if f, ok := fieldAliases[s]; ok {
		return f
	}
	s = strings.ReplaceAll(s, "-", "_")
	if f, ok := fieldAliases[strings.ReplaceAll(s, "_", "")]; ok {
		return f
	}
	return Field(s)
}

// Fields holds the value of every Field. The zero value of a member means "empty / unknown".
type Fields struct {
	Title         string
	SortTitle     string
	OriginalTitle string
	AltTitles     []string
	Summary       string
	SummaryKind   string // SummaryPlot or SummaryBlurb ("" = blurb); only the merge looks at it
	Publisher     string
	ReleaseDate   string
	Year          int
	Language      string
	Genres        []string
	Tags          []string
	AgeRating     string
	Status        string
	TotalVolumes  int
	Authors       []Person
	Cover         string // URL when it comes from a provider; the merge only decides, it does not download
	ISBN          string
	PageCount     int
	Number        *float64
}

// IsEmpty reports whether the field has no value.
func (f *Fields) IsEmpty(field Field) bool {
	switch field {
	case FieldTitle:
		return f.Title == ""
	case FieldSortTitle:
		return f.SortTitle == ""
	case FieldOriginalTitle:
		return f.OriginalTitle == ""
	case FieldAltTitles:
		return len(f.AltTitles) == 0
	case FieldSummary:
		return f.Summary == ""
	case FieldPublisher:
		return f.Publisher == ""
	case FieldReleaseDate:
		return f.ReleaseDate == ""
	case FieldYear:
		return f.Year == 0
	case FieldLanguage:
		return f.Language == ""
	case FieldGenres:
		return len(f.Genres) == 0
	case FieldTags:
		return len(f.Tags) == 0
	case FieldAgeRating:
		return f.AgeRating == ""
	case FieldStatus:
		return f.Status == ""
	case FieldTotalVolumes:
		return f.TotalVolumes == 0
	case FieldAuthors:
		return len(f.Authors) == 0
	case FieldCover:
		return f.Cover == ""
	case FieldISBN:
		return f.ISBN == ""
	case FieldPageCount:
		return f.PageCount == 0
	case FieldNumber:
		return f.Number == nil
	}
	return true
}

// Equal reports whether both have the same value in the field.
func (f *Fields) Equal(o *Fields, field Field) bool {
	switch field {
	case FieldTitle:
		return f.Title == o.Title
	case FieldSortTitle:
		return f.SortTitle == o.SortTitle
	case FieldOriginalTitle:
		return f.OriginalTitle == o.OriginalTitle
	case FieldAltTitles:
		return slices.Equal(f.AltTitles, o.AltTitles)
	case FieldSummary:
		return f.Summary == o.Summary
	case FieldPublisher:
		return f.Publisher == o.Publisher
	case FieldReleaseDate:
		return f.ReleaseDate == o.ReleaseDate
	case FieldYear:
		return f.Year == o.Year
	case FieldLanguage:
		return f.Language == o.Language
	case FieldGenres:
		return slices.Equal(f.Genres, o.Genres)
	case FieldTags:
		return slices.Equal(f.Tags, o.Tags)
	case FieldAgeRating:
		return f.AgeRating == o.AgeRating
	case FieldStatus:
		return f.Status == o.Status
	case FieldTotalVolumes:
		return f.TotalVolumes == o.TotalVolumes
	case FieldAuthors:
		return slices.Equal(f.Authors, o.Authors)
	case FieldCover:
		return f.Cover == o.Cover
	case FieldISBN:
		return f.ISBN == o.ISBN
	case FieldPageCount:
		return f.PageCount == o.PageCount
	case FieldNumber:
		return (f.Number == nil && o.Number == nil) || (f.Number != nil && o.Number != nil && *f.Number == *o.Number)
	}
	return true
}

// set copies the field from src.
func (f *Fields) set(field Field, src *Fields) {
	switch field {
	case FieldTitle:
		f.Title = src.Title
	case FieldSortTitle:
		f.SortTitle = src.SortTitle
	case FieldOriginalTitle:
		f.OriginalTitle = src.OriginalTitle
	case FieldAltTitles:
		f.AltTitles = slices.Clone(src.AltTitles)
	case FieldSummary:
		f.Summary, f.SummaryKind = src.Summary, src.SummaryKind
	case FieldPublisher:
		f.Publisher = src.Publisher
	case FieldReleaseDate:
		f.ReleaseDate = src.ReleaseDate
	case FieldYear:
		f.Year = src.Year
	case FieldLanguage:
		f.Language = src.Language
	case FieldGenres:
		f.Genres = slices.Clone(src.Genres)
	case FieldTags:
		f.Tags = slices.Clone(src.Tags)
	case FieldAgeRating:
		f.AgeRating = src.AgeRating
	case FieldStatus:
		f.Status = src.Status
	case FieldTotalVolumes:
		f.TotalVolumes = src.TotalVolumes
	case FieldAuthors:
		f.Authors = slices.Clone(src.Authors)
	case FieldCover:
		f.Cover = src.Cover
	case FieldISBN:
		f.ISBN = src.ISBN
	case FieldPageCount:
		f.PageCount = src.PageCount
	case FieldNumber:
		if src.Number != nil {
			n := *src.Number
			f.Number = &n
		} else {
			f.Number = nil
		}
	}
}

// Fields converts series metadata to the mergeable form.
func (m *SeriesMetadata) Fields() Fields {
	f := m.Common.fields()
	f.Status = m.Status
	f.TotalVolumes = m.TotalVolumes
	return f
}

// Fields converts book metadata to the mergeable form.
func (m *BookMetadata) Fields() Fields {
	f := m.Common.fields()
	f.ISBN = NormalizeISBN(m.ISBN)
	f.PageCount = m.PageCount
	if m.SeriesIndex != nil {
		n := *m.SeriesIndex
		f.Number = &n
	}
	return f
}

func (c *Common) fields() Fields {
	f := Fields{
		Title: strings.TrimSpace(c.Title), SortTitle: strings.TrimSpace(c.SortTitle),
		OriginalTitle: strings.TrimSpace(c.OriginalTitle), AltTitles: cleanList(c.AltTitles),
		Summary: strings.TrimSpace(c.Summary), SummaryKind: c.SummaryKind, Publisher: strings.TrimSpace(c.Publisher),
		ReleaseDate: strings.TrimSpace(c.ReleaseDate), Year: c.Year,
		Language: strings.ToLower(strings.TrimSpace(c.Language)),
		Genres:   cleanList(c.Genres), Tags: cleanList(c.Tags), AgeRating: strings.TrimSpace(c.AgeRating),
	}
	if f.SummaryKind != SummaryPlot {
		f.SummaryKind = SummaryBlurb
		f.Summary = CleanBlurb(f.Summary, f.Language)
	}
	if f.Year == 0 && len(f.ReleaseDate) >= 4 {
		f.Year = atoiPrefix(f.ReleaseDate[:4])
	}
	for _, p := range c.Authors {
		if p.Name = strings.TrimSpace(p.Name); p.Name != "" {
			if p.Role == "" {
				p.Role = RoleAuthor
			}
			f.Authors = append(f.Authors, p)
		}
	}
	for _, u := range c.CoverURLs {
		if u = strings.TrimSpace(u); u != "" {
			f.Cover = u
			break
		}
	}
	return f
}

// cleanList trims, drops empty entries and duplicates (case-insensitive), keeping the order.
func cleanList(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		k := strings.ToLower(s)
		if s == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, s)
	}
	return out
}

func atoiPrefix(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}
