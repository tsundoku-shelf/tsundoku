package requests

import (
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func nzb(title string, size int64) Release {
	return Release{GUID: "g-" + title, Title: title, Protocol: "usenet", Size: size, Indexer: "Ix", DownloadURL: "http://x/" + title,
		PublishDate: scoreNow.AddDate(0, 0, -200)}
}

func bookWanted(title, series, author string, volume *float64) Wanted {
	return Wanted{MediaType: metadata.MediaBook, Title: title, Series: series, Author: author, Volume: volume, Prefer: "usenet"}
}

// The real cases of an instance whose automatic downloads grabbed the wrong books, and the cases that
// must still work.
func TestBookMatching(t *testing.T) {
	const MB = 1 << 20
	cases := []struct {
		name string
		w    Wanted
		r    Release
		auto bool   // the worker may grab it
		why  string // part of the reason it is not (NotAuto or Rejected); empty if auto
	}{
		// Requests 9, 5, 6, 3 and 2 of the instance, as they were stored: series name as title.
		{"liff: volume 2 grabbed for volume 3", bookWanted("The Meaning of Liff", "The Meaning of Liff", "Douglas Adams", vol(3)),
			nzb("Douglas.Adams.-.The.Deeper.Meaning.Of.Liff.2005.Retail.EPUB.eBook-BitBook", 69*MB+700<<10), false, ""},
		{"olympus 4.5 without a number", bookWanted("The Heroes of Olympus", "The Heroes of Olympus", "Rick Riordan", vol(4.5)),
			nzb("Rick Riordan - The Heroes of Olympus (epub)", 31*MB+700<<10), false, "no volume number"},
		{"olympus 5.5 without a number", bookWanted("The Heroes of Olympus", "The Heroes of Olympus", "Rick Riordan", vol(5.5)),
			nzb("Rick Riordan - The Heroes of Olympus (epub)", 31*MB+700<<10), false, "no volume number"},
		{"neinhorn 2 got volume 1", bookWanted("Das NEINhorn", "Das NEINhorn", "Mark-Uwe Kling", vol(2)),
			nzb("Kling Marc-Uwe - Das NEINhorn German Edition -CALIBRE", 2*MB), false, "no volume number"},
		{"canvas", bookWanted("Canvas", "", "Ursula Poznanski", nil),
			nzb("Ursula.Poznanski.-.Cryptos.02.-.Canvas", 3*MB), true, ""},

		// Request 4: the real title of volume 2.
		{"neinhorn 2 by its title", bookWanted("Das NEINhorn und die Schlangeweile", "", "Marc-Uwe Kling", nil),
			nzb("Marc-Uwe Kling - Das NEINhorn und die SchLANGEWEILE (2020) German EPUB", 2*MB), true, ""},
		{"neinhorn 2 by its title, volume known", bookWanted("Das NEINhorn und die Schlangeweile", "Das NEINhorn", "Marc-Uwe Kling", vol(2)),
			nzb("Marc-Uwe Kling - Das NEINhorn und die SchLANGEWEILE (2020) German EPUB", 2*MB), true, ""},
		{"neinhorn 2 wanted, volume 1 offered", bookWanted("Das NEINhorn und die Schlangeweile", "Das NEINhorn", "Marc-Uwe Kling", vol(2)),
			nzb("Kling Marc-Uwe - Das NEINhorn German Edition -CALIBRE", 2*MB), false, "title does not match"},
		{"neinhorn 2, author order and spelling", bookWanted("Das NEINhorn und die Schlangeweile", "", "Mark-Uwe Kling", nil),
			nzb("Kling Marc-Uwe - Das NEINhorn und die Schlangeweile epub", 2*MB), true, ""},

		// Sequels and neighbours.
		{"dune messiah for dune", bookWanted("Dune", "", "Frank Herbert", nil), nzb("Frank Herbert - Dune Messiah epub", 2*MB), false, "title continues"},
		{"children of dune for dune", bookWanted("Dune", "", "Frank Herbert", nil), nzb("Frank Herbert - Children of Dune epub", 2*MB), false, "title continues"},
		{"dune for dune", bookWanted("Dune", "", "Frank Herbert", nil), nzb("Frank Herbert - Dune (1965) [German] epub", 2*MB), true, ""},
		{"dune, author in front, scene tag", bookWanted("Dune", "", "Frank Herbert", nil), nzb("Frank.Herbert.-.Dune.1965.GERMAN.EBOOK.EPUB-GROUP", 2*MB), true, ""},

		// Volumes of series with the volume's own title.
		{"mark of athena, number and title", bookWanted("The Mark of Athena", "The Heroes of Olympus", "Rick Riordan", vol(3)),
			nzb("Rick Riordan - The Heroes of Olympus 03 - The Mark of Athena epub", 3*MB), true, ""},
		{"mark of athena, wrong number", bookWanted("The Mark of Athena", "The Heroes of Olympus", "Rick Riordan", vol(3)),
			nzb("Rick Riordan - The Heroes of Olympus 04 - The Mark of Athena epub", 3*MB), false, "another volume"},
		{"mark of athena, no number, own title", bookWanted("The Mark of Athena", "The Heroes of Olympus", "Rick Riordan", vol(3)),
			nzb("Rick Riordan - The Mark of Athena epub", 3*MB), true, ""},
		{"series and number without the title", bookWanted("The Mark of Athena", "The Heroes of Olympus", "Rick Riordan", vol(3)),
			nzb("Rick Riordan - The Heroes of Olympus 03 epub", 3*MB), true, ""},
		{"series without the number", bookWanted("The Mark of Athena", "The Heroes of Olympus", "Rick Riordan", vol(3)),
			nzb("Rick Riordan - The Heroes of Olympus (epub)", 3*MB), false, "title does not match"},
		{"old row, exact number", bookWanted("The Heroes of Olympus", "The Heroes of Olympus", "Rick Riordan", vol(3)),
			nzb("Rick Riordan - The Heroes of Olympus 03 - The Mark of Athena epub", 3*MB), true, ""},
		{"liff 3 by its number", bookWanted("The Meaning of Liff", "The Meaning of Liff", "Douglas Adams", vol(3)),
			nzb("Douglas Adams - 03 - The Meaning of Liff.epub", 1*MB), true, ""},

		// Volume markers.
		{"band 2", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(2)), nzb("Max Autor - Die Reihe Band 2 - Das Buch epub", 1*MB), true, ""},
		{"band 3 for 2", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(2)), nzb("Max Autor - Die Reihe Band 3 - Das Buch epub", 1*MB), false, "another volume"},
		{"bd. 3 for 2", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(2)), nzb("Max Autor - Die Reihe Bd. 3 - Das Buch epub", 1*MB), false, "another volume"},
		{"teil 3 for 2", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(2)), nzb("Max Autor - Die Reihe Teil 3 - Das Buch epub", 1*MB), false, "another volume"},
		{"folge 3 for 2", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(2)), nzb("Max Autor - Die Reihe Folge 3 - Das Buch epub", 1*MB), false, "another volume"},
		{"book 3 for 2", bookWanted("The Book", "The Row", "Max Author", vol(2)), nzb("Max Author - The Row Book 3 - The Book epub", 1*MB), false, "another volume"},
		{"#3 for 2", bookWanted("The Book", "The Row", "Max Author", vol(2)), nzb("Max Author - The Row #3 - The Book epub", 1*MB), false, "another volume"},
		{"scene number for 2", bookWanted("Canvas", "Cryptos", "Ursula Poznanski", vol(2)), nzb("Ursula.Poznanski.-.Cryptos.02.-.Canvas", 1*MB), true, ""},
		{"scene number 1 for 2", bookWanted("Canvas", "Cryptos", "Ursula Poznanski", vol(2)), nzb("Ursula.Poznanski.-.Cryptos.01.-.Canvas", 1*MB), false, "another volume"},
		{"4.5 is not 4", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(4)), nzb("Max Autor - Die Reihe Band 4.5 - Das Buch epub", 1*MB), false, "another volume"},
		{"4.5 is not 5", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(5)), nzb("Max Autor - Die Reihe Band 4.5 - Das Buch epub", 1*MB), false, "another volume"},
		{"4.5 is 4.5", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(4.5)), nzb("Max Autor - Die Reihe Band 4.5 - Das Buch epub", 1*MB), true, ""},
		{"4 is not 4.5", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(4.5)), nzb("Max Autor - Die Reihe Band 4 - Das Buch epub", 1*MB), false, "another volume"},
		{"a pack of 1-5 does not stand for 4.5", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(4.5)), nzb("Max Autor - Die Reihe Band 1-5 - Das Buch epub", 1*MB), false, "another volume"},

		// Bare numbers after the title or series name, and complete sets.
		{"bare number after the series", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(2)), nzb("Max Autor - Die Reihe 3 Das Buch epub", 1*MB), false, "another volume"},
		{"bare number after the title", bookWanted("Das NEINhorn", "Das NEINhorn", "Marc-Uwe Kling", vol(2)), nzb("Das NEINhorn 2 epub Kling", 1*MB), true, ""},
		{"year after the title", bookWanted("Dune", "Dune", "Frank Herbert", vol(2)), nzb("Frank Herbert - Dune 1965 epub", 1*MB), false, "no volume number"},
		{"edition after the title", bookWanted("Dune", "Dune", "Frank Herbert", vol(2)), nzb("Frank Herbert - Dune 2. Auflage epub", 1*MB), false, "no volume number"},
		{"digits of the title", bookWanted("Catch 22", "Catch 22", "Joseph Heller", vol(2)), nzb("Joseph Heller - Catch 22 epub", 1*MB), false, "no volume number"},
		{"complete without a number", bookWanted("The Mark of Athena", "The Heroes of Olympus", "Rick Riordan", vol(3)),
			nzb("Rick Riordan - The Mark of Athena complete epub", 3*MB), false, "no volume number"},

		// Packs are grabbed if nothing else is there, omnibus editions are not.
		{"pack with the volume", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(2)), nzb("Max Autor - Die Reihe Band 1-5 - Das Buch epub", 1*MB), true, ""},
		{"omnibus of the volume", bookWanted("Das Buch", "Die Reihe", "Max Autor", vol(1)), nzb("Max Autor - Die Reihe Omnibus Band 1 - Das Buch epub", 1*MB), false, "collected edition"},
		{"range for a single book", bookWanted("Harry Potter", "", "J.K. Rowling", nil), nzb("J.K. Rowling - Harry Potter 1-7 epub", 9*MB), false, "collected edition"},

		// Author.
		{"author missing", bookWanted("Das NEINhorn und die Schlangeweile", "", "Marc-Uwe Kling", nil),
			nzb("Das NEINhorn und die Schlangeweile epub", 2*MB), false, "the author does not match"},
		{"other author", bookWanted("Das NEINhorn und die Schlangeweile", "", "Marc-Uwe Kling", nil),
			nzb("Max Muster - Das NEINhorn und die Schlangeweile epub", 2*MB), false, "the author does not match"},
		{"surname, comma form", bookWanted("Das NEINhorn und die Schlangeweile", "", "Kling, Marc-Uwe", nil),
			nzb("Marc-Uwe Kling - Das NEINhorn und die Schlangeweile epub", 2*MB), true, ""},

		// Words inside the title.
		{"inserted word inside", bookWanted("Der rote Faden", "", "Max Autor", nil), nzb("Max Autor - Der rote kleine Faden epub", 1*MB), false, "words inside the title"},
		{"inserted word before", bookWanted("Der rote Faden", "", "Max Autor", nil), nzb("Max Autor - Der sehr rote Faden epub", 1*MB), false, "the title continues"},

		// Size.
		{"huge epub", bookWanted("Dune", "", "Frank Herbert", nil), nzb("Frank Herbert - Dune epub", 80*MB), false, "too large for an ebook"},
		{"huge illustrated epub", bookWanted("Dune", "", "Frank Herbert", nil), nzb("Frank Herbert - Dune illustrated epub", 80*MB), true, ""},
		{"big pdf", bookWanted("Dune", "", "Frank Herbert", nil), nzb("Frank Herbert - Dune pdf", 80*MB), true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sc := ScoreRelease(c.w, c.r, scoreNow)
			if sc.AutoOK() != c.auto {
				t.Fatalf("auto = %v, want %v: %+v", sc.AutoOK(), c.auto, sc)
			}
			if !c.auto {
				got := sc.Rejected
				if got == "" {
					got = sc.NotAuto
				}
				if got == "" || !strings.Contains(got, c.why) {
					t.Fatalf("reason %q, want %q: %+v", got, c.why, sc)
				}
			}
		})
	}
}

