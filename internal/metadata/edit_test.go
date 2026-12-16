package metadata_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

func sp(s string) *string { return &s }
func ip(n int) *int       { return &n }

func series(id int64) metadata.Target { return metadata.Target{Type: metadata.TargetSeries, ID: id} }
func book(id int64) metadata.Target   { return metadata.Target{Type: metadata.TargetBook, ID: id} }

func pngBytes() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 20, 30)))
	return b.Bytes()
}

func (e *env) view(t metadata.Target) *metadata.View {
	e.t.Helper()
	v, err := e.svc.View(context.Background(), t)
	if err != nil {
		e.t.Fatal(err)
	}
	return v
}

func (e *env) refresh(t metadata.Target) {
	e.t.Helper()
	if err := e.svc.Refresh(context.Background(), t); err != nil {
		e.t.Fatal(err)
	}
	e.idle()
}

func TestEditPrecedenceOriginsAndLocks(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `UPDATE series SET publisher = 'From Files' WHERE id = 1`)
	e.enable(metadatatest.New("anilist").AddSeries(berserk()))
	e.start()
	e.refresh(series(1))

	v := e.view(series(1))
	if v.Values.Summary == "" || v.Origins[metadata.FieldSummary] != "anilist" {
		t.Fatalf("provider summary / origin: %q %q", v.Values.Summary, v.Origins[metadata.FieldSummary])
	}
	if v.Origins[metadata.FieldPublisher] != "file" || v.Origins[metadata.FieldTitle] != "file" {
		t.Errorf("values nobody wrote through a provider are from the files: %v", v.Origins)
	}

	// A full form with unchanged values and two edits: only the edits become manual.
	err := e.svc.Edit(context.Background(), series(1), metadata.Patch{
		Title: sp("Berserk"), Summary: sp("  My own summary  "), Publisher: sp("From Files"),
		Genres: &[]string{"Action", "Fantasy"}, Year: ip(1990),
		Locked: map[string]bool{"status": true, "tags": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	v = e.view(series(1))
	if v.Values.Summary != "My own summary" || v.Origins[metadata.FieldSummary] != "manual" || v.Origins[metadata.FieldYear] != "manual" {
		t.Errorf("edited fields: %q %v", v.Values.Summary, v.Origins)
	}
	if v.Origins[metadata.FieldTitle] != "file" || v.Origins[metadata.FieldGenres] != "anilist" || v.Origins[metadata.FieldPublisher] != "file" {
		t.Errorf("unchanged fields became manual: %v", v.Origins)
	}
	if !v.Locked[metadata.FieldStatus] || !v.Locked[metadata.FieldTags] || v.Locked[metadata.FieldTitle] {
		t.Errorf("locks: %v", v.Locked)
	}

	// A refresh brings nothing over what a person set, and respects the locks (even for empty fields).
	exec(t, e.db, `UPDATE series SET status = NULL WHERE id = 1`)
	e.refresh(series(1))
	v = e.view(series(1))
	if v.Values.Summary != "My own summary" || v.Values.Year != 1990 {
		t.Errorf("a refresh overwrote manual values: %q %d", v.Values.Summary, v.Values.Year)
	}
	if v.Values.Status != "" {
		t.Errorf("locked field was filled: %q", v.Values.Status)
	}
	if v.Values.OriginalTitle != "ベルセルク" {
		t.Errorf("unlocked empty field not filled: %q", v.Values.OriginalTitle)
	}

	// Unlock, and the provider may fill the field.
	if err := e.svc.Edit(context.Background(), series(1), metadata.Patch{Locked: map[string]bool{"status": false}}); err != nil {
		t.Fatal(err)
	}
	e.refresh(series(1))
	if got := e.view(series(1)).Values.Status; got != "ongoing" {
		t.Errorf("status after unlocking: %q", got)
	}

	// Reset gives the field back to the providers.
	if err := e.svc.Reset(context.Background(), series(1), metadata.FieldSummary); err != nil {
		t.Fatal(err)
	}
	e.idle()
	v = e.view(series(1))
	if v.Values.Summary != "Guts, a lone mercenary." || v.Origins[metadata.FieldSummary] != "anilist" {
		t.Errorf("after reset: %q %q", v.Values.Summary, v.Origins[metadata.FieldSummary])
	}
}

// An author that was merged or renamed is found by its old name when the metadata names it again.
func TestEditAuthorsUseAliases(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	ctx := context.Background()
	if _, err := e.db.Exec(`INSERT INTO authors (id, name) VALUES (7, 'Kentaro Miura'); INSERT INTO author_aliases (name, author_id) VALUES ('MIURA Kentaro', 7)`); err != nil {
		t.Fatal(err)
	}
	people := []metadata.Person{{Name: "miura kentaro", Role: "writer"}}
	if err := e.svc.Edit(ctx, series(1), metadata.Patch{Authors: &people}); err != nil {
		t.Fatal(err)
	}
	var n, aid int64
	e.db.QueryRow(`SELECT COUNT(*) FROM authors`).Scan(&n)
	e.db.QueryRow(`SELECT author_id FROM series_authors WHERE series_id = 1`).Scan(&aid)
	if n != 1 || aid != 7 {
		t.Errorf("authors = %d, credited = %d", n, aid)
	}
}

func TestEditClearAndAuthors(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	ctx := context.Background()
	people := []metadata.Person{{Name: " Kentaro Miura ", Role: "Writer"}, {Name: "Kentaro Miura", Role: "writer"}, {Name: "Studio Gaga", Role: "artist"}, {Name: " "}}
	if err := e.svc.Edit(ctx, series(1), metadata.Patch{Authors: &people, Genres: &[]string{"Action", "action", ""}}); err != nil {
		t.Fatal(err)
	}
	v := e.view(series(1))
	if len(v.Values.Authors) != 2 || v.Values.Authors[0].Name != "Kentaro Miura" || v.Values.Authors[0].Role != "writer" || len(v.Values.Genres) != 1 {
		t.Fatalf("authors / genres: %+v %v", v.Values.Authors, v.Values.Genres)
	}
	if got := e.str(`SELECT a.name FROM series s JOIN authors a ON a.id = s.author_id`); got != "Kentaro Miura" {
		t.Errorf("series author %q", got)
	}
	none := []metadata.Person{}
	if err := e.svc.Edit(ctx, series(1), metadata.Patch{Authors: &none, Summary: sp("")}); err != nil {
		t.Fatal(err)
	}
	if v = e.view(series(1)); len(v.Values.Authors) != 0 {
		t.Errorf("authors not cleared: %+v", v.Values.Authors)
	}
}

func TestEditValidation(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `INSERT INTO books (id, library_id, series_id, path, format, title, size_bytes) VALUES (1, 1, 1, '/m/b.cbz', 'cbz', 'Berserk v01', 1)`)
	ctx := context.Background()
	for name, c := range map[string]struct {
		t     metadata.Target
		p     metadata.Patch
		field string
	}{
		"empty title":        {series(1), metadata.Patch{Title: sp("  ")}, "title"},
		"year":               {series(1), metadata.Patch{Year: ip(12)}, "year"},
		"status":             {series(1), metadata.Patch{Status: sp("finished")}, "status"},
		"language":           {series(1), metadata.Patch{Language: sp("English")}, "language"},
		"direction":          {series(1), metadata.Patch{ReadingDirection: sp("up")}, "reading_direction"},
		"role":               {series(1), metadata.Patch{Authors: &[]metadata.Person{{Name: "X", Role: "boss"}}}, "authors"},
		"book only field":    {series(1), metadata.Patch{ISBN: sp("9780306406157")}, "isbn"},
		"series only field":  {book(1), metadata.Patch{Status: sp("ended")}, "status"},
		"lock unknown field": {series(1), metadata.Patch{Locked: map[string]bool{"colour": true}}, "locked"},
		"isbn":               {book(1), metadata.Patch{ISBN: sp("12345")}, "isbn"},
		"date":               {book(1), metadata.Patch{ReleaseDate: sp("17.05.2019")}, "release_date"},
		"summary too long":   {book(1), metadata.Patch{Summary: sp(string(make([]rune, 20001)))}, "summary"},
	} {
		// Reset what make([]rune) made: the zero rune is valid UTF-8 but never mind, only the length counts.
		err := e.svc.Edit(ctx, c.t, c.p)
		var inv *metadata.InvalidError
		if !errors.As(err, &inv) || inv.Field != c.field {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := e.svc.Edit(ctx, series(99), metadata.Patch{Title: sp("x")}); !errors.Is(err, metadata.ErrTargetGone) {
		t.Errorf("missing series: %v", err)
	}
	// Valid book edit: ISBN is normalized, the number can be cleared.
	if err := e.svc.Edit(ctx, book(1), metadata.Patch{ISBN: sp("978-0-306-40615-7"), ReleaseDate: sp("2019-05"), PageCount: ip(200),
		Number: metadata.OptFloat{Set: true, Value: new(float64)}}); err != nil {
		t.Fatal(err)
	}
	v := e.view(book(1))
	if v.Values.ISBN != "9780306406157" || v.Values.ReleaseDate != "2019-05" || v.Values.PageCount != 200 || v.Values.Number == nil {
		t.Errorf("book: %+v", v.Values)
	}
	if err := e.svc.Edit(ctx, book(1), metadata.Patch{Number: metadata.OptFloat{Set: true}}); err != nil {
		t.Fatal(err)
	}
	if e.view(book(1)).Values.Number != nil {
		t.Error("number not cleared")
	}
	if v.Origins[metadata.FieldISBN] != "manual" {
		t.Errorf("origins: %v", v.Origins)
	}
}

func TestResetTitleAndNFOOrigin(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Typo", 1)
	exec(t, e.db, `UPDATE series SET folder = '/m/Berserk' WHERE id = 1`)
	exec(t, e.db, `INSERT INTO books (id, library_id, series_id, path, format, title, size_bytes) VALUES (1, 1, 1, '/m/Berserk/Berserk v01.cbz', 'cbz', 'Typo', 1)`)
	exec(t, e.db, `INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES ('series', 1, 'summary', '', 'nfo')`)
	exec(t, e.db, `UPDATE series SET summary = 'from the nfo' WHERE id = 1`)
	if got := e.view(series(1)).Origins[metadata.FieldSummary]; got != "nfo" {
		t.Errorf("nfo origin: %q", got)
	}
	ctx := context.Background()
	if err := e.svc.Reset(ctx, series(1), metadata.FieldTitle); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Reset(ctx, book(1), metadata.FieldTitle); err != nil {
		t.Fatal(err)
	}
	if got := e.view(series(1)).Values.Title; got != "Berserk" {
		t.Errorf("series title after reset: %q", got)
	}
	if got := e.view(book(1)).Values.Title; got != "Berserk v01" {
		t.Errorf("book title after reset: %q", got)
	}
	// A provider may replace the reset title now.
	e.enable(metadatatest.New("anilist").AddSeries(berserk()))
	e.start()
	e.refresh(series(1))
	v := e.view(series(1))
	if v.Values.Title != "Berserk (AniList)" || v.Origins[metadata.FieldTitle] != "anilist" {
		t.Errorf("title after refresh: %q %v", v.Values.Title, v.Origins)
	}
	if v.Values.Summary != "from the nfo" {
		t.Errorf("a value from the NFO was overwritten: %q", v.Values.Summary)
	}
	if err := e.svc.Reset(ctx, series(1), "colour"); err == nil {
		t.Error("unknown field accepted")
	}
}

func TestManualCover(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `INSERT INTO books (id, library_id, series_id, path, format, title, size_bytes) VALUES (1, 1, 1, '/m/b.cbz', 'cbz', 'Berserk v01', 1)`)
	var hits atomic.Int32
	img := pngBytes()
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/notimage" {
			w.Write([]byte("<html>"))
			return
		}
		w.Write(img)
	}))
	defer cdn.Close()
	m := berserk()
	m.CoverURLs = []string{cdn.URL + "/provider.png"}
	e.enable(metadatatest.New("anilist").AddSeries(m))
	ctx := context.Background()

	if err := e.svc.SetCoverImage(ctx, series(1), []byte("not an image")); err == nil {
		t.Error("garbage accepted as cover")
	}
	if err := e.svc.SetCoverImage(ctx, series(1), img); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(library.SeriesCoverPath(e.dir, 1)); err != nil {
		t.Fatalf("cover not stored: %v", err)
	}
	if got := e.view(series(1)).Origins[metadata.FieldCover]; got != "manual" {
		t.Errorf("cover origin %q", got)
	}
	e.start()
	e.refresh(series(1))
	if hits.Load() != 0 {
		t.Errorf("the provider cover was downloaded over a manual one")
	}

	// A cover from a candidate: refused for private hosts, taken from a public one (here: allowed for the test).
	if err := e.svc.SetCoverURL(ctx, book(1), "anilist", cdn.URL+"/c.png"); err == nil {
		t.Error("private address accepted")
	}
	e.svc.AllowPrivateHosts = true
	if err := e.svc.SetCoverURL(ctx, book(1), "anilist", "file:///etc/passwd"); err == nil {
		t.Error("file URL accepted")
	}
	if err := e.svc.SetCoverURL(ctx, book(1), "nope", cdn.URL+"/c.png"); err == nil {
		t.Error("unknown provider accepted")
	}
	if err := e.svc.SetCoverURL(ctx, book(1), "anilist", cdn.URL+"/notimage"); err == nil {
		t.Error("HTML accepted as cover")
	}
	if err := e.svc.SetCoverURL(ctx, book(1), "anilist", cdn.URL+"/c.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(library.BookCoverPath(e.dir, 1)); err != nil {
		t.Errorf("book cover not stored: %v", err)
	}
	if v := e.view(book(1)); v.Origins[metadata.FieldCover] != "manual" {
		t.Errorf("book cover origin: %v", v.Origins)
	}

	// Reset removes it (a series counts as having a cover while one of its volumes has one).
	hits.Store(0)
	if err := e.svc.Reset(ctx, book(1), metadata.FieldCover); err != nil {
		t.Fatal(err)
	}
	e.idle() // the refresh of the volume must be done before the next write
	if err := e.svc.Reset(ctx, series(1), metadata.FieldCover); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if _, err := os.Stat(library.SeriesCoverPath(e.dir, 1)); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	// The refresh after the reset fetched the provider's cover.
	if hits.Load() == 0 {
		t.Error("provider cover not fetched after the reset")
	}
	if got := e.view(series(1)).Origins[metadata.FieldCover]; got != "anilist" {
		t.Errorf("cover origin after reset: %q", got)
	}
}

