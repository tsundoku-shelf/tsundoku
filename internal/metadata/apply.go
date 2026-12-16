package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// queryer is what *sql.DB and *sql.Tx have in common.
type queryer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// localCover is the value of Fields.Cover for a cover that did not come from a provider.
const localCover = "local"

// ErrTargetGone means the series or book was deleted meanwhile.
var ErrTargetGone = errors.New("series or book no longer exists")

// seriesFieldColumns and bookFieldColumns map scalar fields to columns.
var seriesFieldColumns = map[Field]string{
	FieldTitle: "title", FieldSortTitle: "sort_title", FieldOriginalTitle: "original_title",
	FieldSummary: "summary", FieldPublisher: "publisher", FieldYear: "year", FieldLanguage: "language",
	FieldAgeRating: "age_rating", FieldStatus: "status", FieldTotalVolumes: "total_volumes",
}

var bookFieldColumns = map[Field]string{
	FieldTitle: "title", FieldSummary: "summary", FieldPublisher: "publisher", FieldReleaseDate: "release_date",
	FieldYear: "year", FieldLanguage: "language", FieldAgeRating: "age_rating", FieldISBN: "isbn",
	FieldPageCount: "page_count", FieldNumber: "number",
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

// entryState is what a merge needs to know about one series or book.
type entryState struct {
	Current Fields
	Owners  map[Field]string // fields written by a provider (kind "provider")
	// Kinds tells for fields with a non-provider row ("nfo", "manual", "pick", "keep") where the value
	// came from. They are local like fields without a row, so the merge does not look at them; the
	// merge also leaves "pick" and "keep" fields alone when they are empty (see Kept).
	Kinds map[Field]string
	// RowProviders is the provider column of those rows: the provider of a pick, the previous owner of a keep.
	RowProviders map[Field]string
	Locked       map[Field]bool
}

// kept lists the fields a person decided about: picked from a provider or kept as they are.
func (st *entryState) kept() map[Field]bool {
	var out map[Field]bool
	for f, k := range st.Kinds {
		if k == KindPick || k == KindKeep {
			if out == nil {
				out = map[Field]bool{}
			}
			out[f] = true
		}
	}
	return out
}

// loadState reads the current values, who wrote them, and the locked fields.
func loadState(ctx context.Context, q queryer, t Target) (entryState, error) {
	st := entryState{Owners: map[Field]string{}, Kinds: map[Field]string{}, RowProviders: map[Field]string{}, Locked: map[Field]bool{}}
	rows, err := q.QueryContext(ctx, `SELECT field, provider, kind FROM metadata_field_sources WHERE target_type = ? AND target_id = ?`,
		string(t.Type), t.ID)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var f, p, kind string
		if err := rows.Scan(&f, &p, &kind); err != nil {
			rows.Close()
			return st, err
		}
		if kind == "provider" {
			st.Owners[Field(f)] = p
		} else {
			st.Kinds[Field(f)] = kind
			st.RowProviders[Field(f)] = p
		}
	}
	if err := rows.Close(); err != nil {
		return st, err
	}
	lockTable, idCol := "series_locked_fields", "series_id"
	if t.Type == TargetBook {
		lockTable, idCol = "book_locked_fields", "book_id"
	}
	rows, err = q.QueryContext(ctx, `SELECT field FROM `+lockTable+` WHERE `+idCol+` = ?`, t.ID)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			rows.Close()
			return st, err
		}
		st.Locked[NormalizeField(f)] = true
	}
	if err := rows.Close(); err != nil {
		return st, err
	}
	if t.Type == TargetSeries {
		st.Current, err = loadSeriesFields(ctx, q, t.ID, st.Owners)
	} else {
		st.Current, err = loadBookFields(ctx, q, t.ID, st.Owners)
	}
	return st, err
}

