package openlibrary

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Author photos: covers.openlibrary.org/a/olid/<id>-L.jpg. The author is found by the Open Library ID of the NFO, or by
// name when exactly one author of that name stands out; the photo itself may not exist (the download then answers 404 and
// the next provider is asked).

type authorDoc struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	BirthDate string `json:"birth_date"`
	WorkCount int    `json:"work_count"`
}

func foldName(s string) string {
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

func yearOfDate(s string) int {
	for i := 0; i+4 <= len(s); i++ {
		if y, err := strconv.Atoi(s[i : i+4]); err == nil && y > 0 {
			return y
		}
	}
	return 0
}

// FindPortrait implements metadata.PortraitProvider.
func (p *Provider) FindPortrait(ctx context.Context, q metadata.AuthorQuery) (*metadata.Portrait, error) {
	id := ""
	if v := strings.ToUpper(q.IDs["openlibrary"]); strings.HasPrefix(v, "OL") && strings.HasSuffix(v, "A") {
		id = v
	}
	if id == "" {
		name := strings.TrimSpace(q.Name)
		if foldName(name) == "" {
			return nil, metadata.ErrNotFound
		}
		var res struct {
			Docs []authorDoc `json:"docs"`
		}
		if err := p.get(ctx, "/search/authors.json", url.Values{"q": {name}, "limit": {"8"}}, p.c.SearchTTL(), &res); err != nil {
			return nil, err
		}
		var same []authorDoc
		for _, d := range res.Docs {
			if foldName(d.Name) == foldName(name) && reID.MatchString(idOf(d.Key)) {
				same = append(same, d)
			}
		}
		switch {
		case len(same) == 1:
			id = idOf(same[0].Key)
		case len(same) > 1:
			// Several authors of that name: the year of birth, else the one with far more works than the next.
			var byYear []authorDoc
			for _, d := range same {
				if q.BornYear > 0 && yearOfDate(d.BirthDate) == q.BornYear {
					byYear = append(byYear, d)
				}
			}
			if len(byYear) == 1 {
				id = idOf(byYear[0].Key)
			} else if best, second := topTwo(same); best.WorkCount >= 10 && best.WorkCount >= 5*second {
				id = idOf(best.Key)
			}
		}
	}
	if id == "" {
		return nil, metadata.ErrNotFound
	}
	return &metadata.Portrait{URL: p.cover + "/a/olid/" + id + "-L.jpg?default=false", ExternalID: id}, nil
}

// topTwo returns the author with the most works and the work count of the runner-up.
func topTwo(docs []authorDoc) (best authorDoc, second int) {
	for _, d := range docs {
		switch {
		case d.WorkCount > best.WorkCount:
			second, best = best.WorkCount, d
		case d.WorkCount > second:
			second = d.WorkCount
		}
	}
	return best, second
}