func TestManualSearch(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `INSERT INTO books (id, library_id, series_id, path, format, title, size_bytes) VALUES (1, 1, 1, '/m/b.cbz', 'cbz', 'Berserk v01', 1)`)
	long := berserk()
	long.Summary = string(bytes.Repeat([]byte("word "), 200))
	p := metadatatest.New("anilist").AddSeries(long)
	other := berserk()
	other.ExternalID, other.Title = "2", "Berserk Gaiden"
	p.AddSeries(other)
	p.SearchSeriesFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		return []metadata.Candidate{
			{ExternalID: "2", Title: "Berserk Gaiden", Summary: long.Summary},
			{ExternalID: "30002", Title: q.Title, Year: 1989},
		}, nil
	}
	e.enable(p)
	ctx := context.Background()

	got, err := e.svc.Search(ctx, series(1), "anilist", "Berserk")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ExternalID != "30002" || got[0].Score <= got[1].Score || got[0].Provider != "anilist" {
		t.Fatalf("candidates: %+v", got)
	}
	if n := len([]rune(got[1].Summary)); n > 305 {
		t.Errorf("summary not shortened: %d", n)
	}
	// Without text the query of the matcher is used.
	if got, err = e.svc.Search(ctx, series(1), "anilist", ""); err != nil || got[0].Title != "Berserk" {
		t.Errorf("default query: %+v %v", got, err)
	}
	for _, prov := range []string{"nope", "fake-off"} {
		var inv *metadata.InvalidError
		if _, err := e.svc.Search(ctx, series(1), prov, "x"); !errors.As(err, &inv) {
			t.Errorf("provider %q: %v", prov, err)
		}
	}
	p.SetErr(errors.New("boom"))
	var se *metadata.SearchError
	if _, err := e.svc.Search(ctx, series(1), "anilist", "x"); !errors.As(err, &se) {
		t.Errorf("provider failure: %v", err)
	}
}