func loadSeriesFields(ctx context.Context, q queryer, id int64, owners map[Field]string) (Fields, error) {
	var f Fields
	var sortT, orig, alt, summary, publisher, lang, age, status, authorName, coverURL sql.NullString
	var year, total, coverMtime sql.NullInt64
	var booksWithCover, manualCover int
	err := q.QueryRowContext(ctx, `
		SELECT s.title, s.sort_title, s.original_title, s.alt_titles, s.summary, s.publisher, s.year, s.language,
		       s.age_rating, s.status, s.total_volumes, a.name, s.cover_url, s.cover_mtime,
		       EXISTS (SELECT 1 FROM books b WHERE b.series_id = s.id AND b.has_cover = 1),
		       EXISTS (SELECT 1 FROM metadata_field_sources o WHERE o.target_type = 'series' AND o.target_id = s.id
		               AND o.field = 'cover' AND o.kind NOT IN ('provider', 'keep'))
		FROM series s LEFT JOIN authors a ON a.id = s.author_id WHERE s.id = ?`, id).
		Scan(&f.Title, &sortT, &orig, &alt, &summary, &publisher, &year, &lang, &age, &status, &total,
			&authorName, &coverURL, &coverMtime, &booksWithCover, &manualCover)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrTargetGone
	}
	if err != nil {
		return f, err
	}
	f.SortTitle, f.OriginalTitle, f.Summary, f.Publisher = sortT.String, orig.String, summary.String, publisher.String
	f.Language, f.AgeRating, f.Status = lang.String, age.String, status.String
	f.Year, f.TotalVolumes = int(year.Int64), int(total.Int64)
	if alt.String != "" {
		_ = json.Unmarshal([]byte(alt.String), &f.AltTitles)
	}
	switch {
	case owners[FieldCover] != "" && coverURL.String != "":
		f.Cover = coverURL.String
	case coverMtime.Valid || booksWithCover == 1 || manualCover == 1:
		f.Cover = localCover
	}

	rows, err := q.QueryContext(ctx, `SELECT kind, value FROM series_tags WHERE series_id = ? ORDER BY rowid`, id)
	if err != nil {
		return f, err
	}
	for rows.Next() {
		var kind, v string
		if err := rows.Scan(&kind, &v); err != nil {
			rows.Close()
			return f, err
		}
		if kind == "genre" {
			f.Genres = append(f.Genres, v)
		} else {
			f.Tags = append(f.Tags, v)
		}
	}
	if err := rows.Close(); err != nil {
		return f, err
	}
	rows, err = q.QueryContext(ctx, `
		SELECT a.name, sa.role FROM series_authors sa JOIN authors a ON a.id = sa.author_id
		WHERE sa.series_id = ? ORDER BY sa.rowid`, id)
	if err != nil {
		return f, err
	}
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.Name, &p.Role); err != nil {
			rows.Close()
			return f, err
		}
		f.Authors = append(f.Authors, p)
	}
	if err := rows.Close(); err != nil {
		return f, err
	}
	if len(f.Authors) == 0 && authorName.String != "" {
		f.Authors = []Person{{Name: authorName.String, Role: RoleAuthor}}
	}
	return f, nil
}

