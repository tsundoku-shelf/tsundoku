package wikipedia

import "testing"

func TestEntityEnded(t *testing.T) {
	end := claim{Mainsnak: snak{Snaktype: "value"}}
	if (&entity{}).ended() {
		t.Fatal("no end date, no status")
	}
	if !(&entity{Claims: map[string][]claim{"P582": {end}}}).ended() {
		t.Fatal("end date means ended")
	}
	unknown := claim{Mainsnak: snak{Snaktype: "somevalue"}}
	deprecated := claim{Mainsnak: snak{Snaktype: "value"}, Rank: "deprecated"}
	if (&entity{Claims: map[string][]claim{"P582": {unknown, deprecated}}}).ended() {
		t.Fatal("unknown or deprecated end dates are no signal")
	}
}
