package metadata

import "testing"

func TestCleanVolumeTitle(t *testing.T) {
	tests := []struct {
		name   string
		title  string
		number float64
		series []string
		want   string
	}{
		// Goodreads / Hardcover: the bare title is the real one.
		{"plain", "Mort", 4, []string{"Discworld"}, "Mort"},
		{"series name only at start of a longer title", "Harry Potter and the Chamber of Secrets", 2, []string{"Harry Potter"}, "Harry Potter and the Chamber of Secrets"},
		{"trailing series in brackets", "Mort (Discworld, #4)", 4, []string{"Discworld"}, "Mort"},
		{"only the series", "Discworld", 1, []string{"Discworld"}, ""},
		{"series case-insensitive", "DISCWORLD", 1, []string{"Discworld"}, ""},
		{"series and volume", "Discworld, Vol. 4: Mort", 4, []string{"Discworld"}, "Mort"},
		{"series number dash", "One Piece 3 - Don't Get Fooled Again", 3, []string{"One Piece"}, "Don't Get Fooled Again"},
		{"series comma volume", "One Piece, Volume 3: Don't Get Fooled Again", 3, []string{"One Piece"}, "Don't Get Fooled Again"},
		{"series colon title", "Discworld: Mort", 4, []string{"Discworld"}, "Mort"},
		// Wikipedia / comics boilerplate.
		{"volume only", "Volume 3", 3, []string{"Naruto"}, ""},
		{"vol dot", "Vol. 3", 3, []string{"Naruto"}, ""},
		{"band", "Band 3", 3, []string{"Naruto"}, ""},
		{"hash", "#3", 3, nil, ""},
		{"bare number", "3", 3, []string{"Naruto"}, ""},
		{"series and number", "Naruto 3", 3, []string{"Naruto"}, ""},
		{"series and band", "Naruto, Band 3", 3, []string{"Naruto"}, ""},
		{"decimal", "Vol. 10.5", 10.5, nil, ""},
		{"german band with title", "Band 3: Der Weg des Ninja", 3, []string{"Naruto"}, "Der Weg des Ninja"},
		{"marker with other number", "Book 1", 3, nil, ""},
		// Real titles that start like boilerplate.
		{"number title kept", "1984", 1, []string{"Orwell"}, "1984"},
		{"number prefix of a title", "3 Body Problem", 3, []string{"Remembrance of Earth's Past"}, "3 Body Problem"},
		{"book of", "Book of Souls", 3, nil, "Book of Souls"},
		{"longer word", "Narutomaki", 1, []string{"Naruto"}, "Narutomaki"},
		{"spaces", "  Guards!   Guards!  ", 8, []string{"Discworld"}, "Guards! Guards!"},
		{"empty", "", 1, []string{"Discworld"}, ""},
		{"second series name", "Die Scheibenwelt: Gevatter Tod", 4, []string{"Discworld", "Die Scheibenwelt"}, "Gevatter Tod"},
		{"umlaut series", "Überflieger – Band 2: Aufstieg", 2, []string{"ÜBERFLIEGER"}, "Aufstieg"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CleanVolumeTitle(tt.title, tt.number, tt.series...); got != tt.want {
				t.Errorf("CleanVolumeTitle(%q, %v, %q) = %q, want %q", tt.title, tt.number, tt.series, got, tt.want)
			}
		})
	}
}
