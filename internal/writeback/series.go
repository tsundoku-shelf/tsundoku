package writeback

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/nfo"
)

type seriesRow struct {
	id                                   int64
	libID                                int64
	mode, kind, root                     string
	enabled                              bool
	key                                  string
	folder                               sql.NullString
	title                                string
	sortTitle, original, summary, status sql.NullString
	publisher, lang, direction, age      sql.NullString
	year, total, authorID                sql.NullInt64
}

// WriteSeries writes series.nfo of a series, and author.nfo of its author folder in book libraries.
func (w *Writer) WriteSeries(ctx context.Context, id int64) (Outcome, error) {
	var s seriesRow
	err := w.DB.QueryRowContext(ctx, `
		SELECT s.id, s.library_id, l.mode, l.kind, l.root_path, l.writeback, s.scan_key, s.folder, s.title,
		       s.sort_title, s.original_title, s.summary, s.status, s.publisher, s.language, s.reading_direction,
		       s.age_rating, s.year, s.total_volumes, s.author_id
		FROM series s JOIN libraries l ON l.id = s.library_id WHERE s.id = ?`, id).Scan(
		&s.id, &s.libID, &s.mode, &s.kind, &s.root, &s.enabled, &s.key, &s.folder, &s.title, &s.sortTitle,
		&s.original, &s.summary, &s.status, &s.publisher, &s.lang, &s.direction, &s.age, &s.year, &s.total, &s.authorID)
	if errors.Is(err, sql.ErrNoRows) {
		return Unchanged, ErrGone
	}
	if err != nil {
		return Unchanged, err
	}
	switch {
	case s.mode != "managed":
		return Unchanged, skip("the library is read-only")
	case !s.enabled:
		return Unchanged, skip("writing metadata to files is switched off for this library")
	case !s.folder.Valid:
		return Unchanged, skip("the series has no folder of its own")
	}
	if st, err := os.Stat(s.folder.String); err != nil || !st.IsDir() {
		return Unchanged, skip("the series folder is not there")
	}

	out, err := w.writeSeriesNFO(ctx, &s)
	if err != nil {
		return out, err
	}
	if s.kind == string(library.KindBook) {
		if aout, aerr := w.writeAuthorNFO(ctx, &s); aerr != nil {
			w.log().Warn("writeback: author.nfo", "series", id, "err", aerr)
		} else if aout == Wrote {
			out = Wrote
		}
		if pout, perr := w.writeAuthorPortrait(ctx, &s); perr != nil {
			w.log().Warn("writeback: author portrait", "series", id, "err", perr)
		} else if pout == Wrote {
			out = Wrote
		}
	}
	return out, nil
}

