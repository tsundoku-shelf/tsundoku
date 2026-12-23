package metadata_test

import (
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestIsCollection(t *testing.T) {
	for _, s := range []string{
		"Berserk Omnibus 1", "Harry Potter Box Set", "The Boxed Set", "Dune boxset", "Naruto Schuber 2", "Sammelschuber",
		"Die Gesamtausgabe", "Herr der Ringe Gesamtband", "Lustiges Doppelband", "Zwei Doppelbände", "Bone Compendium",
		"Bleach 3-in-1", "One Piece 2 in 1", "The Complete Collection", "Ultimate Collection Vol. 2", "Humble Bundle",
		"Eragon Bände 1-3", "Harry Potter Books 1-4", "Saga Vol. 1-3", "Spawn #1-3", "Die Reihe, Teil 1-3", "Band 1 - 3",
		"Der Sammelband", "Sammelband 1-3", "Die Sammelbände",
	} {
		if !metadata.IsCollection(s) {
			t.Errorf("%q is a collection", s)
		}
	}
	for _, s := range []string{
		"Berserk Deluxe Edition 1", "A Collection of Essays", "The Collector", "The Broken Earth Trilogy", "Naruto Sammelband 3",
		"Sammelband Nr. 4", "Naruto, Vol. 3", "Vol. 3 - 100 Days", "Band 2 - 1984", "Catch-22", "Teil 1", "1984", "Spider-Man 2099 #3",
	} {
		if metadata.IsCollection(s) {
			t.Errorf("%q is a single volume", s)
		}
	}
}
