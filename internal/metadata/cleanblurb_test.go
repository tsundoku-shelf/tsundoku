package metadata_test

import (
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestCleanBlurb(t *testing.T) {
	// The first case is the DNB blurb of the Harry Potter volume as captured (live-samples/dnb.txt),
	// after PlainText: the heading and the list of titles are paragraphs of their own.
	hpDNB := metadata.PlainText(`<p>Bis zu seinem elften Geburtstag glaubt Harry Potter, er sei ein ganz normaler Junge. Doch dann kommt ein Brief aus Hogwarts.</p><br/><p>Dies ist der erste Band der weltber&uuml;hmten Serie.</p><br/><p>Alle B&auml;nde der Serie:</p><br/><p>Harry Potter und der Stein der Weisen<br />Harry Potter und die Kammer des Schreckens<br />Harry Potter und der Gefangene von Askaban</p><br/><p>Die Harry-Potter-Serie ist abgeschlossen.</p>`)
	for _, c := range []struct {
		name, lang, in, want string
	}{
		{"dnb harry potter", "de", hpDNB,
			"Bis zu seinem elften Geburtstag glaubt Harry Potter, er sei ein ganz normaler Junge. Doch dann kommt ein Brief aus Hogwarts."},
		{"thalia harry potter, glued heading and marketing", "de",
			"Detailreiche und prachtvoll veredelte Neugestaltung aller sieben Bände Bis zu seinem elften Geburtstag glaubt Harry Potter, er sei ein ganz normaler Junge. Ein generationenübergreifender Fantasy-Klassiker. Millionen von Leser*innen weltweit haben Harrys Abenteuer verschlungen. Doch dann kommt ein Brief aus Hogwarts.",
			"Bis zu seinem elften Geburtstag glaubt Harry Potter, er sei ein ganz normaler Junge. Doch dann kommt ein Brief aus Hogwarts."},
		{"german bestseller and series", "de",
			"SPIEGEL-Bestseller. Der Nr. 1 Bestseller aus Schweden!\n\nAls Anna den Hof ihrer Großmutter erbt, ahnt sie nicht, was im Keller liegt. Band 2 der Nordlicht-Reihe. Das Buch zur Serie auf Netflix.\n\nJetzt als Hörbuch erhältlich.",
			"Als Anna den Hof ihrer Großmutter erbt, ahnt sie nicht, was im Keller liegt."},
		{"german fans and price", "de",
			"Ein Dorf, ein Mord und ein Kommissar, der nicht aufgibt. Für Fans von Klüpfel und Kobr. ISBN 978-3-551-55922-7. 12,99 € (D)",
			"Ein Dorf, ein Mord und ein Kommissar, der nicht aufgibt."},
		{"german review quote paragraph", "de",
			"„Spannend bis zur letzten Seite.“ – DIE ZEIT\n\nKommissarin Berg ermittelt in Hamburg. Ein Fall führt sie in ihre eigene Vergangenheit.",
			"Kommissarin Berg ermittelt in Hamburg. Ein Fall führt sie in ihre eigene Vergangenheit."},
		{"english marketing", "en",
			"#1 New York Times bestselling author Jane Doe returns. When Mara finds a map in her late father's study, she follows it to a lighthouse that is not on any chart. Now a major motion picture! Includes an exclusive bonus chapter. For fans of Gillian Flynn.",
			"When Mara finds a map in her late father's study, she follows it to a lighthouse that is not on any chart."},
		{"english review quote and series", "en",
			"\"A thrilling, twisty ride from start to finish.\" — Kirkus Reviews\n\nDetective Cole has one night to find the missing girl, and the only witness is a boy who has not spoken in years. This is the second book in the Cole series. Book 2 of the Cole Series.\n\nAll the books in the series:\n\nThe First Night\n\nThe Second Night",
			"Detective Cole has one night to find the missing girl, and the only witness is a boy who has not spoken in years."},
		{"abbreviations do not split", "de",
			"Dr. Müller und J. K. Schmidt finden in Nr. 5 der Gasse einen Brief. Millionen Leser warten darauf.",
			"Dr. Müller und J. K. Schmidt finden in Nr. 5 der Gasse einen Brief."},
		{"plain blurb stays", "de",
			"Bilbo Beutlin ist ein Hobbit.\n\nEr liebt Ruhe und Bequemlichkeit.",
			"Bilbo Beutlin ist ein Hobbit.\n\nEr liebt Ruhe und Bequemlichkeit."},
		{"only advertising stays as it was", "de",
			"SPIEGEL-Bestseller. Der Nr. 1 Bestseller!",
			"SPIEGEL-Bestseller. Der Nr. 1 Bestseller!"},
		{"more than 70 percent removed keeps the original", "en",
			"A girl wakes up. Now a major motion picture starring everyone you know and love from the big screen, with a score by the best composers of the decade and a story that has moved millions around the world.",
			"A girl wakes up. Now a major motion picture starring everyone you know and love from the big screen, with a score by the best composers of the decade and a story that has moved millions around the world."},
		{"empty", "de", "  ", ""},
	} {
		if got := metadata.CleanBlurb(c.in, c.lang); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}
}

func TestCleanBlurbLanguageSwitch(t *testing.T) {
	in := "Der Hof liegt still. Das Buch zur Serie."
	if got := metadata.CleanBlurb(in, "en"); !strings.Contains(got, "Serie") {
		t.Fatalf("English patterns only: %q", got)
	}
	if got := metadata.CleanBlurb(in, "de"); got != "Der Hof liegt still." {
		t.Fatalf("%q", got)
	}
	if got := metadata.CleanBlurb(in, ""); got != "Der Hof liegt still." {
		t.Fatalf("%q", got)
	}
}
