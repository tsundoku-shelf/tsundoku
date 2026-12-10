package dictionary

import "testing"

func TestHintFromGlossTable(t *testing.T) {
	for _, c := range []struct{ lang, pos, gloss, want string }{
		{"en", "noun", "An unspecified, absurdly large number (of).", "unspecified, absurdly large number"},
		{"en", "noun", "A very, extremely, absurdly large number of things.", "very, extremely, absurdly large number"},
		{"de", "noun", "jemand, der jemanden oder etwas rettet", "wer jemanden oder etwas rettet"},
		{"de", "adj", "eine unbunte Farbe habend", "unbunte Farbe habend"},
		{"en", "verb", "To delay or linger.", "to delay or linger"},
		{"en", "adj", "tired, exhausted", "tired, exhausted"},
		{"en", "adj", "tired, exhausted, worn out, spent, weary, fatigued", "tired, exhausted"},
		{"de", "verb", "gehen, fahren", "gehen, fahren"},
		{"en", "noun", "A large, heavy, slow-moving animal of the family Elephantidae.", "large, heavy, slow-moving animal"},
		{"en", "adj", "Having great weight, size or importance; serious.", "having great weight, size or importance"},
		{"en", "noun", "A large settlement.", "large settlement"},
		{"en", "noun", "(transitive) The act of moving on foot quickly", "act of moving on foot"},
		{"en", "noun", "plural of house", ""},
		{"en", "noun", "An unspecified, and", ""},
		{"en", "noun", "Of the", ""},
	} {
		if got := hintFromGloss(c.gloss, "xyzzy", c.pos, c.lang); got != c.want {
			t.Errorf("hintFromGloss(%s %s %q) = %q, want %q", c.lang, c.pos, c.gloss, got, c.want)
		}
	}
}

func TestHintFromGlossGermanNounPhrases(t *testing.T) {
	for _, c := range []struct{ lang, pos, gloss, want string }{
		{"de", "noun", "von einer Lichtquelle ausgehender Strahl", "von einer Lichtquelle ausgehender Strahl"},
		{"de", "noun", "in Afrika und Südwestasien lebendes, hundeähnliches Raubtier", "hundeähnliches Raubtier"},
		{"de", "noun", "in Afrika und Südwestasien", ""},
		{"en", "noun", "of a kind", ""},
		{"de", "noun", "Schiff mit Dampfantrieb", "Schiff mit Dampfantrieb"},
		// grammar metadata is never a hint
		{"de", "verb", "Hilfsverb", ""},
		{"de", "adj", "Partizip Präsens des Verbs balancieren", ""},
		{"en", "verb", "auxiliary verb", ""},
	} {
		if got := hintFromGloss(c.gloss, "xyzzy", c.pos, c.lang); got != c.want {
			t.Errorf("hintFromGloss(%s %s %q) = %q, want %q", c.lang, c.pos, c.gloss, got, c.want)
		}
	}
}