func loadBookFields(ctx context.Context, q queryer, id int64, owners map[Field]string) (Fields, error) {
	var f Fields
	var summary, release, publisher, lang, isbn, age, coverURL sql.NullString
	var year, pages sql.NullInt64
	var number sql.NullFloat64
	var hasCover bool
	err := q.QueryRowContext(ctx, `
		SELECT title, summary, release_date, publisher, year, language, isbn, age_rating, page_count, number,
		       has_cover, cover_url FROM books WHERE id = ?`, id).
		Scan(&f.Title, &summary, &release, &publisher, &year, &lang, &isbn, &age, &pages, &number, &hasCover, &coverURL)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrTargetGone
	}
	if err != nil {
		return f, err
	}
	f.Summary, f.ReleaseDate, f.Publisher = summary.String, release.String, publisher.String
	f.Year, f.Language, f.ISBN, f.AgeRating = int(year.Int64), lang.String, isbn.String, age.String
	f.PageCount = int(pages.Int64)
	if number.Valid {
		f.Number = &number.Float64
	}
	if hasCover {
		f.Cover = localCover
		if owners[FieldCover] != "" && coverURL.String != "" {
			f.Cover = coverURL.String
		}
	}
	rows, err := q.QueryContext(ctx, `
		SELECT a.name, ba.role FROM book_authors ba JOIN authors a ON a.id = ba.author_id
		WHERE ba.book_id = ? ORDER BY ba.rowid`, id)
	if err != nil {
		return f, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.Name, &p.Role); err != nil {
			return f, err
		}
		f.Authors = append(f.Authors, p)
	}
	return f, rows.Err()
}

// entry is one series or book to update with the values of several providers.
type entry struct {
	Target  Target
	Fields  []Field  // fields to consider
	Sources []Source // in priority order
	// PreferPlot is the setting prefer_plot_summaries.
	PreferPlot bool
}

// merge computes what would change for the entry.
func (e *entry) merge(ctx context.Context, q queryer) (entryState, MergeResult, error) {
	st, err := loadState(ctx, q, e.Target)
	if err != nil {
		return st, MergeResult{}, err
	}
	return st, Merge(MergeInput{Current: st.Current, Owners: st.Owners, Locked: st.Locked, Kept: st.kept(),
		Providers: e.Sources, Fields: e.Fields, PreferPlot: e.PreferPlot}), nil
}

// coverImages is a downloaded cover: the thumbnail for the UI and the image as delivered, which is
// what gets written into EPUB files.
type coverImages struct{ Thumb, Orig []byte }

