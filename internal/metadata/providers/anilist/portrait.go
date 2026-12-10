package anilist

import (
	"context"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Staff pictures: the portrait of a mangaka on AniList. Only a staff entry whose name is the author's (full or native
// form) counts; several of them are told apart by the year of birth, else there is no portrait.

const staffQuery = `query ($search: String) {
  Page(perPage: 8) {
    staff(search: $search) {
      id
      name { full native }
      image { large }
      dateOfBirth { year }
    }
  }
}`

type staffEntry struct {
	ID   int `json:"id"`
	Name struct {
		Full   string `json:"full"`
		Native string `json:"native"`
	} `json:"name"`
	Image struct {
		Large string `json:"large"`
	} `json:"image"`
	DateOfBirth struct {
		Year int `json:"year"`
	} `json:"dateOfBirth"`
}

func fold(s string) string {
	var sb strings.Builder
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			sb.WriteRune(unicode.ToLower(r))
		default:
			sb.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(sb.String()), " ")
}

// sameWords says a and b have the same words in any order ("Eiichiro Oda" and "Oda Eiichiro"; AniList writes either).
func sameWords(a, b string) bool {
	x, y := strings.Fields(fold(a)), strings.Fields(fold(b))
	if len(x) == 0 || len(x) != len(y) {
		return false
	}
	count := map[string]int{}
	for _, w := range x {
		count[w]++
	}
	for _, w := range y {
		count[w]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}

// FindPortrait implements metadata.PortraitProvider.
func (p *Provider) FindPortrait(ctx context.Context, q metadata.AuthorQuery) (*metadata.Portrait, error) {
	name := strings.TrimSpace(q.Name)
	if fold(name) == "" {
		return nil, metadata.ErrNotFound
	}
	var res struct {
		Page struct {
			Staff []staffEntry `json:"staff"`
		} `json:"Page"`
	}
	if err := p.query(ctx, staffQuery, map[string]any{"search": name}, p.c.SearchTTL(), &res); err != nil {
		return nil, err
	}
	var same []staffEntry
	for _, s := range res.Page.Staff {
		// AniList's stand-in for "no picture" is .../default.jpg.
		if s.Image.Large == "" || strings.Contains(s.Image.Large, "default") {
			continue
		}
		if sameWords(s.Name.Full, name) || sameWords(s.Name.Native, name) {
			same = append(same, s)
		}
	}
	if len(same) > 1 && q.BornYear > 0 {
		var by []staffEntry
		for _, s := range same {
			if s.DateOfBirth.Year == q.BornYear {
				by = append(by, s)
			}
		}
		same = by
	}
	if len(same) != 1 {
		return nil, metadata.ErrNotFound
	}
	return &metadata.Portrait{URL: same[0].Image.Large, ExternalID: strconv.Itoa(same[0].ID)}, nil
}
