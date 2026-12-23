package requests

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

var scoreNow = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

func seeders(n int) *int     { return &n }
func vol(n float64) *float64 { return &n }

func torrent(title string, size int64, s int) Release {
	return Release{GUID: title, Title: title, Protocol: "torrent", Size: size, Seeders: seeders(s)}
}

func TestScoreReleaseRejects(t *testing.T) {
	book := Wanted{MediaType: metadata.MediaBook, Title: "Dune", Author: "Frank Herbert"}
	manga := Wanted{MediaType: metadata.MediaManga, Title: "Berserk", Volume: vol(3)}
	cases := []struct {
		name string
		w    Wanted
		r    Release
		want string
	}{
		{"unrelated", book, torrent("Neuromancer - William Gibson.epub", 1<<20, 10), "the title does not match"},
		{"no seeders", book, torrent("Dune - Frank Herbert.epub", 1<<20, 0), "no seeders"},
		{"audiobook", book, torrent("Dune - Frank Herbert (Audiobook) mp3", 1<<20, 10), "audiobook"},
		{"too small", book, torrent("Dune - Frank Herbert.epub", 100, 10), "too small"},
		{"too large", book, torrent("Dune - Frank Herbert.epub", 5<<30, 10), "too large"},
		{"another volume", manga, torrent("Berserk v04 CBZ", 80<<20, 5), "another volume"},
		{"out of range", manga, torrent("Berserk v04-09 CBZ", 800<<20, 5), "another volume"},
		{"unknown format", book, torrent("Dune - Frank Herbert.lit", 1<<20, 5), ""},
		{"unknown protocol", book, Release{Title: "Dune - Frank Herbert.epub", Protocol: "ftp"}, "unknown protocol"},
		{"author missing for short title", Wanted{MediaType: metadata.MediaBook, Title: "Dune", Author: "Frank Herbert"}, torrent("Dune.epub", 1<<20, 5), "the author does not match"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ScoreRelease(c.w, c.r, scoreNow)
			if got.Rejected != c.want {
				t.Fatalf("rejected = %q, want %q (%+v)", got.Rejected, c.want, got)
			}
		})
	}
}

func TestScoreReleaseOrdering(t *testing.T) {
	book := Wanted{MediaType: metadata.MediaBook, Title: "Dune", Author: "Frank Herbert", Language: "de"}
	manga := Wanted{MediaType: metadata.MediaManga, Title: "Berserk", Volume: vol(3), Language: "en"}
	// Each case: the better release first.
	cases := []struct {
		name         string
		w            Wanted
		better, less Release
	}{
		{"epub over azw3", book, torrent("Dune - Frank Herbert [GER] epub", 2<<20, 10), torrent("Dune - Frank Herbert [GER] azw3", 2<<20, 10)},
		{"azw3 over mobi", book, torrent("Dune - Frank Herbert German azw3", 2<<20, 10), torrent("Dune - Frank Herbert German mobi", 2<<20, 10)},
		{"mobi over pdf", book, torrent("Dune - Frank Herbert German mobi", 2<<20, 10), torrent("Dune - Frank Herbert German pdf", 2<<20, 10)},
		{"german over english", book, torrent("Dune - Frank Herbert Deutsch epub", 2<<20, 10), torrent("Dune - Frank Herbert English epub", 2<<20, 10)},
		{"german over untagged", book, torrent("Dune - Frank Herbert DE epub", 2<<20, 10), torrent("Dune - Frank Herbert epub", 2<<20, 10)},
		{"untagged over english", book, torrent("Dune - Frank Herbert epub", 2<<20, 10), torrent("Dune - Frank Herbert EN epub", 2<<20, 10)},
		{"more seeders", book, torrent("Dune - Frank Herbert German epub", 2<<20, 80), torrent("Dune - Frank Herbert German epub", 2<<20, 2)},
		{"author present", book, torrent("Dune - Frank Herbert German epub", 2<<20, 10), torrent("Dune - Frank German epub", 2<<20, 10)},
		{"fewer extra words", book, torrent("Dune - Frank Herbert German epub", 2<<20, 10), torrent("Dune Frank Herbert German epub extended annotated 2nd special", 2<<20, 10)},
		{"cbz over cbr", manga, torrent("Berserk v03 cbz", 80<<20, 5), torrent("Berserk v03 cbr", 80<<20, 5)},
		{"cbr over cb7", manga, torrent("Berserk v03 cbr", 80<<20, 5), torrent("Berserk v03 cb7", 80<<20, 5)},
		{"cb7 over pdf", manga, torrent("Berserk v03 cb7", 80<<20, 5), torrent("Berserk v03 pdf", 80<<20, 5)},
		{"pdf over epub", manga, torrent("Berserk v03 pdf", 80<<20, 5), torrent("Berserk v03 epub", 80<<20, 5)},
		{"exact volume over pack", manga, torrent("Berserk Vol. 03 cbz", 80<<20, 5), torrent("Berserk v01-12 cbz", 2<<30, 5)},
		{"volume 3.0 notation", manga, torrent("Berserk #03 cbz", 80<<20, 5), torrent("Berserk cbz", 80<<20, 5)},
		{"fresh usenet", book, Release{Title: "Dune - Frank Herbert DE epub", Protocol: "usenet", Size: 2 << 20, PublishDate: scoreNow.AddDate(0, 0, -3)},
			Release{Title: "Dune - Frank Herbert DE epub", Protocol: "usenet", Size: 2 << 20, PublishDate: scoreNow.AddDate(-6, 0, 0)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, b := ScoreRelease(c.w, c.better, scoreNow), ScoreRelease(c.w, c.less, scoreNow)
			if a.Rejected != "" || b.Rejected != "" {
				t.Fatalf("rejected: %+v / %+v", a, b)
			}
			if a.Total <= b.Total {
				t.Fatalf("%v should score above %v\n%+v\n%+v", c.better.Title, c.less.Title, a, b)
			}
		})
	}
}

