package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

// Thresholds of the renumbering by title. A book is only moved to another volume number when its title
// matches that volume's title almost exactly and no other volume comes close.
const (
	renumberMinScore = 0.92
	renumberMargin   = 0.08
)

// Renumbering is one book whose volume number was changed to the one the providers give its title.
type Renumbering struct {
	BookID   int64    `json:"book_id"`
	Title    string   `json:"title"`
	From     *float64 `json:"from"` // nil: the book had no number
	To       float64  `json:"to"`
	Provider string   `json:"provider"`
}

// renumberBook is a book of the series with what the plan needs to know about it.
type renumberBook struct {
	id       int64
	title    string
	number   sql.NullFloat64
	variants []string // the title without series name and volume marker, per reading of its number
}

// planRenumber matches the books of a series to the volumes the providers know by title and returns
// the books whose number differs from the volume with the clearly matching title. vols are the known
// volumes (titles already cleaned by CleanVolumeTitle); lookups (series_volume_lookups) add their
// titles per number. Only confident moves are planned: similarity of at least renumberMinScore, the
// best volume ahead of the second by renumberMargin, one book per volume, and the target number not
// held by a book that stays. Books with a generic title, a manually set or locked number, or a series
// the person chose (series_manual) are never moved.
func planRenumber(ctx context.Context, q db.Queryer, seriesID int64, vols []knownVolume) ([]Renumbering, error) {
	if len(vols) == 0 {
		return nil, nil
	}
	var own, alt, orig sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT title, alt_titles, original_title FROM series WHERE id = ?`, seriesID).Scan(&own, &alt, &orig); err != nil {
		return nil, err
	}
	names := []string{own.String, orig.String}
	if alt.Valid {
		var list []string
		if json.Unmarshal([]byte(alt.String), &list) == nil {
			names = append(names, list...)
		}
	}

	// Titles per volume number: the stored one and the localized lookup.
	volTitles := map[float64][]string{}
	var numbers []float64
	provider := map[float64]string{}
	for _, v := range vols {
		numbers = append(numbers, v.number)
		provider[v.number] = v.provider
		if v.title != "" {
			volTitles[v.number] = append(volTitles[v.number], v.title)
		}
	}
	rows, err := q.QueryContext(ctx, `SELECT number, title FROM series_volume_lookups WHERE series_id = ? AND title <> ''`, seriesID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var n float64
		var t string
		if err := rows.Scan(&n, &t); err != nil {
			rows.Close()
			return nil, err
		}
		if _, known := provider[n]; !known {
			continue
		}
		if c := CleanVolumeTitle(t, n, names...); c != "" && !slices.Contains(volTitles[n], c) {
			volTitles[n] = append(volTitles[n], c)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	// Books, and which of them must not be touched.
	locked := map[int64]bool{}
	rows, err = q.QueryContext(ctx, `
		SELECT l.book_id, l.field FROM book_locked_fields l JOIN books b ON b.id = l.book_id WHERE b.series_id = ?`, seriesID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var f string
		if err := rows.Scan(&id, &f); err != nil {
			rows.Close()
			return nil, err
		}
		if NormalizeField(f) == FieldNumber {
			locked[id] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	rows, err = q.QueryContext(ctx, `
		SELECT b.id, b.title, b.number, b.series_manual,
		       EXISTS (SELECT 1 FROM metadata_field_sources o WHERE o.target_type = 'book' AND o.target_id = b.id
		               AND o.field = 'number' AND o.kind <> 'provider')
		FROM books b WHERE b.series_id = ? ORDER BY b.id`, seriesID)
	if err != nil {
		return nil, err
	}
	var books []renumberBook
	for rows.Next() {
		var b renumberBook
		var manual, pinned bool
		if err := rows.Scan(&b.id, &b.title, &b.number, &manual, &pinned); err != nil {
			rows.Close()
			return nil, err
		}
		b.variants = bookTitleVariants(b, names, numbers)
		if manual || pinned || locked[b.id] {
			b.variants = nil // stays where it is, but still counts as an occupant of its number
		}
		books = append(books, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	score := func(b renumberBook, n float64) float64 {
		best := 0.0
		for _, bt := range b.variants {
			for _, vt := range volTitles[n] {
				best = max(best, TitleSimilarity(bt, vt))
			}
		}
		return best
	}
	type move struct {
		book  int
		to    float64
		score float64
	}
	var moves []move
	for i, b := range books {
		if len(b.variants) == 0 {
			continue
		}
		bestN, best, second := 0.0, 0.0, 0.0
		for _, n := range numbers {
			sc := score(b, n)
			switch {
			case sc > best:
				second, best, bestN = best, sc, n
			case sc > second:
				second = sc
			}
		}
		if best < renumberMinScore || best-second < renumberMargin {
			continue
		}
		if b.number.Valid && b.number.Float64 == bestN {
			continue
		}
		moves = append(moves, move{i, bestN, best})
	}

	// One book per volume: the clearly best claimant wins, otherwise nobody moves there.
	byTarget := map[float64][]move{}
	for _, m := range moves {
		byTarget[m.to] = append(byTarget[m.to], m)
	}
	var kept []move
	for _, ms := range byTarget {
		slices.SortFunc(ms, func(a, b move) int {
			switch {
			case a.score > b.score:
				return -1
			case a.score < b.score:
				return 1
			}
			return 0
		})
		if len(ms) == 1 || ms[0].score-ms[1].score >= renumberMargin {
			kept = append(kept, ms[0])
		}
	}
	// A book already at the target number that stays there blocks the move. A book that moves away
	// frees its number; repeat until no move is dropped.
	for changed := true; changed; {
		changed = false
		moving := map[int]bool{}
		for _, m := range kept {
			moving[m.book] = true
		}
		for i := 0; i < len(kept); i++ {
			m := kept[i]
			blocked := false
			for j, o := range books {
				if j != m.book && !moving[j] && o.number.Valid && o.number.Float64 == m.to {
					blocked = true
					break
				}
			}
			if blocked {
				kept = slices.Delete(kept, i, i+1)
				changed = true
				break
			}
		}
	}
	slices.SortFunc(kept, func(a, b move) int { return int(books[a.book].id - books[b.book].id) })
	var out []Renumbering
	for _, m := range kept {
		b := books[m.book]
		r := Renumbering{BookID: b.id, Title: b.title, To: m.to, Provider: provider[m.to]}
		if b.number.Valid {
			f := b.number.Float64
			r.From = &f
		}
		out = append(out, r)
	}
	return out, nil
}

// bookTitleVariants gives the comparable forms of a book's title: without the series name and the
// volume marker, once for the number stored, once for the number the title itself shows and once for
// every volume number of the providers ("Panem 4: Title" on a book stored as 0). A generic title ("Band 1") gives none.
func bookTitleVariants(b renumberBook, names []string, volumes []float64) []string {
	var nums []float64
	if b.number.Valid {
		nums = append(nums, b.number.Float64)
	}
	if v := ParseTitle(b.title).Volume; v != nil && !slices.Contains(nums, *v) {
		nums = append(nums, *v)
	}
	for _, n := range volumes {
		if !slices.Contains(nums, n) {
			nums = append(nums, n) // the title may show the number the provider uses, not the stored one
		}
	}
	var out []string
	for _, n := range nums {
		c := CleanVolumeTitle(b.title, n, names...)
		if utf8.RuneCountInString(NormalizeTitle(c)) < 3 || slices.Contains(out, c) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// applyRenumbering writes the planned numbers in the caller's transaction. The number is stored as
// written by the provider (metadata_field_sources, kind provider): the scanner leaves such numbers
// alone, and a later run may correct them again, but a person's choice (manual) is never replaced.
// A book whose number or series changed since the plan is skipped. It returns the books moved.
func applyRenumbering(ctx context.Context, tx db.Queryer, seriesID int64, plan []Renumbering) ([]Renumbering, error) {
	var done []Renumbering
	for _, r := range plan {
		res, err := tx.ExecContext(ctx, `
			UPDATE books SET number = ?, updated_at = datetime('now')
			WHERE id = ? AND series_id = ? AND number IS ? AND series_manual = 0
			  AND NOT EXISTS (SELECT 1 FROM metadata_field_sources WHERE target_type = 'book' AND target_id = books.id
			                  AND field = 'number' AND kind <> 'provider')
			  AND NOT EXISTS (SELECT 1 FROM book_locked_fields WHERE book_id = books.id AND field IN ('number', 'index', 'series_index'))`,
			r.To, r.BookID, seriesID, r.From)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES ('book', ?, 'number', ?, 'provider')
			ON CONFLICT (target_type, target_id, field) DO UPDATE SET provider = excluded.provider, kind = 'provider'`,
			r.BookID, r.Provider); err != nil {
			return nil, err
		}
		done = append(done, r)
	}
	return done, nil
}