func (w *Writer) strings(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := w.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (w *Writer) writeSeriesNFO(ctx context.Context, s *seriesRow) (Outcome, error) {
	dir := s.folder.String
	cur, raw, err := nfo.ReadSeriesRaw(dir)
	if err != nil {
		if raw != nil {
			return Unchanged, skip("series.nfo is not valid XML, left as it is")
		}
		return Unchanged, err
	}
	_ = raw

	want := &nfo.Series{
		Title:            strings.TrimSpace(s.title),
		OriginalTitle:    strings.TrimSpace(s.original.String),
		Kind:             s.kind,
		Status:           strings.TrimSpace(s.status.String),
		Year:             int(s.year.Int64),
		Publisher:        strings.TrimSpace(s.publisher.String),
		Language:         strings.TrimSpace(s.lang.String),
		ReadingDirection: strings.TrimSpace(s.direction.String),
		AgeRating:        strings.TrimSpace(s.age.String),
		Summary:          strings.TrimSpace(s.summary.String),
		TotalVolumes:     int(s.total.Int64),
	}
	// The sort title is always set in the database; the NFO only needs it if it is not the obvious one.
	if st := strings.TrimSpace(s.sortTitle.String); st != "" && (st != library.SortTitle(want.Title) || (cur != nil && cur.SortTitle != "")) {
		want.SortTitle = st
	}

	authors, err := w.strings(ctx, `
		SELECT a.name FROM series_authors sa JOIN authors a ON a.id = sa.author_id WHERE sa.series_id = ? ORDER BY sa.rowid`, s.id)
	if err != nil {
		return Unchanged, err
	}
	hasAuthors := len(authors) > 0
	if len(authors) == 0 {
		if cur != nil && len(cur.Authors) > 0 {
			authors = cur.Authors // the scanner only keeps the first one in the database
		} else if s.authorID.Valid {
			authors, err = w.strings(ctx, `SELECT name FROM authors WHERE id = ?`, s.authorID.Int64)
			if err != nil {
				return Unchanged, err
			}
		}
	}
	want.Authors = authors

	rows, err := w.DB.QueryContext(ctx, `SELECT kind, value FROM series_tags WHERE series_id = ? ORDER BY rowid`, s.id)
	if err != nil {
		return Unchanged, err
	}
	for rows.Next() {
		var kind, v string
		if err := rows.Scan(&kind, &v); err != nil {
			rows.Close()
			return Unchanged, err
		}
		if kind == "genre" {
			want.Genres = append(want.Genres, v)
		} else {
			want.Tags = append(want.Tags, v)
		}
	}
	if err := rows.Close(); err != nil {
		return Unchanged, err
	}
	ids, err := w.seriesIDs(ctx, s.id)
	if err != nil {
		return Unchanged, err
	}
	for k, v := range ids {
		want.IDs = append(want.IDs, nfo.ProviderID{Type: k, Value: v})
	}
	slices.SortFunc(want.IDs, func(a, b nfo.ProviderID) int { return strings.Compare(a.Type, b.Type) })
	want.Locked, err = w.strings(ctx, `SELECT field FROM series_locked_fields WHERE series_id = ? ORDER BY field`, s.id)
	if err != nil {
		return Unchanged, err
	}

	if cur == nil {
		// A new file is only worth creating when there is something to say besides the folder name.
		if want.Summary == "" && len(want.Genres)+len(want.Tags)+len(want.IDs)+len(want.Locked) == 0 &&
			want.Status == "" && want.OriginalTitle == "" && want.TotalVolumes == 0 && !hasAuthors {
			return Unchanged, nil
		}
	} else {
		want.Extra = cur.Extra
		if seriesEqual(cur, want) {
			return Unchanged, nil
		}
	}

	data, err := nfo.MarshalSeries(want)
	if err != nil {
		return Unchanged, err
	}
	sum := sha1.Sum(data)
	hash := hex.EncodeToString(sum[:])
	// The hash goes into the database before the file appears, so a scan that sees the new file in
	// between knows it is ours.
	if err := db.Exec(ctx, w.DB, `UPDATE series SET nfo_hash = ? WHERE id = ?`, hash, s.id); err != nil {
		return Unchanged, err
	}
	p := filepath.Join(dir, nfo.SeriesFile)
	if err := nfo.WriteAtomic(p, data); err != nil {
		return Unchanged, err
	}
	st, err := os.Stat(p)
	if err != nil {
		return Wrote, err
	}
	if err := db.Exec(ctx, w.DB, `UPDATE series SET nfo_mtime = ?, nfo_hash = ? WHERE id = ?`, st.ModTime().UnixNano(), hash, s.id); err != nil {
		return Wrote, err
	}
	w.log().Info("writeback: series.nfo updated", "series", s.id, "path", p)
	return Wrote, nil
}

// seriesEqual compares what two series.nfo say, ignoring layout, the order of genres, tags, IDs and
// locks, and the case of provider names.
func seriesEqual(a, b *nfo.Series) bool {
	n := func(s *nfo.Series) nfo.Series {
		c := *s
		c.XMLName = b.XMLName
		trim := func(p *string) { *p = strings.TrimSpace(*p) }
		for _, p := range []*string{&c.Title, &c.SortTitle, &c.OriginalTitle, &c.Kind, &c.Status, &c.Publisher,
			&c.Language, &c.ReadingDirection, &c.AgeRating, &c.Summary} {
			trim(p)
		}
		c.Authors = trimAll(c.Authors, false)
		c.Genres = trimAll(c.Genres, true)
		c.Tags = trimAll(c.Tags, true)
		c.Locked = trimAll(c.Locked, true)
		c.IDs = nil
		for _, id := range s.IDs {
			c.IDs = append(c.IDs, nfo.ProviderID{Type: strings.ToLower(strings.TrimSpace(id.Type)), Value: strings.TrimSpace(id.Value)})
		}
		slices.SortFunc(c.IDs, func(x, y nfo.ProviderID) int { return strings.Compare(x.Type, y.Type) })
		c.Extra = nil
		return c
	}
	x, y := n(a), n(b)
	return reflect.DeepEqual(x, y)
}

// trimAll trims the entries and drops empty ones; with sorted the order does not matter.
func trimAll(in []string, sorted bool) []string {
	var out []string
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	if sorted {
		slices.Sort(out)
	}
	return out
}

// writeAuthorNFO keeps author.nfo of the author folder of a book library (the first folder of the
// series' folder) up to date.
func (w *Writer) writeAuthorNFO(ctx context.Context, s *seriesRow) (Outcome, error) {
	i := strings.Index(s.key, "/")
	if i <= 0 || strings.HasPrefix(s.key, "meta:") || strings.HasPrefix(s.key, "file:") {
		return Unchanged, nil
	}
	// The author folder is the series folder minus the rest of the key; with several library folders it
	// is the one the series was found in.
	dir := filepath.Join(s.root, filepath.FromSlash(s.key[:i]))
	if s.folder.Valid {
		dir = s.folder.String
		for range strings.Count(s.key, "/") {
			dir = filepath.Dir(dir)
		}
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return Unchanged, nil
	}
	w.nfoMu.Lock()
	defer w.nfoMu.Unlock()

	cur, _, err := nfo.ReadAuthorRaw(dir)
	if err != nil {
		return Unchanged, skip("author.nfo is not valid XML, left as it is")
	}
	name := s.key[:i]
	if cur != nil && strings.TrimSpace(cur.Name) != "" {
		name = strings.TrimSpace(cur.Name)
	}
	// The author may have been renamed or merged since the NFO was written: any of its spellings finds it, and the
	// NFO is then written under the name it has now.
	id, found, err := library.ResolveAuthor(ctx, w.DB, name)
	if err != nil {
		return Unchanged, err
	}
	if !found {
		return Unchanged, nil
	}
	var sortName, bio, born, died, site sql.NullString
	if err = w.DB.QueryRowContext(ctx, `SELECT name, sort_name, biography, born, died, website FROM authors WHERE id = ?`, id).
		Scan(&name, &sortName, &bio, &born, &died, &site); err != nil {
		return Unchanged, err
	}

	want := &nfo.Author{Name: name}
	if cur != nil {
		c := *cur
		want = &c
		want.Name = name // the name the author has now
	}
	if sn := strings.TrimSpace(sortName.String); sn != "" && (sn != library.SortName(name) || want.SortName != "") {
		want.SortName = sn
	}
	set := func(dst *string, v sql.NullString) {
		if v := strings.TrimSpace(v.String); v != "" {
			*dst = v
		}
	}
	set(&want.Biography, bio)
	set(&want.Born, born)
	set(&want.Died, died)
	set(&want.Website, site)

	if cur == nil {
		// A bare name and sort name are what the folder says already.
		if want.SortName == "" && want.Biography == "" && want.Born == "" && want.Died == "" && want.Website == "" {
			return Unchanged, nil
		}
	} else if authorEqual(cur, want) {
		return Unchanged, nil
	}
	data, err := nfo.MarshalAuthor(want)
	if err != nil {
		return Unchanged, err
	}
	p := filepath.Join(dir, nfo.AuthorFile)
	if err := nfo.WriteAtomic(p, data); err != nil {
		return Unchanged, err
	}
	if st, err := os.Stat(p); err == nil {
		_ = db.Exec(ctx, w.DB, `UPDATE authors SET nfo_mtime = ? WHERE id = ?`, st.ModTime().UnixNano(), id)
	}
	w.log().Info("writeback: author.nfo updated", "author", name, "path", p)
	return Wrote, nil
}

func authorEqual(a, b *nfo.Author) bool {
	n := func(x *nfo.Author) nfo.Author {
		c := *x
		for _, p := range []*string{&c.Name, &c.SortName, &c.Born, &c.Died, &c.Biography, &c.Website} {
			*p = strings.TrimSpace(*p)
		}
		c.Locked = trimAll(c.Locked, true)
		c.IDs = slices.Clone(c.IDs)
		slices.SortFunc(c.IDs, func(x, y nfo.ProviderID) int { return strings.Compare(x.Type, y.Type) })
		c.Extra = nil
		return c
	}
	x, y := n(a), n(b)
	return reflect.DeepEqual(x, y)
}
