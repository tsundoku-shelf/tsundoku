package library

import "testing"

const fgoSeries = "Fate Grand Order -Epic of Remnant- Pseudo-Singularity III - The Stage of Carnage, Shimousa - Seven Duels of Swordmasters"

func TestParseReportedNames(t *testing.T) {
	for _, c := range []struct {
		rel, series, title string
		num                float64 // -1: none
	}{
		{fgoSeries + "/" + fgoSeries + " - 001 - Volume 1.cbz", fgoSeries, "Volume 1", 1},
		{fgoSeries + "/" + fgoSeries + " - 004 - Volume 4.cbz", fgoSeries, "Volume 4", 4},
		// The folder spells the name differently from the files (fullwidth characters, ":" and "/").
		{"Fate／Grand Order -Epic of Remnant- Pseudo-Singularity III： The Stage of Carnage, Shimousa - Seven Duels of Swordmasters/" + fgoSeries + " - 002 - Volume 2.cbz", "Fate／Grand Order -Epic of Remnant- Pseudo-Singularity III： The Stage of Carnage, Shimousa - Seven Duels of Swordmasters", "Volume 2", 2},
		// Series in the folder is unrelated: the dash-enclosed number is still found.
		{"Other/" + fgoSeries + " - 003 - Volume 3.cbz", "Other", "Volume 3", 3},
		{"My Hero Academia (2014)/My Hero Academia - 025 - Tomura Shigaraki - Origin.cbz", "My Hero Academia", "Tomura Shigaraki - Origin", 25},
		{"My Hero Academia (2014)/My Hero Academia - 026 - Katsuki Bakugo - Rising.cbz", "My Hero Academia", "Katsuki Bakugo - Rising", 26},
		{"One Piece (2001)/One Piece - 108 - Piraten, Abenteuer und der größte Schatz der Welt!.cbz", "One Piece", "Piraten, Abenteuer und der größte Schatz der Welt!", 108},
		{"Dr. STONE reboot - Byakuya (2021)/Dr. STONE Reboot - Byakuya.cbz", "Dr. STONE reboot - Byakuya", "Dr. STONE Reboot - Byakuya", -1},
	} {
		pi := parsePath(KindManga, c.rel)
		got := -1.0
		if pi.Number != nil {
			got = *pi.Number
		}
		if pi.Series != c.series || pi.Title != c.title || got != c.num {
			t.Errorf("%q: series %q title %q number %v", c.rel, pi.Series, pi.Title, got)
		}
	}
}

func TestNamerReportedCases(t *testing.T) {
	n, err := NewNamer(KindManga, "{series} ({series_year})/{series} - {number:000} - {title}", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		v    Volume
		want string
	}{
		{"long series keeps number and title", Volume{Series: fgoSeries, Number: fnum(1), Title: "Volume 1", SeriesYear: 2020},
			fgoSeries + " (2020)/" + fgoSeries + " - 001 - Volume 1.cbz"},
		{"dashes in the title stay", Volume{Series: "My Hero Academia", Number: fnum(25), Title: "Tomura Shigaraki - Origin", SeriesYear: 2014},
			"My Hero Academia (2014)/My Hero Academia - 025 - Tomura Shigaraki - Origin.cbz"},
		{"series and number in the title", Volume{Series: "One Piece", Number: fnum(108), Title: "One Piece 108: Piraten, Abenteuer und der größte Schatz der Welt!", SeriesYear: 2001},
			"One Piece (2001)/One Piece - 108 - Piraten, Abenteuer und der größte Schatz der Welt!.cbz"},
		{"series and number without separator", Volume{Series: "One Piece", Number: fnum(108), Title: "One Piece 108 Piraten", SeriesYear: 2001},
			"One Piece (2001)/One Piece - 108 - Piraten.cbz"},
		{"ended single volume has no number", Volume{Series: "Dr. STONE reboot - Byakuya", Number: fnum(1), Title: "Dr. Stone Reboot Byakuya", SeriesYear: 2021, SeriesBooks: 1, SeriesStatus: "ended", FileStem: "x"},
			"Dr. STONE reboot - Byakuya (2021)/Dr. STONE reboot - Byakuya.cbz"},
		{"ongoing single volume keeps its number", Volume{Series: "Dr. STONE reboot - Byakuya", Number: fnum(1), Title: "Dr. Stone Reboot Byakuya", SeriesYear: 2021, SeriesBooks: 1, SeriesStatus: "ongoing", FileStem: "Dr. STONE reboot - Byakuya"},
			"Dr. STONE reboot - Byakuya (2021)/Dr. STONE reboot - Byakuya - 001.cbz"},
		{"one volume in all", Volume{Series: "Solo", Number: fnum(1), Title: "Volume 1", SeriesYear: 2021, SeriesBooks: 1, SeriesTotal: 1, FileStem: "Solo - 1"},
			"Solo (2021)/Solo - Volume 1.cbz"},
		{"unknown status, file named like the series", Volume{Series: "Dr. STONE reboot - Byakuya", Number: fnum(1), Title: "Dr. Stone Reboot Byakuya", SeriesYear: 2021, SeriesBooks: 1, FileStem: "Dr. STONE Reboot - Byakuya"},
			"Dr. STONE reboot - Byakuya (2021)/Dr. STONE reboot - Byakuya.cbz"},
		{"unknown status, numbered file name", Volume{Series: "Series", Number: fnum(1), Title: "Series", SeriesYear: 2021, SeriesBooks: 1, FileStem: "Series - 1"},
			"Series (2021)/Series - 001.cbz"},
		{"several books are never one-shots", Volume{Series: "Series", Number: fnum(1), Title: "Series", SeriesYear: 2021, SeriesBooks: 2, SeriesStatus: "ended", FileStem: "Series"},
			"Series (2021)/Series - 001.cbz"},
		{"number kept if the title is not the series", Volume{Series: "Spider-Man", Number: fnum(1), Title: "Spider-Man 2099", SeriesYear: 1990},
			"Spider-Man (1990)/Spider-Man - 001 - Spider-Man 2099.cbz"},
		{"title that continues the series name is kept", Volume{Series: "Naruto", Number: fnum(1), Title: "Naruto Shippuden", SeriesYear: 1999},
			"Naruto (1999)/Naruto - 001 - Naruto Shippuden.cbz"},
	} {
		if got := n.Place(c.v).Path(".cbz"); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCleanVolumeTitle(t *testing.T) {
	for _, c := range []struct {
		series, title string
		n             *float64
		want          string
	}{
		{"One Piece", "One Piece 108: Piraten", fnum(108), "Piraten"},
		{"One Piece", "One Piece - 108 - Piraten", fnum(108), "Piraten"},
		{"One Piece", "One Piece Vol. 108", fnum(108), ""},
		{"One Piece", "One Piece", fnum(108), ""},
		{"One Piece", "One Piece: East Blue", fnum(1), "East Blue"},
		{"One Piece", "One Piece 5: X", fnum(1), "One Piece 5: X"},
		{"One Piece", "Piraten", fnum(1), "Piraten"},
	} {
		if got := CleanVolumeTitle(c.series, c.title, c.n); got != c.want {
			t.Errorf("%q %q: %q, want %q", c.series, c.title, got, c.want)
		}
	}
}
