package goodreads_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// testdata/series.html reproduces the structure of /series/45175-harry-potter as captured on
// 2026-12-04: ReactComponents.SeriesHeader, two SeriesList blocks (2 + 9 works, with seriesHeaders like
// "Book 0.5" and "Book 1-7") and FullPagePaginationControls (numWorks 11, perPage 100). Texts invented.

func TestGetSeries(t *testing.T) {
	s := newServer(t)
	m, err := provider(s).GetSeries(context.Background(), "45175-harry-potter")
	if err != nil {
		t.Fatal(err)
	}
	if m.ExternalID != "45175-harry-potter" || m.Title != "Harry Potter" {
		t.Fatalf("title: %+v", m.Common)
	}
	if m.Summary != "Orphan Harry learns he is a wizard and attends Hogwarts.\n\nSeven books, one dark lord. Millions of readers worldwide!" || m.SummaryKind != metadata.SummaryBlurb {
		t.Errorf("summary %q (%s)", m.Summary, m.SummaryKind)
	}
	// The count of "primary works" is the number of volumes, not the 11 works on the page.
	if m.TotalVolumes != 7 {
		t.Errorf("total %d", m.TotalVolumes)
	}
	// Whole "Book N" only: "Book 0.5", "Book 1.5" and the box set "Book 1-7" are no volumes; the second
	// "Book 1" (another edition) does not replace the first.
	var nums []float64
	for _, v := range m.Volumes {
		nums = append(nums, v.Number)
	}
	if !slices.Equal(nums, []float64{1, 2, 3, 4, 5, 6, 7}) {
		t.Fatalf("volumes %v", nums)
	}
	v1, v2 := m.Volumes[0], m.Volumes[1]
	if v1.Title != "Harry Potter and the Philosopher's Stone" || v1.ReleaseDate != "2008" || v1.PageCount != 273 ||
		v1.CoverURL != "https://i.gr-assets.com/images/S/compressed.photo.goodreads.com/books/1500000001i/1.jpg" {
		t.Errorf("%+v", v1)
	}
	if !slices.Equal(v1.Authors, []string{"J.K. Rowling"}) {
		t.Errorf("volume authors %v", v1.Authors)
	}
	if v2.Title != "Harry Potter and the Chamber of Secrets" || v2.ReleaseDate != "1998" ||
		!strings.HasSuffix(v2.CoverURL, "/2.jpg") {
		t.Errorf("%+v", v2)
	}
	if !slices.Equal(m.CoverURLs, []string{v1.CoverURL}) || len(m.Authors) != 1 || m.Authors[0] != (metadata.Person{Name: "J.K. Rowling", Role: metadata.RoleAuthor}) || m.Year != 2008 {
		t.Errorf("series fields: %+v", m.Common)
	}
	if len(m.Links) != 1 || m.Links[0] != (metadata.Link{Name: "Goodreads", URL: s.URL + "/series/45175-harry-potter"}) {
		t.Errorf("%+v", m.Links)
	}
	if len(s.reqs) != 1 {
		t.Errorf("one page: %v", s.reqs)
	}
	// The blurb filter runs on the series summary like on every blurb.
	if f := m.Fields(); strings.Contains(f.Summary, "Millions") || !strings.HasPrefix(f.Summary, "Orphan Harry") {
		t.Errorf("cleaned: %q", f.Summary)
	}
}

func TestGetSeriesPagination(t *testing.T) {
	s := newServer(t)
	m, err := provider(s).GetSeries(context.Background(), "7-big")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Volumes) != 2 || m.Volumes[1].Number != 2 || m.Title != "Big" {
		t.Errorf("%+v", m.Volumes)
	}
	if len(s.reqs) != 2 || !strings.HasSuffix(s.reqs[1], "/series/7-big?page=2") {
		t.Errorf("%v", s.reqs)
	}
}

func TestGetSeriesErrors(t *testing.T) {
	s := newServer(t)
	p := provider(s)
	for _, id := range []string{"../x", "abc", "", "45175/x"} {
		if _, err := p.GetSeries(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if _, err := p.GetSeries(context.Background(), "9-gone"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("404: %v", err)
	}
	_, err := p.GetSeries(context.Background(), "8-consent")
	var rl *metadata.RateLimitedError
	if !errors.As(err, &rl) || !metadata.IsTemporary(err) {
		t.Errorf("a page without the components is a block, not an empty series: %v", err)
	}
}

func TestSearchSeries(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchSeries(context.Background(), metadata.Query{MediaType: metadata.MediaBook, Title: "Harry Potter Series"})
	if err != nil {
		t.Fatal(err)
	}
	// Two books of the same series are one candidate; the third book has no series.
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	c := got[0]
	if c.Provider != "goodreads" || c.ExternalID != "45175-harry-potter" || c.Title != "Harry Potter" || c.FromBook ||
		!slices.Equal(c.Authors, []string{"J.K. Rowling"}) || c.URL != s.URL+"/series/45175-harry-potter" ||
		c.CoverURL != "https://i.gr-assets.com/images/S/compressed.photo.goodreads.com/books/1327962928i/60407403.jpg" {
		t.Errorf("%+v", c)
	}
	// One search and one page for each of the top three books.
	if len(s.reqs) != 4 {
		t.Errorf("bounded requests: %v", s.reqs)
	}
	// The candidate is a native series: its ID is not a fallback ID.
	if _, _, ok := metadata.ParseFallbackID(c.ExternalID); ok {
		t.Error("fallback ID")
	}
	if got, err := provider(s).SearchSeries(context.Background(), metadata.Query{Title: " "}); err != nil || got != nil {
		t.Errorf("%v %v", got, err)
	}
}
