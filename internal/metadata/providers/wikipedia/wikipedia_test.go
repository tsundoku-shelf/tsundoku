package wikipedia_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/wikipedia"
)

// The fixtures reproduce the structure of the Wikipedia and Wikidata answers as captured in a browser
// on 2026-12-04 (docs/metadata.md): the IDs Q43361 (the book), Q8337 (the series) and Q102438 (the
// film) are the captured ones; the texts are invented, other IDs are placeholders.

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type server struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []string
	// noDEPlot makes the German article of the book a missing page.
	missingDE bool
	// origLang is the Wikidata item of the language of the series' original (P407); default English.
	origLang string
}

func newServer(t *testing.T) *server {
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL.Path+"?"+r.URL.RawQuery)
		missing, origLang := s.missingDE, s.origLang
		if origLang == "" {
			origLang = "Q1860"
		}
		s.mu.Unlock()
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "Tsundoku/") {
			t.Errorf("User-Agent %q", ua)
		}
		q := r.URL.Query()
		send := func(name string) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(fixture(t, name))
		}
		switch {
		case r.URL.Path == "/wikidata/w/api.php":
			ids, props := q.Get("ids"), q.Get("props")
			switch {
			case q.Get("titles") != "":
				// As the real API: normalize is only allowed with exactly one title.
				if q.Has("normalize") && strings.Contains(q.Get("titles"), "|") {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"error":{"code":"params-illegal","info":"Normalize is only allowed if exactly one site and one page have been given"}}`))
					return
				}
				send("entities-search.json")
			case props == "labels":
				send("labels.json")
			case ids == "Q43361":
				send("entities-book.json")
			case ids == "Q8337":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(strings.ReplaceAll(string(fixture(t, "entities-series.json")), "QLANG", origLang)))
			case ids == "Q102438":
				send("entities-film.json")
			case ids == "Q43361|Q47209|Q102225|Q9999999":
				send("entities-parts.json")
			case ids == "Q1":
				send("error.json")
			default:
				t.Errorf("unexpected Wikidata request %s", r.URL.RawQuery)
				http.NotFound(w, r)
			}
		case r.URL.Path == "/de/w/api.php" && q.Get("list") == "search", r.URL.Path == "/en/w/api.php" && q.Get("list") == "search":
			send("search-de.json")
		case r.URL.Path == "/de/w/api.php" && q.Get("titles") == "Harry Potter und der Stein der Weisen":
			if missing {
				send("extract-missing.json")
			} else {
				send("extract-de-book.json")
			}
		case r.URL.Path == "/de/w/api.php" && q.Get("titles") == "Harry Potter":
			send("extract-de-series.json")
		case r.URL.Path == "/en/w/api.php" && q.Get("titles") == "Harry Potter":
			send("extract-en-series.json")
		case r.URL.Path == "/en/w/api.php" && q.Get("titles") == "Harry Potter and the Philosopher's Stone":
			send("extract-missing.json")
		default:
			t.Errorf("unexpected request %s?%s", r.URL.Path, r.URL.RawQuery)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *server) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.reqs)
}

func provider(s *server) *wikipedia.Provider {
	return wikipedia.New(metadatatest.Client("wikipedia"), s.URL+"/{lang}", s.URL+"/wikidata")
}

func TestInfo(t *testing.T) {
	i := wikipedia.Info()
	if !i.DefaultEnabled || i.RequiresCredentials || i.Scraper || !i.Capabilities.SeriesSearch || !i.Capabilities.BookSearch ||
		!i.Supports(metadata.MediaBook) || !i.Supports(metadata.MediaManga) || !i.Supports(metadata.MediaComic) {
		t.Fatalf("%+v", i)
	}
	if len(i.SettingFields) != 1 || i.SettingFields[0].Name != "language" || !i.SettingFields[0].Valid("") ||
		!i.SettingFields[0].Valid("de") || !i.SettingFields[0].Valid("ja") || i.SettingFields[0].Valid("xx") {
		t.Fatalf("%+v", i.SettingFields)
	}
	if i.Rate.PerSecond > 1 || i.CacheTTL.Hours() != 30*24 {
		t.Fatalf("%+v", i)
	}
}

func TestSearchBookRejectsTheFilm(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{MediaType: metadata.MediaBook, Title: "Harry Potter und der Stein der Weisen", Language: "de"})
	if err != nil {
		t.Fatal(err)
	}
	// Hits: the film (first), the book, the series. Only the book is a work.
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	c := got[0]
	if c.Provider != "wikipedia" || c.ExternalID != "Q43361" || c.Title != "Harry Potter und der Stein der Weisen" || c.Year != 1997 ||
		!slices.Equal(c.Authors, []string{"J. K. Rowling"}) || c.Series != "Harry Potter" ||
		!slices.Contains(c.AltTitles, "Harry Potter and the Philosopher's Stone") ||
		c.URL != s.URL+"/de/wiki/Harry_Potter_und_der_Stein_der_Weisen" {
		t.Fatalf("%+v", c)
	}
	if reqs := s.requests(); len(reqs) != 3 || !strings.HasPrefix(reqs[0], "/de/w/api.php?") || !strings.Contains(reqs[0], "srsearch=Harry+Potter+und+der+Stein+der+Weisen") {
		t.Fatalf("one search, one request for all hits, one for the labels: %v", reqs)
	}
}

func TestSearchSeries(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchSeries(context.Background(), metadata.Query{MediaType: metadata.MediaBook, Title: "Harry Potter", Language: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ExternalID != "Q8337" || got[0].Title != "Harry Potter" || got[0].SeriesCount != 4 || !slices.Equal(got[0].Authors, []string{"J. K. Rowling"}) {
		t.Fatalf("%+v", got)
	}
	// A manga library also takes single works, because a manga has one article, not one per volume.
	got, err = provider(s).SearchSeries(context.Background(), metadata.Query{MediaType: metadata.MediaManga, Title: "Harry Potter"})
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSearchLanguage(t *testing.T) {
	s := newServer(t)
	p := provider(s)
	_, _ = p.SearchBook(context.Background(), metadata.Query{Title: "Harry Potter", Language: "en"})
	_, _ = p.SearchBook(context.Background(), metadata.Query{Title: "Harry Potter"})
	p.Language = "en"
	_, _ = p.SearchBook(context.Background(), metadata.Query{Title: "Harry Potter", Language: "de"})
	var searches []string
	for _, r := range s.requests() {
		if strings.Contains(r, "list=search") {
			searches = append(searches, r[:strings.Index(r, "?")])
		}
	}
	// The library language, German without one, and the setting over the library language.
	if !slices.Equal(searches, []string{"/en/w/api.php", "/de/w/api.php", "/en/w/api.php"}) {
		t.Fatalf("%v", searches)
	}
}

func TestGetBookPlot(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "Q43361")
	if err != nil {
		t.Fatal(err)
	}
	want := "Der elfjährige Harry Potter lebt bei seinen Verwandten, den Dursleys, die ihn schlecht behandeln. An seinem elften Geburtstag erfährt er, dass er ein Zauberer ist und nach Hogwarts gehen soll.\n\n" +
		"In Hogwarts findet Harry Freunde und erfährt, dass etwas Wertvolles im Schloss versteckt ist. Gemeinsam mit Ron und Hermine stellt er sich dem Dieb.\n\n" +
		"Harry besiegt Quirrell und rettet den Stein der Weisen."
	if b.Summary != want || b.SummaryKind != metadata.SummaryPlot {
		t.Fatalf("summary %q (%s)", b.Summary, b.SummaryKind)
	}
	if b.ExternalID != "Q43361" || b.Title != "Harry Potter und der Stein der Weisen" || b.Year != 1997 || b.ReleaseDate != "" ||
		b.OriginalTitle != "Harry Potter and the Philosopher's Stone" || !slices.Equal(b.Genres, []string{"Fantasyliteratur"}) ||
		len(b.Authors) != 1 || b.Authors[0] != (metadata.Person{Name: "J. K. Rowling", Role: metadata.RoleAuthor}) ||
		b.SeriesName != "Harry Potter" || b.SeriesIndex == nil || *b.SeriesIndex != 1 || len(b.CoverURLs) != 0 || b.ISBN != "" {
		t.Fatalf("%+v", b)
	}
	if len(b.Links) != 2 || b.Links[0] != (metadata.Link{Name: "Wikipedia", URL: s.URL + "/de/wiki/Harry_Potter_und_der_Stein_der_Weisen"}) ||
		b.Links[1].Name != "Wikidata" || !strings.HasSuffix(b.Links[1].URL, "/wiki/Q43361") {
		t.Fatalf("%+v", b.Links)
	}
	// Plot summaries of the book go through Fields() without being cleaned as a blurb.
	if f := b.Fields(); f.SummaryKind != metadata.SummaryPlot || f.Summary != want {
		t.Fatalf("%+v", f)
	}
}

func TestGetBookWithoutAnyPlot(t *testing.T) {
	s := newServer(t)
	s.missingDE = true // neither the German nor the English article has the text
	b, err := provider(s).GetBook(context.Background(), "Q43361")
	if err != nil {
		t.Fatal(err)
	}
	if b.Summary != "" || b.Title == "" || b.Year != 1997 || len(b.Links) != 1 || b.Links[0].Name != "Wikidata" {
		t.Fatalf("%+v", b)
	}
}

func TestGetSeriesFollowsTheEnglishArticle(t *testing.T) {
	s := newServer(t)
	s.origLang = "Q188" // the fixture's German labels are those of a German original
	m, err := provider(s).GetSeries(context.Background(), "Q8337")
	if err != nil {
		t.Fatal(err)
	}
	// The German article has no plot section; the English one has, with sub-headings left out.
	wantSummary := "Harry Potter, an orphan raised by his unpleasant aunt and uncle, learns on his eleventh birthday that he is a wizard.\n\n" +
		"He attends Hogwarts School of Witchcraft and Wizardry.\n\nA monster attacks students at Hogwarts."
	if m.Summary != wantSummary || m.SummaryKind != metadata.SummaryPlot {
		t.Fatalf("%q", m.Summary)
	}
	if m.Links[0] != (metadata.Link{Name: "Wikipedia", URL: s.URL + "/en/wiki/Harry_Potter"}) {
		t.Fatalf("%+v", m.Links)
	}
	// Numbers come from the P527 statement (3) or from the part's own P179 (1, 2); the film series
	// is no part, and the total counts the accepted parts.
	var nums []float64
	for _, v := range m.Volumes {
		nums = append(nums, v.Number)
	}
	if !slices.Equal(nums, []float64{1, 2, 3}) || m.TotalVolumes != 3 {
		t.Fatalf("%+v total %d", m.Volumes, m.TotalVolumes)
	}
	if v := m.Volumes[1]; v.Title != "Harry Potter und die Kammer des Schreckens" || v.Language != "de" || v.ReleaseDate != "1998-07-02" || v.ISBN != "" || v.CoverURL != "" {
		t.Fatalf("%+v", v)
	}
	// Per-volume summaries are not fetched for the list: 1 series entity, 1 labels, 2 extracts, 1 parts.
	var extracts int
	for _, r := range s.requests() {
		if strings.Contains(r, "prop=extracts") {
			extracts++
		}
	}
	if extracts != 2 {
		t.Fatalf("%v", s.requests())
	}
}

func TestGetRejections(t *testing.T) {
	s := newServer(t)
	p := provider(s)
	for _, id := range []string{"Q102438", "x", "Q43361; DROP", ""} {
		if _, err := p.GetBook(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("GetBook(%q): %v", id, err)
		}
		if _, err := p.GetSeries(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("GetSeries(%q): %v", id, err)
		}
	}
}

func TestAPIErrorIsTemporary(t *testing.T) {
	s := newServer(t)
	_, err := provider(s).GetBook(context.Background(), "Q1")
	if err == nil || errors.Is(err, metadata.ErrNotFound) || !metadata.IsTemporary(err) || !strings.Contains(err.Error(), "ratelimited") {
		t.Fatalf("%v", err)
	}
}

func TestPlotSection(t *testing.T) {
	long := strings.Repeat("Ein Satz über Harry. ", 120) // 2520 characters
	for _, c := range []struct {
		name, lang, in, want string
	}{
		{"de handlung", "de", "Einleitung.\n\n\n== Handlung ==\nErster Absatz.\nZweiter Absatz.\n\n== Rezeption ==\nLob.", "Erster Absatz.\n\nZweiter Absatz."},
		{"de inhalt with subsections", "de", "== Inhalt ==\n=== Teil eins ===\nA.\n=== Teil zwei ===\nB.\n== Ende ==\nC.", "A.\n\nB."},
		{"de inhaltsangabe", "de", "== Inhaltsangabe ==\nText.", "Text."},
		{"de plot case", "de", "== PLOT ==\nText.", "Text."},
		{"de other languages heading ignored", "de", "== Plot summary ==\nText.", ""},
		{"en plot", "en", "== Plot ==\nText.\n== Cast ==\nNo.", "Text."},
		{"en plot summary", "en", "== Plot summary ==\nText.", "Text."},
		{"en synopsis", "en", "== Synopsis ==\nText.", "Text."},
		{"en premise", "en", "== Premise ==\nText.", "Text."},
		{"ja あらすじ", "ja", "== あらすじ ==\n少年が旅に出る。\n== 登場人物 ==\n皆。", "少年が旅に出る。"},
		{"ja ストーリー", "ja", "== ストーリー ==\n少年が旅に出る。", "少年が旅に出る。"},
		{"level 3 section ends at level 2", "en", "== Story ==\n=== Plot ===\nIn.\n== Next ==\nOut.", "In."},
		{"no plot section", "de", "Einleitung.\n\n== Geschichte ==\nText.", ""},
		{"unknown language", "xx", "== Plot ==\nText.", ""},
		{"empty section", "de", "== Handlung ==\n\n== Rezeption ==\nLob.", ""},
		{"stops before the paragraph over the limit", "de", "== Handlung ==\n" + long + "\n" + long + "\n" + "Dritter.", strings.TrimSpace(long)},
	} {
		if got := wikipedia.PlotSection(c.in, c.lang); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// A single paragraph that is too long is cut at the end of a sentence.
	huge := "== Plot ==\n" + strings.Repeat("A sentence goes here. ", 400)
	got := wikipedia.PlotSection(huge, "en")
	if n := len([]rune(got)); n > 4000 || n < 3900 || !strings.HasSuffix(got, "here.") {
		t.Fatalf("%d %q", n, got[len(got)-30:])
	}
}

func TestGetSeriesVolumesInTheSeriesLanguage(t *testing.T) {
	// English original, English series: English labels, marked as English, whatever the wiki setting says.
	s := newServer(t)
	m, err := provider(s).GetSeries(metadata.WithLanguage(context.Background(), "en"), "Q8337")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Volumes) != 3 || m.TotalVolumes != 3 || m.Volumes[1].Title != "Harry Potter and the Chamber of Secrets" {
		t.Fatalf("%+v total %d", m.Volumes, m.TotalVolumes)
	}
	for _, v := range m.Volumes {
		if v.Language != "en" {
			t.Fatalf("%+v", v)
		}
	}
}

func TestGetSeriesOfATranslationHasNoVolumes(t *testing.T) {
	// A German series of an English original: the parts are the English volumes, the German edition may
	// split them differently, so the provider delivers neither a list nor a count.
	s := newServer(t)
	m, err := provider(s).GetSeries(metadata.WithLanguage(context.Background(), "de"), "Q8337")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Volumes) != 0 || m.TotalVolumes != 0 || m.Title == "" {
		t.Fatalf("%+v total %d", m.Volumes, m.TotalVolumes)
	}
}

func TestGetSeriesGermanOriginalHasNoEnglishFallback(t *testing.T) {
	s := newServer(t)
	s.origLang = "Q188"
	m, err := provider(s).GetSeries(metadata.WithLanguage(context.Background(), "de"), "Q8337")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Volumes) != 3 || m.Volumes[0].Title != "Harry Potter und der Stein der Weisen" || m.Volumes[0].Language != "de" {
		t.Fatalf("%+v", m.Volumes)
	}
	// An English series of a German original gets nothing either (no German titles in an English list).
	m, err = provider(s).GetSeries(metadata.WithLanguage(context.Background(), "en"), "Q8337")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Volumes) != 0 || m.TotalVolumes != 0 {
		t.Fatalf("%+v", m.Volumes)
	}
}
