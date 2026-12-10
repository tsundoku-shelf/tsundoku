package anilist_test

import (
	"context"
	"errors"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/anilist"
)

// The staff fixtures have the shape of AniList's Page { staff } answer (2026-12-09); the second and third entry of the first one are
// invented decoys: another name, and the same name in the other order with AniList's "no picture" stand-in.
var _ metadata.PortraitProvider = (*anilist.Provider)(nil)

func TestFindPortrait(t *testing.T) {
	s := newServer(t, 200, "staff_search.json")
	got, err := provider(s).FindPortrait(context.Background(), metadata.AuthorQuery{Name: "Eiichiro Oda"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ExternalID != "96879" || got.URL != "https://s4.anilist.co/file/anilistcdn/staff/large/n96879-xyz.jpg" {
		t.Fatalf("%+v", got)
	}
	if len(s.calls) != 1 || s.calls[0].Variables["search"] != "Eiichiro Oda" {
		t.Fatalf("%+v", s.calls)
	}
	// The native name matches as well.
	if got, err := provider(s).FindPortrait(context.Background(), metadata.AuthorQuery{Name: "尾田栄一郎"}); err != nil || got.ExternalID != "96879" {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestFindPortraitAmbiguous(t *testing.T) {
	s := newServer(t, 200, "staff_search_two.json")
	if _, err := provider(s).FindPortrait(context.Background(), metadata.AuthorQuery{Name: "Ken Example"}); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("%v", err)
	}
	got, err := provider(s).FindPortrait(context.Background(), metadata.AuthorQuery{Name: "Ken Example", BornYear: 1980})
	if err != nil || got.ExternalID != "2" {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := provider(s).FindPortrait(context.Background(), metadata.AuthorQuery{Name: "Someone Else"}); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("%v", err)
	}
}
