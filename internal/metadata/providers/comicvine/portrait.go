package comicvine

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Pictures of people (writers, artists): ComicVine's /people/ by exact name. Several people of one name give no portrait.

type person struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Image *image `json:"image"`
}

// FindPortrait implements metadata.PortraitProvider.
func (p *Provider) FindPortrait(ctx context.Context, q metadata.AuthorQuery) (*metadata.Portrait, error) {
	name := strings.TrimSpace(q.Name)
	if metadata.FoldName(name) == "" || p.key == "" {
		return nil, metadata.ErrNotFound
	}
	e, err := p.get(ctx, "/people/", url.Values{"filter": {"name:" + name}, "field_list": {"id,name,image"}, "limit": {"10"}}, p.c.SearchTTL())
	if err != nil {
		return nil, err
	}
	var res []person
	if err := json.Unmarshal(e.Results, &res); err != nil {
		return nil, err
	}
	var same []person
	for _, r := range res {
		if metadata.FoldName(r.Name) == metadata.FoldName(name) {
			same = append(same, r)
		}
	}
	if len(same) != 1 || same[0].Image.best() == "" {
		return nil, metadata.ErrNotFound
	}
	return &metadata.Portrait{URL: same[0].Image.best(), ExternalID: strconv.Itoa(same[0].ID)}, nil
}