func TestScoreDetection(t *testing.T) {
	book := Wanted{MediaType: metadata.MediaBook, Title: "Dune"}
	cases := []struct{ title, format, lang string }{
		{"Dune.EPUB", "epub", ""},
		{"Dune [German] [EPUB+MOBI]", "epub", "de"},
		{"Dune (Deutsch) azw3", "azw3", "de"},
		{"Dune GER epub", "epub", "de"},
		{"Dune DE epub", "epub", "de"},
		{"Dune - english - mobi", "mobi", "en"},
		{"Dune EN pdf", "pdf", "en"},
		{"Dune MULTi epub", "epub", "multi"},
		{"Dune German English epub", "epub", "multi"},
		{"Dune de la Terre pdf", "pdf", ""}, // lower-case "de" is a word, not a tag
		{"Dune it epub", "epub", ""},
	}
	for _, c := range cases {
		got := ScoreRelease(book, torrent(c.title, 1<<20, 3), scoreNow)
		if got.Rejected != "" && got.Rejected != "too small" {
			// "Dune de la Terre" has extra words only; never rejected for them
			t.Errorf("%s: rejected %q", c.title, got.Rejected)
		}
		if got.Format != c.format || got.Language != c.lang {
			t.Errorf("%s: format %q language %q, want %q %q", c.title, got.Format, got.Language, c.format, c.lang)
		}
	}
}