func TestRankRecommendsTheFirstReleaseToGrab(t *testing.T) {
	w := bookWanted("Dune", "", "Frank Herbert", nil)
	got := Rank(w, []Release{nzb("Frank Herbert - Dune Messiah epub", 2<<20), nzb("Frank Herbert - Dune epub", 2<<20)}, scoreNow)
	if !got[0].Recommended || got[0].Release.Title != "Frank Herbert - Dune epub" || got[1].Recommended {
		t.Fatalf("%+v", got)
	}
}

func TestFractionalAndWholeVolumeOfSameRelease(t *testing.T) {
	// Requests 5 and 6 asked for 4.5 and 5.5 of one series; a release that names 5.5 serves only the second.
	r := nzb("Rick Riordan - The Heroes of Olympus 5.5 - The Crown of Ptolemy epub", 1<<20)
	a := ScoreRelease(bookWanted("The Crown of Ptolemy", "The Heroes of Olympus", "Rick Riordan", vol(5.5)), r, scoreNow)
	b := ScoreRelease(bookWanted("The Crown of Ptolemy", "The Heroes of Olympus", "Rick Riordan", vol(4.5)), r, scoreNow)
	if !a.AutoOK() || b.Rejected != "another volume" {
		t.Fatalf("%+v / %+v", a, b)
	}
}

func TestSearchTitleAndQueries(t *testing.T) {
	v := 2.0
	got := Queries(Wanted{MediaType: metadata.MediaBook, Title: "Das NEINhorn und die Schlangeweile", Author: "Mark-Uwe Kling", Series: "Das NEINhorn", Volume: &v})
	want := []string{"Das NEINhorn und die Schlangeweile Kling", "Das NEINhorn und die Schlangeweile", "Das NEINhorn 2"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q", got)
	}
}