// write stores the merged values. thumb is the cover image if the cover is among the changes; it is
// a JPEG thumbnail ready to be saved. The caller commits.
func (s *Service) write(ctx context.Context, tx queryer, e *entry, res MergeResult, thumb map[string]coverImages) error {
	t := e.Target
	var sets []string
	var args []any
	cols := seriesFieldColumns
	if t.Type == TargetBook {
		cols = bookFieldColumns
	}
	changed := res.Changed[:0:0]
	for _, f := range res.Changed {
		if f == FieldCover && thumb[res.Values.Cover].Thumb == nil {
			delete(res.Owners, f) // download failed: keep what is there
			continue
		}
		changed = append(changed, f)
		if col, ok := cols[f]; ok {
			sets = append(sets, col+" = ?")
			switch f {
			case FieldYear:
				args = append(args, nullInt(res.Values.Year))
			case FieldTotalVolumes:
				args = append(args, nullInt(res.Values.TotalVolumes))
			case FieldPageCount:
				args = append(args, nullInt(res.Values.PageCount))
			case FieldNumber:
				args = append(args, res.Values.Number)
			default:
				args = append(args, nullStr(fieldString(&res.Values, f)))
			}
		}
	}
	table := "series"
	if t.Type == TargetBook {
		table = "books"
	}
	for _, f := range changed {
		switch f {
		case FieldAltTitles:
			js, _ := json.Marshal(res.Values.AltTitles)
			sets = append(sets, "alt_titles = ?")
			args = append(args, string(js))
		case FieldCover:
			sets = append(sets, "cover_url = ?")
			args = append(args, res.Values.Cover)
			if t.Type == TargetBook {
				sets = append(sets, "has_cover = 1", "cover_color = ?")
				args = append(args, media.DominantColor(thumb[res.Values.Cover].Thumb))
			}
		}
	}
	if len(sets) > 0 {
		q := `UPDATE ` + table + ` SET ` + strings.Join(sets, ", ")
		if t.Type == TargetBook {
			q += `, updated_at = datetime('now')`
		}
		if _, err := tx.ExecContext(ctx, q+` WHERE id = ?`, append(args, t.ID)...); err != nil {
			return err
		}
	}
	for _, f := range changed {
		var err error
		switch f {
		case FieldGenres:
			err = replaceTags(ctx, tx, t.ID, "genre", res.Values.Genres)
		case FieldTags:
			err = replaceTags(ctx, tx, t.ID, "tag", res.Values.Tags)
		case FieldAuthors:
			err = s.replaceAuthors(ctx, tx, t, res.Values.Authors)
		case FieldCover:
			dst := library.BookCoverPath(s.DataDir, t.ID)
			if t.Type == TargetSeries {
				dst = library.SeriesCoverPath(s.DataDir, t.ID)
			}
			err = media.WriteFileAtomic(dst, thumb[res.Values.Cover].Thumb)
			if err == nil && t.Type == TargetBook {
				err = storeOriginalCover(s.DataDir, t.ID, thumb[res.Values.Cover].Orig)
			}
		}
		if err != nil {
			return fmt.Errorf("write %s: %w", f, err)
		}
	}
	for f, p := range res.Owners {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES (?, ?, ?, ?, 'provider')
			ON CONFLICT (target_type, target_id, field) DO UPDATE SET provider = excluded.provider, kind = 'provider'`,
			string(t.Type), t.ID, string(f), p); err != nil {
			return err
		}
	}
	return nil
}

func fieldString(f *Fields, field Field) string {
	switch field {
	case FieldTitle:
		return f.Title
	case FieldSortTitle:
		return f.SortTitle
	case FieldOriginalTitle:
		return f.OriginalTitle
	case FieldSummary:
		return f.Summary
	case FieldPublisher:
		return f.Publisher
	case FieldReleaseDate:
		return f.ReleaseDate
	case FieldLanguage:
		return f.Language
	case FieldAgeRating:
		return f.AgeRating
	case FieldStatus:
		return f.Status
	case FieldISBN:
		return f.ISBN
	}
	return ""
}

func replaceTags(ctx context.Context, tx queryer, seriesID int64, kind string, values []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM series_tags WHERE series_id = ? AND kind = ?`, seriesID, kind); err != nil {
		return err
	}
	for _, v := range values {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO series_tags (series_id, kind, value) VALUES (?, ?, ?)`,
			seriesID, kind, v); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) replaceAuthors(ctx context.Context, tx queryer, t Target, people []Person) error {
	table, col := "book_authors", "book_id"
	if t.Type == TargetSeries {
		table, col = "series_authors", "series_id"
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+col+` = ?`, t.ID); err != nil {
		return err
	}
	for i, p := range people {
		aid, err := library.FindOrCreateAuthor(ctx, tx, p.Name)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO `+table+` (`+col+`, author_id, role) VALUES (?, ?, ?)`,
			t.ID, aid, p.Role); err != nil {
			return err
		}
		if i == 0 && t.Type == TargetSeries {
			if _, err := tx.ExecContext(ctx, `UPDATE series SET author_id = ? WHERE id = ?`, aid, t.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// MatchState is the stored match of one entry with one provider.
type MatchState struct {
	Provider   string      `json:"provider"`
	ExternalID string      `json:"external_id,omitempty"`
	Score      float64     `json:"score"`
	Status     string      `json:"status"`
	Candidates []Candidate `json:"candidates,omitempty"`
	MatchedAt  string      `json:"matched_at,omitempty"`
}

// loadMatches returns the matches of an entry by provider.
func loadMatches(ctx context.Context, q queryer, t Target) (map[string]MatchState, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT provider, external_id, score, status, candidates, matched_at FROM metadata_matches
		WHERE target_type = ? AND target_id = ?`, string(t.Type), t.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]MatchState{}
	for rows.Next() {
		var m MatchState
		var ext, cands, at sql.NullString
		var score sql.NullFloat64
		if err := rows.Scan(&m.Provider, &ext, &score, &m.Status, &cands, &at); err != nil {
			return nil, err
		}
		m.ExternalID, m.Score, m.MatchedAt = ext.String, score.Float64, at.String
		if cands.String != "" {
			_ = json.Unmarshal([]byte(cands.String), &m.Candidates)
		}
		out[m.Provider] = m
	}
	return out, rows.Err()
}

// Bounds of the candidates kept with a match.
const (
	maxStoredCandidates = 5
	maxStoredSummary    = 300 // runes
)

// storableCandidates is the list of candidates that is kept with a match: the best few, without
// the volume lists of details, with a short summary. Pending matches wait for review with them;
// decided ones keep them for the match corpus (see Corpus).
func storableCandidates(in []Candidate) []Candidate {
	out := make([]Candidate, 0, min(len(in), maxStoredCandidates))
	for _, c := range in[:min(len(in), maxStoredCandidates)] {
		c.Volumes = nil
		if r := []rune(c.Summary); len(r) > maxStoredSummary {
			c.Summary = strings.TrimSpace(string(r[:maxStoredSummary])) + "…"
		}
		out = append(out, c)
	}
	return out
}

// saveMatch stores the match of an entry with a provider.
func saveMatch(ctx context.Context, q queryer, t Target, libID int64, m MatchState) error {
	var cands any
	if len(m.Candidates) > 0 && m.Status != MatchNone {
		b, err := json.Marshal(storableCandidates(m.Candidates))
		if err != nil {
			return err
		}
		cands = string(b)
	}
	matchedAt := "NULL"
	if m.Status == MatchAuto || m.Status == MatchConfirmed {
		matchedAt = "datetime('now')"
	}
	_, err := q.ExecContext(ctx, `
		INSERT INTO metadata_matches (target_type, target_id, provider, library_id, external_id, score, status,
		                              candidates, matched_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, `+matchedAt+`, datetime('now'))
		ON CONFLICT (target_type, target_id, provider) DO UPDATE SET
			external_id = excluded.external_id, score = excluded.score, status = excluded.status,
			candidates = excluded.candidates, matched_at = excluded.matched_at, updated_at = excluded.updated_at`,
		string(t.Type), t.ID, m.Provider, libID, nullStr(m.ExternalID), m.Score, m.Status, cands)
	return err
}

// providerIDTable returns table and key column of the provider IDs of a target type.
func providerIDTable(t TargetType) (table, col string) {
	if t == TargetBook {
		return "book_provider_ids", "book_id"
	}
	return "series_provider_ids", "series_id"
}

func loadProviderIDs(ctx context.Context, q queryer, t Target) (map[string]string, error) {
	table, col := providerIDTable(t.Type)
	rows, err := q.QueryContext(ctx, `SELECT provider, value FROM `+table+` WHERE `+col+` = ?`, t.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var p, v string
		if err := rows.Scan(&p, &v); err != nil {
			return nil, err
		}
		out[p] = v
	}
	return out, rows.Err()
}

// setProviderID stores an ID; with onlyIfMissing an existing value (e.g. from series.nfo) stays.
func setProviderID(ctx context.Context, q queryer, t Target, provider, value string, onlyIfMissing bool) error {
	table, col := providerIDTable(t.Type)
	verb := "INSERT OR REPLACE"
	if onlyIfMissing {
		verb = "INSERT OR IGNORE"
	}
	_, err := q.ExecContext(ctx, verb+` INTO `+table+` (`+col+`, provider, value) VALUES (?, ?, ?)`,
		t.ID, strings.ToLower(provider), value)
	return err
}

// storeOriginalCover keeps the cover in its original resolution for writing it into the book's file;
// without an image any older original goes (it belongs to a cover that is gone).
func storeOriginalCover(dataDir string, id int64, data []byte) error {
	p := library.BookOriginalCoverPath(dataDir, id)
	if len(data) == 0 {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return media.WriteFileAtomic(p, data)
}