func TestLanguageCode(t *testing.T) {
	for in, want := range map[string]string{"de": "de", "DE": "de", "de-DE": "de", "German": "de", "Deutsch": "de", "deu": "de", "en_US": "en",
		"English": "en", "": "", "klingon": ""} {
		if got := LanguageCode(in); got != want {
			t.Errorf("LanguageCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDetectVolumes(t *testing.T) {
	cases := []struct {
		title    string
		has      float64
		wantHas  bool
		pack, an bool
	}{
		{"Berserk v03", 3, true, false, true},
		{"Berserk Vol. 03", 3, true, false, true},
		{"Berserk Volume 3", 3, true, false, true},
		{"Berserk Band 3", 3, true, false, true},
		{"Berserk #3", 3, true, false, true},
		{"Berserk v01-12", 7, true, true, true},
		{"Berserk Vol 1-12", 13, false, true, true},
		{"Berserk 1999-2004", 3, false, false, false},
		{"Berserk Complete", 3, false, true, true},
		{"Berserk", 3, false, false, false},
		{"Berserk v3.5", 3.5, true, false, true},
	}
	for _, c := range cases {
		v := detectVolumes(c.title)
		if v.contains(c.has) != c.wantHas || v.pack() != c.pack || v.any() != c.an {
			t.Errorf("%s: %+v contains(%v)=%v pack=%v any=%v", c.title, v, c.has, v.contains(c.has), v.pack(), v.any())
		}
	}
}

func TestRankRecommends(t *testing.T) {
	w := Wanted{MediaType: metadata.MediaBook, Title: "Dune", Author: "Frank Herbert", Language: "en"}
	rs := []Release{
		torrent("Dune - Frank Herbert pdf", 5<<20, 3),
		torrent("Something else entirely", 1<<20, 50),
		torrent("Dune - Frank Herbert epub", 1<<20, 40),
		torrent("Dune - Frank Herbert mobi", 1<<20, 0),
	}
	got := Rank(w, rs, scoreNow)
	if got[0].Release.Title != "Dune - Frank Herbert epub" || !got[0].Recommended {
		t.Fatalf("first: %+v", got[0])
	}
	if got[1].Release.Title != "Dune - Frank Herbert pdf" || got[1].Recommended {
		t.Fatalf("second: %+v", got[1])
	}
	for _, s := range got[2:] {
		if s.Score.Rejected == "" {
			t.Fatalf("rejected must come last: %+v", got)
		}
	}
	// Nothing good enough is not recommended.
	weak := Rank(w, []Release{{Title: "Dune", Protocol: "torrent", Seeders: seeders(1)}}, scoreNow)
	if len(weak) != 1 || weak[0].Recommended || weak[0].Score.Rejected != "the author does not match" {
		t.Fatalf("weak: %+v", weak)
	}
	if len(Rank(w, nil, scoreNow)) != 0 {
		t.Fatal("empty")
	}
}

// A release in another language than the one asked for is never grabbed on its own, however good
// it is otherwise.
func TestWrongLanguageIsNeverAutomatic(t *testing.T) {
	w := Wanted{MediaType: metadata.MediaBook, Title: "Dune", Author: "Frank Herbert", Language: "de"}
	r := torrent("Dune - Frank Herbert [EN] epub", 2<<20, 5000)
	got := ScoreRelease(w, r, scoreNow)
	if got.Rejected != "" || got.Total >= MinScore {
		t.Fatalf("%+v", got)
	}
	if rs := Rank(w, []Release{r}, scoreNow); rs[0].Recommended {
		t.Fatal("recommended")
	}
}

func TestPreferredProtocol(t *testing.T) {
	old := scoreNow.AddDate(-6, 0, 0) // the weakest age points a usenet release gets
	nzb := func(title string, published time.Time) Release {
		return Release{Title: title, Protocol: "usenet", Size: 2 << 20, PublishDate: published}
	}
	base := Wanted{MediaType: metadata.MediaBook, Title: "Dune", Author: "Frank Herbert", Language: "de"}
	score := func(prefer string, r Release) float64 {
		w := base
		w.Prefer = prefer
		sc := ScoreRelease(w, r, scoreNow)
		if sc.Rejected != "" {
			t.Fatalf("rejected: %+v", sc)
		}
		return sc.Total
	}
	same := "Dune - Frank Herbert DE epub"
	// Usenet wins over a well seeded torrent of the same format and language, even when it is old.
	if u, tr := score(PreferUsenet, nzb(same, old)), score(PreferUsenet, torrent(same, 2<<20, 5000)); u <= tr {
		t.Errorf("usenet %v should beat torrent %v", u, tr)
	}
	// Without a preference the torrent wins here.
	if u, tr := score(PreferNone, nzb(same, old)), score(PreferNone, torrent(same, 2<<20, 5000)); u >= tr {
		t.Errorf("without preference torrent %v should beat old usenet %v", tr, u)
	}
	// Torrent preferred: the torrent wins over fresh usenet.
	if u, tr := score(PreferTorrent, nzb(same, scoreNow.AddDate(0, 0, -1))), score(PreferTorrent, torrent(same, 2<<20, 5)); tr <= u {
		t.Errorf("torrent %v should beat usenet %v", tr, u)
	}
	// A better format still wins over the preferred protocol.
	if u, tr := score(PreferUsenet, nzb("Dune - Frank Herbert DE azw3", scoreNow.AddDate(0, 0, -1))), score(PreferUsenet, torrent(same, 2<<20, 5)); tr <= u {
		t.Errorf("torrent epub %v should beat usenet azw3 %v", tr, u)
	}
	// The right language still wins.
	if u, tr := score(PreferUsenet, nzb("Dune - Frank Herbert EN epub", scoreNow.AddDate(0, 0, -1))), score(PreferUsenet, torrent(same, 2<<20, 5)); tr <= u {
		t.Errorf("german torrent %v should beat english usenet %v", tr, u)
	}
}

// The real case: volume 21 is asked for, the indexer only has up to 20.
func TestOnlyTheRequestedVolumeIsGrabbed(t *testing.T) {
	const size = 62<<20 + 400<<10
	w := Wanted{MediaType: metadata.MediaManga, Title: "Fate-stay night", Series: "Fate-stay night", Volume: vol(21), Language: "de", Prefer: PreferUsenet}
	release := func(title string) Release {
		return Release{Title: title, Protocol: "usenet", Size: size, PublishDate: scoreNow.AddDate(-5, 0, 0)}
	}
	wrong := []Release{
		release("Fate Stay night 20 (GER)(Tokyopop)(FG-Manga)"),
		release("Fate Stay night 19 (GER)(Tokyopop)(FG-Manga)"),
		release("Fate stay night - Einzelband 14 (GER)(Tokyopop)(FG-Manga)"),
	}
	for _, s := range Rank(w, wrong, scoreNow) {
		if s.Score.Rejected != "another volume" || s.Recommended {
			t.Errorf("%s: %+v", s.Release.Title, s)
		}
	}
	right := release("Fate Stay night 21 (GER)(Tokyopop)(FG-Manga)")
	got := Rank(w, append(wrong, right), scoreNow)
	if got[0].Release.Title != right.Title || !got[0].Recommended || !got[0].Score.AutoOK() {
		t.Fatalf("%+v", got[0])
	}
}

func TestSeriesVolumeMatching(t *testing.T) {
	manga := func(title, series string, n float64) Wanted {
		return Wanted{MediaType: metadata.MediaManga, Title: title, Series: series, Volume: vol(n)}
	}
	fsn := manga("Fate-stay night", "Fate-stay night", 21)
	const other, noNumber = "another volume", "no volume number"
	cases := []struct {
		w       Wanted
		release string
		why     string  // Rejected or NotAuto; empty if the worker may grab it
		points  float64 // of the volume part
	}{
		// Markers.
		{fsn, "Fate Stay night v21", "", wVolExact},
		{fsn, "Fate Stay night Vol.21", "", wVolExact},
		{fsn, "Fate_Stay_night_Band_21", "", wVolExact},
		{fsn, "Fate.Stay.night.Einzelband.21", "", wVolExact},
		{fsn, "Fate Stay night Sammelband 20", other, 0},
		{fsn, "Fate Stay night Heft 21", "", wVolExact},
		{fsn, "Fate Stay night Ausgabe 20", other, 0},
		{fsn, "Fate Stay night Nr. 21", "", wVolExact},
		{fsn, "Fate Stay night Teil 20", other, 0},
		{fsn, "Fate Stay night Buch 20", other, 0},
		{fsn, "Fate Stay night Folge 21", "", wVolExact},
		{fsn, "Fate Stay night Part 20", other, 0},
		{fsn, "Fate Stay night #21", "", wVolExact},
		{fsn, "Fate Stay night 14 Vol. 21", "", wVolExact}, // a marked number wins
		{fsn, "Fate Stay night 21 Band 20", other, 0},
		{fsn, "Fate Stay night Band 21 von 25", "", wVolExact},
		// Bare numbers.
		{fsn, "Fate Stay night - 21", "", wVolExact},
		{fsn, "Fate Stay night 021 (Digital)", "", wVolExact},
		{fsn, "Fate Stay night (GER) 20", other, 0},
		{fsn, "Fate Stay night (21)", "", wVolExact},
		{fsn, "Fate Stay night (GER) (20)", other, 0},
		{fsn, "Fate Stay night 20 (21)", other, 0},
		{fsn, "Fate Stay night 21 (2015) 2nd 1200px x264 [01/25]", "", wVolExact},
		// Numbers that are no volume.
		{fsn, "Fate Stay night (GER)(2019)", noNumber, wVolMissing},
		{fsn, "Fate Stay night 2019", noNumber, wVolMissing},
		{fsn, "Fate Stay night GER 21.12.2019", noNumber, wVolMissing},
		{fsn, "Fate Stay night [01/25]", noNumber, wVolMissing},
		{fsn, "Fate Stay night (3/21)", noNumber, wVolMissing},
		{fsn, "Fate Stay night 1 of 21", noNumber, wVolMissing},
		{fsn, "Fate Stay night 21. Auflage", noNumber, wVolMissing},
		{fsn, "Fate Stay night GER 21 MB", noNumber, wVolMissing},
		{fsn, "Fate Stay night Ch. 21", noNumber, wVolMissing},
		{fsn, "Fate Stay night Chapter 21", noNumber, wVolMissing},
		{fsn, "Fate Stay night Kapitel 21", noNumber, wVolMissing},
		{fsn, "Fate Stay night c021", noNumber, wVolMissing},
		{fsn, "Fate Stay night", noNumber, wVolMissing},
		// Several numbers, none directly after the title.
		{fsn, "Fate Stay night GER 20 - FG 21", noNumber, wVolMissing},
		{fsn, "Fate Stay night GER 19 FG 20", other, 0},
		// Ranges, fractions, complete.
		{fsn, "Fate Stay night 01-21", "", wVolInPack},
		{fsn, "Fate Stay night v01-25", "", wVolInPack},
		{fsn, "Fate Stay night 01-20", other, 0},
		{fsn, "Fate Stay night Band 1-20", other, 0},
		{fsn, "Fate Stay night 21.5", other, 0},
		{fsn, "Fate Stay night Vol. 21.1", other, 0},
		{manga("Berserk", "Berserk", 4.1), "Berserk v4.1", "", wVolExact},
		{manga("Berserk", "Berserk", 4.5), "Berserk 4.5", "", wVolExact},
		{manga("Berserk", "Berserk", 4.5), "Berserk v4.5", "", wVolExact},
		{manga("Berserk", "Berserk", 4.5), "Berserk 4", other, 0},
		{manga("Berserk", "Berserk", 4.5), "Berserk v01-12", other, 0},
		{fsn, "Fate Stay night Complete", noNumber, wVolInPack},
		{fsn, "Fate Stay night Gesamtausgabe", noNumber, wVolInPack},
		// Digits in the title.
		{manga("7 Seeds", "7 Seeds", 7), "7 Seeds", noNumber, wVolMissing},
		{manga("7 Seeds", "7 Seeds", 7), "7 Seeds 7", "", wVolExact},
		{manga("7 Seeds", "7 Seeds", 7), "7.Seeds.Vol.7", "", wVolExact},
		{manga("Area 51", "Area 51", 51), "Area 51", noNumber, wVolMissing},
		{manga("Area 51", "Area 51", 51), "Area 51 03", other, 0},
		{manga("20th Century Boys", "20th Century Boys", 2), "20th Century Boys 02", "", wVolExact},
		{manga("Gantz 2", "Gantz 2", 3), "Gantz 2", noNumber, wVolMissing},
		{manga("Gantz 2", "Gantz 2", 3), "Gantz 2 03", "", wVolExact},
		{manga("Pokémon", "Pokémon", 3), "POKEMON - 03", "", wVolExact},
		// The number is part of the request's title.
		{manga("Fate-stay night 21", "Fate-stay night", 21), "Fate Stay night 21 (GER)", "", wVolExact},
		{manga("Fate-stay night 21", "", 21), "Fate Stay night 21 (GER)", "", wVolExact},
		{manga("Fate-stay night 21", "", 21), "Fate Stay night 021", "", wVolExact},
		{manga("Fate-stay night Band 21", "Fate-stay night", 21), "Fate Stay night Band 21", "", wVolExact},
		{manga("Band 21", "Berserk", 21), "Berserk Band 21", "", wVolExact},
		// The volume's own title may stand in for the number.
		{manga("Berserk: The Golden Age", "Berserk", 3), "Berserk - The Golden Age", "", wVolMissing},
		{manga("Berserk: The Golden Age", "Berserk", 3), "Berserk - The Golden Age 04", other, 0},
		{manga("Berserk: The Golden Age", "Berserk", 3), "Berserk Golden The Age", noNumber, wVolMissing},
		{manga("Berserk: The Golden Age", "", 3), "Berserk - The Golden Age", noNumber, wVolMissing},
		{manga("Attack on Titan Vol. 3", "Attack on Titan", 3), "Attack on Titan Vol", noNumber, wVolMissing},
		// Comics.
		{Wanted{MediaType: metadata.MediaComic, Title: "Saga", Series: "Saga", Volume: vol(21)}, "Saga 021 (2015) (Digital)", "", wVolExact},
		{Wanted{MediaType: metadata.MediaComic, Title: "Saga", Series: "Saga", Volume: vol(22)}, "Saga 021 (2015) (Digital)", other, 0},
	}
	for _, c := range cases {
		t.Run(c.w.Title+"/"+c.release, func(t *testing.T) {
			sc := ScoreRelease(c.w, nzb(c.release+" cbz", 80<<20), scoreNow)
			why := sc.Rejected
			if why == "" {
				why = sc.NotAuto
			}
			if why != c.why || sc.AutoOK() != (c.why == "") {
				t.Fatalf("reason %q, want %q: %+v", why, c.why, sc)
			}
			points := 0.0
			for _, p := range sc.Parts {
				if strings.HasPrefix(p.Name, "volume") {
					points = p.Points
				}
			}
			if sc.Rejected == "" && points != c.points {
				t.Fatalf("volume points %v, want %v: %+v", points, c.points, sc)
			}
		})
	}
}

// A pack is a last resort: any single volume of a wanted format ranks above it, but alone it is grabbed.
func TestPackIsTheLastResort(t *testing.T) {
	w := Wanted{MediaType: metadata.MediaManga, Title: "Berserk", Series: "Berserk", Volume: vol(3), Prefer: PreferUsenet}
	pack := torrent("Berserk v01-41 (Digital) CBZ", 4<<30, 5000)
	for _, single := range []Release{
		torrent("Berserk v03 (Digital) CBZ", 80<<20, 1),
		torrent("Berserk v03 (Digital) EPUB", 80<<20, 1),
		nzb("Berserk v03 (Digital) PDF", 80<<20),
	} {
		got := Rank(w, []Release{pack, single}, scoreNow)
		if got[0].Release.Title != single.Title || !got[0].Recommended || got[0].Score.Pack || !got[1].Score.Pack {
			t.Errorf("%s: %+v", single.Title, got)
		}
	}
	if got := Rank(w, []Release{pack}, scoreNow); !got[0].Recommended || !got[0].Score.Pack || !got[0].Score.AutoOK() {
		t.Errorf("pack alone: %+v", got)
	}
	// Even a single volume that scores below the pack is taken before it.
	weak := torrent("Berserk v03 Kentaro Miura Dark Horse Extra Bonus Scans Fixed New EPUB", 80<<20, 1)
	got := Rank(w, []Release{torrent("Berserk v01-41 [EN] CBZ", 4<<30, 5000), weak}, scoreNow)
	if got[0].Recommended || !got[1].Recommended || got[1].Release.Title != weak.Title {
		t.Errorf("weak single: %+v", got)
	}
}

func TestCollectedEditions(t *testing.T) {
	manga := func(title string, n *float64) Wanted {
		return Wanted{MediaType: metadata.MediaManga, Title: title, Series: title, Volume: n}
	}
	comic := Wanted{MediaType: metadata.MediaComic, Title: "Saga", Series: "Saga", Volume: vol(1)}
	comic2 := Wanted{MediaType: metadata.MediaComic, Title: "Saga", Series: "Saga"}
	book := func(title, author string) Wanted { return bookWanted(title, "", author, nil) }
	hp := book("Harry Potter", "J.K. Rowling")
	song := book("Das Lied von Eis und Feuer", "George R.R. Martin")
	cases := []struct {
		w         Wanted
		release   string
		collected bool
	}{
		{manga("Berserk", vol(3)), "Berserk Omnibus v03 (Digital) cbz", true},
		{manga("Berserk", vol(3)), "Berserk v03 (Digital) cbz", false},
		{manga("Berserk", vol(3)), "Berserk Deluxe Edition v03 cbz", false},
		{manga("Berserk", vol(3)), "Berserk Sammelband 03 [GER] cbz", false},
		{manga("One Piece", vol(1)), "One Piece 3-in-1 v01 cbz", true},
		{manga("One Piece", vol(1)), "One.Piece.2in1.Band.01.German.cbz", true},
		{manga("Naruto", vol(1)), "Naruto Schuber 1 [GER] cbz", true},
		{manga("Naruto", vol(1)), "Naruto Sammelschuber Band 1 cbz", true},
		{manga("Naruto", vol(1)), "Naruto Doppelband 01 cbz", true},
		{manga("Naruto", vol(1)), "Naruto Gesamtband 1 cbz", true},
		{manga("Naruto", vol(1)), "Naruto Box Set v01 cbz", true},
		{manga("Naruto", nil), "Naruto Boxed Set cbz", false},
		// A range shows the ordinary volumes: the name only describes the pack.
		{manga("Berserk", vol(3)), "Berserk v01-41 Complete Collection cbz", false},
		{manga("Berserk", vol(3)), "Berserk v01-41 Ultimate Collection cbz", false},
		{manga("Berserk", vol(3)), "Berserk Band 1-41 Gesamtausgabe [GER] cbz", false},
		{manga("Berserk", vol(3)), "Berserk v01-10 Box Set cbz", false},
		{manga("Berserk", vol(3)), "Berserk v01-10 Schuber cbz", false},
		{manga("Berserk", vol(3)), "Berserk v01-10 Bundle cbz", false},
		{comic, "Saga v01-10 Complete Collection cbz", false},
		{manga("Berserk", vol(3)), "Berserk Complete Collection cbz", true},
		{manga("Berserk", vol(3)), "Berserk Omnibus v01-14 cbz", true},
		{manga("Berserk", vol(3)), "Berserk 3-in-1 v01-14 cbz", true},
		{manga("Berserk", vol(3)), "Berserk Doppelband 01-20 cbz", true},
		{comic, "Saga Compendium 1-3 cbz", true},
		// The whole series is wanted.
		{manga("Berserk", nil), "Berserk v01-41 Complete Collection cbz", false},
		{manga("Berserk", nil), "Berserk Omnibus v01-14 cbz", false},
		{manga("One Piece", nil), "One Piece 3-in-1 v01-30 cbz", false},
		{comic2, "Saga Compendium cbz", false},
		{comic, "Saga Compendium 01 (2019) (Digital) cbz", true},
		{comic, "Saga - Ultimate Collection v01 cbz", true},
		{comic, "Saga v01 (2012) (Digital) cbz", false},
		{song, "George R.R. Martin - Das Lied von Eis und Feuer Gesamtausgabe German epub", true},
		{song, "George R.R. Martin - Das Lied von Eis und Feuer 1-10 German epub", true},
		{song, "George R.R. Martin - Das Lied von Eis und Feuer Bd. 1-3 epub", true},
		{song, "George R.R. Martin - Das Lied von Eis und Feuer Sammelband German epub", false},
		{hp, "J.K. Rowling - Harry Potter 1-7 epub", true},
		{hp, "J.K. Rowling - Harry Potter Complete Collection epub", true},
		{hp, "J.K. Rowling - Harry Potter Bundle epub", true},
		{hp, "J.K. Rowling - Harry Potter (1997-2007) epub", false},
		{hp, "J.K. Rowling - Harry Potter 2020-05-12 epub", false},
		{hp, "J.K. Rowling - Harry Potter 978-3-551-55741-4 epub", false},
		{book("11-22-63", "Stephen King"), "Stephen King - 11-22-63 epub", false},
		{book("Catch-22", "Joseph Heller"), "Joseph Heller - Catch-22 1961 epub", false},
		// Asked for: no penalty.
		{book("The Sandman Omnibus", "Neil Gaiman"), "Neil Gaiman - The Sandman Omnibus epub", false},
		{manga("Berserk Gesamtausgabe", nil), "Berserk Gesamtausgabe cbz", false},
		{book("The Hobbit Box Set 1-4", "Tolkien"), "Tolkien - The Hobbit Box Set 1-4 epub", false},
	}
	for _, c := range cases {
		t.Run(c.release, func(t *testing.T) {
			sc := ScoreRelease(c.w, nzb(c.release, 20<<20), scoreNow)
			if sc.Rejected != "" {
				t.Fatalf("rejected: %+v", sc)
			}
			points := 0.0
			for _, p := range sc.Parts {
				if p.Name == "collected edition" {
					points = p.Points
				}
			}
			if c.collected {
				if points != wCollected || sc.AutoOK() || sc.NotAuto == "" {
					t.Fatalf("want a collected edition: %+v", sc)
				}
			} else if points != 0 || sc.NotAuto == "collected edition" {
				t.Fatalf("want no collected edition: %+v", sc)
			}
		})
	}
	// Such a pack of the wanted volume or of the whole series is grabbed.
	for _, w := range []Wanted{manga("Berserk", vol(3)), manga("Berserk", nil)} {
		if sc := ScoreRelease(w, nzb("Berserk v01-41 Complete Collection cbz", 4<<30), scoreNow); !sc.AutoOK() || sc.Pack != (w.Volume != nil) {
			t.Errorf("pack: %+v", sc)
		}
	}
	// An omnibus may be large without counting as too large for an ebook.
	sc := ScoreRelease(hp, nzb("J.K. Rowling - Harry Potter Compendium epub", 80<<20), scoreNow)
	for _, p := range sc.Parts {
		if p.Name == "large for an ebook" {
			t.Fatalf("%+v", sc)
		}
	}
}

// The author may be written in another order, with other long vowels, or in one word.
func TestAuthorSpellingVariants(t *testing.T) {
	const MB = 1 << 20
	const release = "Geheimnisse am Kaiserhof 1 -- Natsu Hyuuga Nekokurage -- Die Tagebücher der Apothekerin"
	wanted := func(author string, volume float64) Wanted {
		w := bookWanted("Die Tagebücher der Apothekerin (Light Novel)", "", author, vol(volume))
		w.Language = "de"
		return w
	}

	big := ScoreRelease(wanted("Hyuganatsu", 1), nzb(release, 143*MB), scoreNow)
	if big.Rejected != "" || big.AutoOK() || !hasPart(big, "large for an ebook") || !hasPart(big, "author") {
		t.Errorf("143 MB: %+v", big)
	}
	small := ScoreRelease(wanted("Hyuganatsu", 1), nzb(release, 3*MB/2), scoreNow)
	if small.Rejected != "" || small.AutoOK() {
		t.Errorf("1.5 MB: %+v", small)
	}
	if got := ScoreRelease(wanted("Hyuganatsu", 2), nzb(release, 143*MB), scoreNow).Rejected; got != "another volume" {
		t.Errorf("volume 2: rejected = %q", got)
	}

	for _, c := range [][2]string{
		{"Hyuganatsu", "Hyuuga Natsu - Dune epub"},
		{"Hyuganatsu", "Hyuganatsu - Dune epub"},
		{"Natsu Hyuuga", "Hyuganatsu - Dune epub"},
		{"Marc-Uwe Kling", "Marcuwe Kling - Dune epub"},
		{"Katsuhiro Otomo", "Ootomo - Dune epub"},
		{"Yuki Urushibara", "Yuuki - Dune epub"},
	} {
		if got := ScoreRelease(bookWanted("Dune", "", c[0], nil), nzb(c[1], 2*MB), scoreNow); got.Rejected != "" {
			t.Errorf("%s / %s: rejected = %q", c[0], c[1], got.Rejected)
		}
	}
	for _, c := range [][2]string{
		{"Hyuganatsu", "Volkers Mara - Dune"},
		{"Frank Herbert", "Volkers Mara - Dune"},
		{"Hyuganatsu", "Natsu Kobayashi - Dune"},
	} {
		if got := ScoreRelease(bookWanted("Dune", "", c[0], nil), nzb(c[1], 2*MB), scoreNow).Rejected; got != "the author does not match" {
			t.Errorf("%s / %s: rejected = %q", c[0], c[1], got)
		}
	}

	manga := Wanted{MediaType: metadata.MediaManga, Title: "Apothekerin", Author: "Hyuganatsu"}
	got := ScoreRelease(manga, nzb("Hyuga Natsu - Apothekerin cbz", 100*MB), scoreNow)
	if !hasPart(got, "author") || hasPart(got, "extra words") {
		t.Errorf("manga: %+v", got)
	}
}

func TestSizeOfReleaseWithoutFormat(t *testing.T) {
	const MB = 1 << 20
	w := bookWanted("Dune", "", "Frank Herbert", nil)
	got := ScoreRelease(w, nzb("Frank Herbert - Dune", 41*MB), scoreNow)
	if !hasPart(got, "large for an ebook") || got.NotAuto != "too large for an ebook" {
		t.Errorf("single: %+v", got)
	}
	for _, r := range []Release{nzb("Frank Herbert - Dune Band 1-6", 200*MB), nzb("Frank Herbert - Dune pdf", 200*MB)} {
		if got := ScoreRelease(w, r, scoreNow); got.Rejected != "" || hasPart(got, "large for an ebook") {
			t.Errorf("%s: %+v", r.Title, got)
		}
	}
}

func hasPart(s Score, name string) bool {
	return slices.ContainsFunc(s.Parts, func(p Part) bool { return p.Name == name })
}