// renumberAfterLookup runs the renumbering once the localized volume titles are stored (they are what a
// German edition's titles are compared with), and queues the write-back of the books it moved.
func (s *Service) renumberAfterLookup(ctx context.Context, seriesID int64) error {
	vols, err := loadKnownVolumes(ctx, s.DB, seriesID)
	if err != nil {
		return err
	}
	plan, err := planRenumber(ctx, s.DB, seriesID, vols)
	if err != nil || len(plan) == 0 {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	done, err := applyRenumbering(ctx, tx, seriesID, plan)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.logRenumbered(seriesID, done)
	if len(done) > 0 {
		return s.QueueWriteback(ctx, Target{TargetSeries, seriesID})
	}
	return nil
}

// loadKnownVolumes reads series_known_volumes.
func loadKnownVolumes(ctx context.Context, q db.Queryer, seriesID int64) ([]knownVolume, error) {
	rows, err := q.QueryContext(ctx, `SELECT number, COALESCE(release_date, ''), COALESCE(provider, ''), COALESCE(title, ''), COALESCE(language, ''), COALESCE(author, '')
		FROM series_known_volumes WHERE series_id = ? ORDER BY number`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []knownVolume
	for rows.Next() {
		var k knownVolume
		if err := rows.Scan(&k.number, &k.date, &k.provider, &k.title, &k.lang, &k.author); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Service) logRenumbered(seriesID int64, done []Renumbering) {
	for _, r := range done {
		from := "none"
		if r.From != nil {
			from = fmt.Sprint(*r.From)
		}
		s.log().Info("metadata: volume renumbered by title", "series", seriesID, "book", r.BookID,
			"title", strings.TrimSpace(r.Title), "from", from, "to", r.To, "provider", r.Provider)
	}
}
