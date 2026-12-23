package writeback

import (
	"context"
	"os"
	"sort"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// bookEmbed builds what the file of a book should say from the database.
func (w *Writer) bookEmbed(ctx context.Context, b *bookRow) (*media.Embed, error) {
	e := &media.Embed{
		Title:       strings.TrimSpace(b.title),
		Summary:     strings.TrimSpace(b.summary.String),
		Publisher:   strings.TrimSpace(b.publisher.String),
		ReleaseDate: strings.TrimSpace(b.release.String),
		Year:        int(b.year.Int64),
		Language:    strings.TrimSpace(b.lang.String),
		ISBN:        strings.TrimSpace(b.isbn.String),
		AgeRating:   strings.TrimSpace(b.age.String),
		MangaVolume: b.kind == "manga",
	}
	// Only comics say how many pages they have (ComicInfo), and only a count read from the file.
	if media.Format(b.format).IsComicArchive() && b.pagesSource.String == "file" {
		e.PageCount = int(b.pages.Int64)
	}
	if st := library.SortTitle(e.Title); st != e.Title {
		e.SortTitle = st
	}
	if b.seriesID.Valid {
		e.Series = strings.TrimSpace(b.seriesTitle.String)
		e.Count = int(b.totalVolumes.Int64)
		e.ReadingDirection = b.direction.String
		if b.number.Valid {
			n := b.number.Float64
			e.Number = &n
		}
	}

	rows, err := w.DB.QueryContext(ctx, `
		SELECT a.name, ba.role, COALESCE(a.sort_name, '') FROM book_authors ba JOIN authors a ON a.id = ba.author_id
		WHERE ba.book_id = ? ORDER BY ba.rowid`, b.id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p media.EmbedPerson
		if err := rows.Scan(&p.Name, &p.Role, &p.Sort); err != nil {
			rows.Close()
			return nil, err
		}
		e.Authors = append(e.Authors, p)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	rows, err = w.DB.QueryContext(ctx, `SELECT provider, value FROM book_provider_ids WHERE book_id = ?`, b.id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return nil, err
		}
		if e.IDs == nil {
			e.IDs = map[string]string{}
		}
		e.IDs[k] = v
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	if b.seriesID.Valid {
		// Books have no genres of their own; the series' genres and tags describe them.
		rows, err = w.DB.QueryContext(ctx, `SELECT kind, value FROM series_tags WHERE series_id = ? ORDER BY rowid`, b.seriesID.Int64)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var kind, v string
			if err := rows.Scan(&kind, &v); err != nil {
				rows.Close()
				return nil, err
			}
			if kind == "genre" {
				e.Genres = append(e.Genres, v)
			} else {
				e.Tags = append(e.Tags, v)
			}
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		if media.Format(b.format) == media.CBZ {
			ids, err := w.seriesIDs(ctx, b.seriesID.Int64)
			if err != nil {
				return nil, err
			}
			e.Web = webURL(ids)
		}
	}

	// Only the original image goes into a file, never the thumbnail: without one the cover stays.
	if b.hasCover && b.coverOwned && media.Format(b.format) == media.EPUB {
		if data, err := os.ReadFile(library.BookOriginalCoverPath(w.DataDir, b.id)); err == nil && len(data) > 0 {
			e.Cover = data
		}
	}
	return e, nil
}

func (w *Writer) seriesIDs(ctx context.Context, seriesID int64) (map[string]string, error) {
	rows, err := w.DB.QueryContext(ctx, `SELECT provider, value FROM series_provider_ids WHERE series_id = ?`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		ids[k] = v
	}
	return ids, rows.Err()
}

// webURL is the address of the series at a provider whose URLs are known to be stable.
func webURL(ids map[string]string) string {
	keys := make([]string, 0, len(ids))
	for k := range ids {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := strings.TrimSpace(ids[k])
		switch k {
		case "anilist":
			return "https://anilist.co/manga/" + v
		case "mangadex":
			return "https://mangadex.org/title/" + v
		}
	}
	return ""
}