func TestCandidateDetailsSeries(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	sm := berserk()
	sm.ExternalID, sm.Status, sm.TotalVolumes = "9", metadata.StatusEnded, 0
	sm.Volumes = []metadata.VolumeMetadata{
		{Number: 2, Title: "Zwei", ReleaseDate: "2001-05-01"}, {Number: 1, Title: "Eins", ReleaseDate: "2000"},
		{Number: 12, Title: "Zwölf"}, {Number: 12.5},
	}
	p := metadatatest.New("anilist").AddSeries(sm)
	e.enable(p)
	ctx := context.Background()

	c, err := e.svc.CandidateDetails(ctx, series(1), "anilist", "9")
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != metadata.StatusEnded || c.SeriesCount != 12 || len(c.Volumes) != 4 {
		t.Fatalf("%+v", c)
	}
	if v := c.Volumes[0]; v.Number != 1 || v.Title != "Eins" || v.Year != 2000 {
		t.Errorf("volumes not sorted or incomplete: %+v", c.Volumes)
	}
	// The total the provider states wins over the numbers.
	sm.TotalVolumes = 41
	p.AddSeries(sm)
	if c, err = e.svc.CandidateDetails(ctx, series(1), "anilist", "9"); err != nil || c.SeriesCount != 41 {
		t.Errorf("total: %+v %v", c, err)
	}
	// Without numbers the list length counts.
	sm.TotalVolumes, sm.Volumes = 0, []metadata.VolumeMetadata{{Title: "A"}, {Title: "B"}}
	p.AddSeries(sm)
	if c, err = e.svc.CandidateDetails(ctx, series(1), "anilist", "9"); err != nil || c.SeriesCount != 2 {
		t.Errorf("count: %+v %v", c, err)
	}
}
