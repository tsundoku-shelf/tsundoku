package metadata_test

import (
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestPublisherLanguage(t *testing.T) {
	for name, want := range map[string]string{
		"Viz Media": "en", "Tokyopop GmbH": "de", "Carlsen Verlag": "de", "Egmont Manga": "de", "Glénat": "fr",
		"Ediciones Foo S.A.": "es", "Planeta": "es", "Edizioni Foo": "it", "Shueisha": "ja", "Panini": "", "Tokyopop": "", "": "",
	} {
		if got := metadata.PublisherLanguage(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func TestLanguageFromText(t *testing.T) {
	for text, want := range map[string]string{
		"German language edition of the Japanese Bleach manga.": "de",
		"The French version of the series":                      "fr",
		"Translated into Spanish by someone":                    "es",
		"A Japanese manga about ghosts":                         "",
	} {
		if got := metadata.LanguageFromText(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestGuessLanguage(t *testing.T) {
	if got := metadata.GuessLanguage("Ichigo Kurosaki kann Geister sehen und wird zu einem Shinigami, nachdem er die Kräfte von Rukia erhalten hat."); got != "de" {
		t.Errorf("de: %q", got)
	}
	if got := metadata.GuessLanguage("Ichigo Kurosaki can see ghosts, and one night a girl in black asks him for help because of the war."); got != "en" {
		t.Errorf("en: %q", got)
	}
	if got := metadata.GuessLanguage("Bleach"); got != "" {
		t.Errorf("short text: %q", got)
	}
}
