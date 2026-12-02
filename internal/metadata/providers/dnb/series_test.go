package dnb

import "testing"

func rec(fields ...dataField) *marcRecord { return &marcRecord{DataFields: fields} }

func df(tag, ind1, ind2 string, subs ...string) dataField {
	f := dataField{Tag: tag, Ind1: ind1, Ind2: ind2}
	for i := 0; i+1 < len(subs); i += 2 {
		f.Subfields = append(f.Subfields, subfield{Code: subs[i], Value: subs[i+1]})
	}
	return f
}

func TestSeriesHeuristic(t *testing.T) {
	for _, c := range []struct {
		name      string
		r         *marcRecord
		publisher string
		want      string
		wantIdx   float64 // -1: none
	}{
		{"story series with volume (830)", rec(df("490", "1", " ", "a", "Tolkien-Edition", "v", "Band 1"), df("830", " ", "0", "a", "Tolkien-Edition", "v", "1")), "Klett-Cotta", "Tolkien-Edition", 1},
		{"490 ind1=0 without volume", rec(df("490", "0", " ", "a", "One Piece")), "Carlsen", "One Piece", -1},
		{"publisher series equal to publisher", rec(df("490", "1", " ", "a", "Carlsen", "v", "1693"), df("830", " ", "0", "a", "Carlsen", "v", "1693")), "Carlsen", "", -1},
		{"publisher series, imprint name", rec(df("830", " ", "0", "a", "Carlsen Manga", "v", "3")), "Carlsen", "", -1},
		{"known paperback line", rec(df("830", " ", "0", "a", "dtv", "v", "12345")), "Deutscher Taschenbuch-Verlag", "", -1},
		{"known paperback line, case", rec(df("830", " ", "0", "a", "Fischer Taschenbuch", "v", "90210")), "S. Fischer", "", -1},
		{"publisher series skipped, story series kept", rec(df("830", " ", "0", "a", "Carlsen", "v", "1693"), df("490", "0", " ", "a", "Harry Potter")), "Carlsen", "Harry Potter", -1},
		{"name of a 264 that is not the first publisher", rec(df("264", " ", "1", "b", "Carlsen Manga"), df("264", " ", "1", "a", "Hamburg", "b", "Carlsen"), df("490", "0", " ", "a", "Carlsen")), "Carlsen Manga", "", -1},
		{"volume from a later field with the same name", rec(df("490", "0", " ", "a", "Die Chroniken"), df("830", " ", "0", "a", "Die Chroniken", "v", "2")), "Penhaligon", "Die Chroniken", 2},
		{"none", rec(), "Carlsen", "", -1},
	} {
		name, idx := series(c.r, c.publisher)
		if name != c.want || (idx == nil) != (c.wantIdx < 0) || (idx != nil && *idx != c.wantIdx) {
			t.Errorf("%s: got %q %v, want %q %v", c.name, name, idx, c.want, c.wantIdx)
		}
	}
}
