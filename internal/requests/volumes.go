package requests

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Stage 5: which volumes of a series are missing, requested or announced. See docs/requests.md.

// maxKnownTotal caps the volume count taken from the metadata, so a wrong "10000 volumes" cannot make a
// page list ten thousand gaps.
const maxKnownTotal = 1000

// KnownVolume is a volume a provider lists, with its release date where it has one.
type KnownVolume struct {
	Number float64
	Date   string // YYYY, YYYY-MM or YYYY-MM-DD; empty if unknown
}

// VolumeInfo is what the metadata says about the volumes of a series.
type VolumeInfo struct {
	// Total is series.total_volumes (0: unknown). The numbers 1..Total are known volumes.
	Total int
	// Known are the volumes the providers list, with dates.
	Known []KnownVolume
	// Titles are the cleaned titles of the known volumes by number; volumes without one are left out.
	Titles map[float64]string
	// Authors are the authors of the known volumes by number (joined with ", "), where a provider named
	// them. A volume's author may differ from the author of the series; volumes without one are left out.
	Authors map[float64]string
	// Sources are the providers the localized title or date of a volume came from (the extra lookup per
	// volume in the language of the series); volumes without one are left out.
	Sources map[float64]string
	// Hidden are the numbers staff hid (wrong provider volumes such as box sets): they are neither known nor
	// missing, not even as part of 1..Total.
	Hidden map[float64]bool
	// Added are the numbers staff added by hand: they count as known whatever the total says.
	Added map[float64]bool
	// ManualAuthors are the authors staff entered per volume (", "-separated); volumes without one are left out.
	// Authors already holds them in place of the providers' authors; ManualAuthors tells them apart.
	ManualAuthors map[float64]string
	// Finished is true when the metadata says the series is over. Only then are whole numbers beyond Total
	// extra volumes; for a running series the total may simply lag behind.
	Finished bool
	// Checked is true once a metadata job read the series from its providers, or a total is set.
	Checked bool
}

// HasInfo reports whether anything is known about the volumes at all.
func (v VolumeInfo) HasInfo() bool { return v.Checked || v.Total > 0 || len(v.Known) > 0 }

// VolumePlan is the result of PlanVolumes.
type VolumePlan struct {
	// Missing are released volumes that are neither in the library nor requested.
	Missing []float64
	// Announced are known volumes whose release date is still ahead, and that are not in the library.
	Announced []KnownVolume
	// Extras are known volumes outside the series proper (fractions such as 0.5 or 1.5, and, for a
	// finished series, numbers beyond the total) that are neither in the library nor requested, released
	// or not. They are never counted as missing and never requested automatically.
	Extras []KnownVolume
	// Released are all released known numbers, in the library or not (the watcher's baseline).
	Released []float64
}

// released tells whether a date lies in the past. A month or a year counts as released once it is over;
// a date in the running period is not released yet. No date means released (the provider lists the volume).
func released(date string, today time.Time) bool {
	if date == "" {
		return true
	}
	end, ok := PeriodEnd(date)
	if !ok {
		return true
	}
	day := today.UTC().Truncate(24 * time.Hour)
	if len(date) == 10 {
		return !end.After(day) // the day itself counts
	}
	return end.Before(day)
}

// PeriodEnd is the last day of the period a YYYY, YYYY-MM or YYYY-MM-DD date names.
func PeriodEnd(date string) (time.Time, bool) {
	switch len(date) {
	case 10:
		t, err := time.Parse("2006-01-02", date)
		return t, err == nil
	case 7:
		t, err := time.Parse("2006-01", date)
		return t.AddDate(0, 1, -1), err == nil
	case 4:
		t, err := time.Parse("2006", date)
		return t.AddDate(1, 0, -1), err == nil
	}
	return time.Time{}, false
}

// isExtra tells whether a known number lies outside the series proper: a fraction, or a whole number
// beyond the known total of a finished series.
func (v VolumeInfo) isExtra(n float64, total int, manual bool) bool {
	if n != math.Trunc(n) {
		return true
	}
	if manual {
		return false // a whole number added by hand is a volume of the series, whatever the total says
	}
	return total > 0 && v.Finished && n > float64(total)
}

// IsExtra tells whether a number lies outside the series proper (see VolumePlan.Extras).
func (v VolumeInfo) IsExtra(n float64) bool {
	return v.isExtra(n, min(max(v.Total, 0), maxKnownTotal), v.Added[n])
}

// PlanVolumes works out the gaps of a series. Known volumes are the whole numbers 1 to Total plus every
// volume the providers list: a listed volume without a date only counts if Total is unknown or it lies
// within it, so a cover list of another edition does not invent volumes. Numbers of zero or below are
// not volumes. owned are the numbers of the books in the library (books without a number are not
// passed); requested are the numbers with an active request. A decimal number such as 10.5 is known only
// when a provider lists it; it never follows from the total.
//
// Extra volumes (see VolumePlan.Extras) are listed apart from the gaps.
//
// Without a known total or list there are no gaps: guessing them from the numbers in the library would
// mislabel series numbered by chapter.
func PlanVolumes(info VolumeInfo, owned, requested []float64, today time.Time) VolumePlan {
	dates := map[float64]string{}
	manual := info.Added
	total := min(max(info.Total, 0), maxKnownTotal)
	for n := 1; n <= total; n++ {
		if !info.Hidden[float64(n)] {
			dates[float64(n)] = ""
		}
	}
	for _, k := range info.Known {
		if k.Number <= 0 || math.IsNaN(k.Number) || info.Hidden[k.Number] {
			continue
		}
		if manual[k.Number] {
			dates[k.Number] = k.Date
			continue
		}
		if _, ok := dates[k.Number]; ok {
			if k.Date != "" {
				dates[k.Number] = k.Date
			}
			continue
		}
		if info.Total == 0 || k.Date != "" {
			dates[k.Number] = k.Date
		}
	}
	nums := make([]float64, 0, len(dates))
	for n := range dates {
		nums = append(nums, n)
	}
	slices.Sort(nums)
	var plan VolumePlan
	for _, n := range nums {
		date := dates[n]
		if info.isExtra(n, total, manual[n]) {
			if released(date, today) {
				plan.Released = append(plan.Released, n)
			}
			if !slices.Contains(owned, n) && !slices.Contains(requested, n) {
				plan.Extras = append(plan.Extras, KnownVolume{Number: n, Date: date})
			}
			continue
		}
		if !released(date, today) {
			if !slices.Contains(owned, n) && !slices.Contains(requested, n) {
				plan.Announced = append(plan.Announced, KnownVolume{Number: n, Date: date})
			}
			continue
		}
		plan.Released = append(plan.Released, n)
		if !slices.Contains(owned, n) && !slices.Contains(requested, n) {
			plan.Missing = append(plan.Missing, n)
		}
	}
	return plan
}

// Baseline is the highest volume number that exists now: the highest in the library or among the
// released known volumes. The watcher fetches only volumes above it.
func (p VolumePlan) Baseline(owned []float64) float64 {
	b := 0.0
	for _, n := range owned {
		b = math.Max(b, n)
	}
	for _, n := range p.Released {
		b = math.Max(b, n)
	}
	return b
}

// SeriesVolumes is everything stored about the volumes of one series.
type SeriesVolumes struct {
	Info      VolumeInfo
	Owned     []float64
	Requested []*Request // active requests that name a volume
	CheckedAt string
	// Status is the series status from the metadata ("ongoing", "ended", ...); empty if unknown.
	Status string
	// MarkedComplete is set by staff: the series is complete as it stands, whatever the providers list.
	MarkedComplete bool
}

// SeriesRef is the series a request for missing volumes is filed for.
type SeriesRef struct {
	ID        int64
	LibraryID int64
	Media     metadata.MediaType
	Title     string
	Author    string
	Language  string
}

// Series loads the series a request for missing volumes is about, or ErrNotFound.
func (s *Store) Series(ctx context.Context, id int64) (*SeriesRef, error) {
	var ref SeriesRef
	var kind string
	var author, lang sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT s.id, s.library_id, l.kind, s.title, a.name, s.language
		FROM series s JOIN libraries l ON l.id = s.library_id LEFT JOIN authors a ON a.id = s.author_id WHERE s.id = ?`, id).
		Scan(&ref.ID, &ref.LibraryID, &kind, &ref.Title, &author, &lang)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	ref.Media, ref.Author, ref.Language = metadata.MediaType(kind), author.String, lang.String
	return &ref, err
}

// SeriesVolumes reads the volume information, the numbers in the library and the active requests of a series,
// with the hand-kept volume list (series_manual_volumes) laid over what the providers say.
func (s *Store) SeriesVolumes(ctx context.Context, seriesID int64) (*SeriesVolumes, error) {
	return s.oneSeriesVolumes(ctx, seriesID, true)
}

// ProviderVolumes is SeriesVolumes without the hand-kept list: what the providers and lookups say. The volume
// editor shows it next to the hand values.
func (s *Store) ProviderVolumes(ctx context.Context, seriesID int64) (*SeriesVolumes, error) {
	return s.oneSeriesVolumes(ctx, seriesID, false)
}

// SeriesVolumesBulk is SeriesVolumes for many series with a fixed number of queries. Unknown IDs are left out.
func (s *Store) SeriesVolumesBulk(ctx context.Context, ids []int64) (map[int64]*SeriesVolumes, error) {
	return s.loadSeriesVolumes(ctx, ids, true)
}

func (s *Store) oneSeriesVolumes(ctx context.Context, seriesID int64, manual bool) (*SeriesVolumes, error) {
	m, err := s.loadSeriesVolumes(ctx, []int64{seriesID}, manual)
	if err != nil {
		return nil, err
	}
	if m[seriesID] == nil {
		return nil, ErrNotFound
	}
	return m[seriesID], nil
}

// maxRequestsPerSeries bounds the active requests read per series, the newest first.
const maxRequestsPerSeries = 500

// loadSeriesVolumes is the one loader behind the single and the bulk reads: one query per table. The IDs are
// passed as one JSON array, so their number is not bound by SQLite's variable limit.
func (s *Store) loadSeriesVolumes(ctx context.Context, ids []int64, manual bool) (map[int64]*SeriesVolumes, error) {
	out := make(map[int64]*SeriesVolumes, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	const in = ` IN (SELECT value FROM json_each(?))`
	arg := string(list)

	err = s.eachRow(ctx, `SELECT id, total_volumes, volumes_checked_at, status, marked_complete FROM series WHERE id`+in, func(rows *sql.Rows) error {
		var id int64
		var total sql.NullInt64
		var checked, status sql.NullString
		v := &SeriesVolumes{}
		if err := rows.Scan(&id, &total, &checked, &status, &v.MarkedComplete); err != nil {
			return err
		}
		v.Info.Total, v.Info.Checked, v.CheckedAt, v.Status = int(total.Int64), checked.Valid, checked.String, status.String
		v.Info.Finished = v.Finished()
		out[id] = v
		return nil
	}, arg)
	if err != nil {
		return nil, err
	}
	err = s.eachRow(ctx, `SELECT series_id, number, release_date, title, author FROM series_known_volumes
		WHERE series_id`+in+` ORDER BY series_id, number`, func(rows *sql.Rows) error {
		var id int64
		var k KnownVolume
		var title, author string
		if err := rows.Scan(&id, &k.Number, &k.Date, &title, &author); err != nil {
			return err
		}
		if v := out[id]; v != nil {
			v.addKnown(k, title, author)
		}
		return nil
	}, arg)
	if err != nil {
		return nil, err
	}
	err = s.eachRow(ctx, `SELECT series_id, number, title, release_date, provider, author FROM series_volume_lookups
		WHERE series_id`+in+` AND provider <> '' ORDER BY series_id, number`, func(rows *sql.Rows) error {
		var id int64
		var l volumeLookup
		if err := rows.Scan(&id, &l.number, &l.title, &l.date, &l.provider, &l.author); err != nil {
			return err
		}
		if v := out[id]; v != nil {
			v.applyLookup(l)
		}
		return nil
	}, arg)
	if err != nil {
		return nil, err
	}
	if manual {
		hand := map[int64][]ManualVolume{}
		err = s.eachRow(ctx, `SELECT series_id, number, title, author, release_date, hidden, added FROM series_manual_volumes
			WHERE series_id`+in+` ORDER BY series_id, number`, func(rows *sql.Rows) error {
			var id int64
			var m ManualVolume
			if err := rows.Scan(&id, &m.Number, &m.Title, &m.Author, &m.Date, &m.Hidden, &m.Added); err != nil {
				return err
			}
			hand[id] = append(hand[id], m)
			return nil
		}, arg)
		if err != nil {
			return nil, err
		}
		for id, v := range out {
			v.applyManual(hand[id])
		}
	}
	err = s.eachRow(ctx, `SELECT DISTINCT series_id, number FROM books
		WHERE series_id`+in+` AND number IS NOT NULL ORDER BY series_id, number`, func(rows *sql.Rows) error {
		var id int64
		var n float64
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		if v := out[id]; v != nil {
			v.Owned = append(v.Owned, n)
		}
		return nil
	}, arg)
	if err != nil {
		return nil, err
	}
	err = s.eachRow(ctx, `SELECT `+requestCols+requestFrom+` WHERE r.series_id`+in+` AND r.volume IS NOT NULL AND r.status IN `+
		placeholders(len(Active))+` ORDER BY r.id DESC`, func(rows *sql.Rows) error {
		r, err := scanRequest(rows)
		if err != nil {
			return err
		}
		if r.SeriesID == nil {
			return nil
		}
		if v := out[*r.SeriesID]; v != nil && len(v.Requested) < maxRequestsPerSeries {
			v.Requested = append(v.Requested, r)
		}
		return nil
	}, append([]any{arg}, statusArgs(Active)...)...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// eachRow runs a query, calls fn for every row and closes the rows.
func (s *Store) eachRow(ctx context.Context, q string, fn func(*sql.Rows) error, args ...any) error {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// addKnown adds a volume the providers list.
func (v *SeriesVolumes) addKnown(k KnownVolume, title, author string) {
	v.Info.Known = append(v.Info.Known, k)
	if author != "" {
		if v.Info.Authors == nil {
			v.Info.Authors = map[float64]string{}
		}
		v.Info.Authors[k.Number] = author
	}
	if title != "" {
		if v.Info.Titles == nil {
			v.Info.Titles = map[float64]string{}
		}
		v.Info.Titles[k.Number] = title
	}
}

// volumeLookup is a successful row of series_volume_lookups.
type volumeLookup struct {
	number                        float64
	title, date, provider, author string
}

// applyLookup lays the result of a per-volume lookup in the language of the series (series_volume_lookups)
// over what the providers of the series listed: a volume found there takes its title (a found volume
// without a distinct title loses the title in the other language), and its date where the volume is already
// known or within the total; a lookup never makes up volumes.
func (out *SeriesVolumes) applyLookup(l volumeLookup) {
	n := l.number
	if out.Info.Titles == nil {
		out.Info.Titles = map[float64]string{}
	}
	if l.title != "" {
		out.Info.Titles[n] = l.title
	} else {
		delete(out.Info.Titles, n)
	}
	if out.Info.Sources == nil {
		out.Info.Sources = map[float64]string{}
	}
	out.Info.Sources[n] = l.provider
	if l.author != "" {
		if out.Info.Authors == nil {
			out.Info.Authors = map[float64]string{}
		}
		out.Info.Authors[n] = l.author
	}
	if l.date == "" {
		return
	}
	if i := slices.IndexFunc(out.Info.Known, func(k KnownVolume) bool { return k.Number == n }); i >= 0 {
		out.Info.Known[i].Date = l.date
	} else if n == math.Trunc(n) && n >= 1 && n <= float64(min(out.Info.Total, maxKnownTotal)) {
		out.Info.Known = append(out.Info.Known, KnownVolume{Number: n, Date: l.date})
	}
}

// ManualVolume is one row of series_manual_volumes: what staff entered for a volume. Empty fields take the
// provider's value.
type ManualVolume struct {
	Number float64
	Title  string
	Author string // ", "-separated
	Date   string // YYYY, YYYY-MM or YYYY-MM-DD
	Hidden bool
	Added  bool
}

// ManualVolumes reads the hand-kept volume rows of a series, ascending by number.
func (s *Store) ManualVolumes(ctx context.Context, seriesID int64) ([]ManualVolume, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT number, title, author, release_date, hidden, added FROM series_manual_volumes
		WHERE series_id = ? ORDER BY number`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ManualVolume
	for rows.Next() {
		var m ManualVolume
		if err := rows.Scan(&m.Number, &m.Title, &m.Author, &m.Date, &m.Hidden, &m.Added); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ownedNumbers are the volume numbers of the books of a series.
func (s *Store) ownedNumbers(ctx context.Context, seriesID int64) (map[float64]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT number FROM books WHERE series_id = ? AND number IS NOT NULL`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[float64]bool{}
	for rows.Next() {
		var n float64
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out[n] = true
	}
	return out, rows.Err()
}

// bookInSeries reports whether the book is part of the series; false if it cannot be read.
func (s *Store) bookInSeries(ctx context.Context, bookID, seriesID int64) bool {
	var seriesOf sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT series_id FROM books WHERE id = ?`, bookID).Scan(&seriesOf)
	return err == nil && seriesOf.Valid && seriesOf.Int64 == seriesID
}

// saveManualVolumes deletes the hand-kept rows of the dropped numbers and stores the others, all in one
// transaction.
func (s *Store) saveManualVolumes(ctx context.Context, seriesID int64, drop []float64, upsert []ManualVolume) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, n := range drop {
		if _, err := tx.ExecContext(ctx, `DELETE FROM series_manual_volumes WHERE series_id = ? AND number = ?`, seriesID, n); err != nil {
			return err
		}
	}
	for _, m := range upsert {
		if _, err := tx.ExecContext(ctx, `INSERT INTO series_manual_volumes (series_id, number, title, author, release_date, hidden, added)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (series_id, number) DO UPDATE SET title = excluded.title, author = excluded.author, release_date = excluded.release_date,
				hidden = excluded.hidden, added = excluded.added, updated_at = datetime('now')`,
			seriesID, m.Number, m.Title, m.Author, m.Date, m.Hidden, m.Added); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// applyManual lays the hand-kept volume list (series_manual_volumes) over what the providers and the lookups
// said: hidden numbers disappear, a title or date entered by hand wins, a volume added by hand is known
// even beyond the total. Hand values always win, so a metadata run (which replaces series_known_volumes)
// changes nothing here.
func (out *SeriesVolumes) applyManual(list []ManualVolume) {
	for _, m := range list {
		n := m.Number
		i := slices.IndexFunc(out.Info.Known, func(k KnownVolume) bool { return k.Number == n })
		if m.Hidden {
			if out.Info.Hidden == nil {
				out.Info.Hidden = map[float64]bool{}
			}
			out.Info.Hidden[n] = true
			if i >= 0 {
				out.Info.Known = slices.Delete(out.Info.Known, i, i+1)
			}
			delete(out.Info.Titles, n)
			delete(out.Info.Sources, n)
			delete(out.Info.Authors, n)
			continue
		}
		if m.Title != "" {
			if out.Info.Titles == nil {
				out.Info.Titles = map[float64]string{}
			}
			out.Info.Titles[n] = m.Title
			delete(out.Info.Sources, n) // the title is not the provider's any more
		}
		if m.Author != "" {
			if out.Info.ManualAuthors == nil {
				out.Info.ManualAuthors = map[float64]string{}
			}
			out.Info.ManualAuthors[n] = m.Author
			if out.Info.Authors == nil {
				out.Info.Authors = map[float64]string{}
			}
			out.Info.Authors[n] = m.Author // the hand author wins over the providers' one
		}
		if m.Added {
			if out.Info.Added == nil {
				out.Info.Added = map[float64]bool{}
			}
			out.Info.Added[n] = true
		}
		switch {
		case m.Added && i >= 0:
			if m.Date != "" {
				out.Info.Known[i].Date = m.Date
			}
		case m.Added:
			out.Info.Known = append(out.Info.Known, KnownVolume{Number: n, Date: m.Date})
		case m.Date != "" && i >= 0:
			out.Info.Known[i].Date = m.Date
		case m.Date != "" && n == math.Trunc(n) && n >= 1 && n <= float64(min(out.Info.Total, maxKnownTotal)):
			out.Info.Known = append(out.Info.Known, KnownVolume{Number: n, Date: m.Date})
		}
	}
	slices.SortFunc(out.Info.Known, func(a, b KnownVolume) int { return cmp.Compare(a.Number, b.Number) })
}

// RequestedNumbers are the volume numbers of the active requests.
func (v *SeriesVolumes) RequestedNumbers() []float64 {
	out := make([]float64, 0, len(v.Requested))
	for _, r := range v.Requested {
		if r.Volume != nil {
			out = append(out, *r.Volume)
		}
	}
	return out
}

// Plan applies PlanVolumes to what is stored. A series marked as complete has no gaps, announced or extra volumes.
func (v *SeriesVolumes) Plan(today time.Time) VolumePlan {
	plan := PlanVolumes(v.Info, v.Owned, v.RequestedNumbers(), today)
	if v.MarkedComplete {
		plan.Missing, plan.Announced, plan.Extras = nil, nil, nil
	}
	return plan
}

// SetMarkedComplete marks a series as complete or takes the mark away. Marking also ends its watch.
func (s *Store) SetMarkedComplete(ctx context.Context, seriesID int64, on bool) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE series SET marked_complete = ? WHERE id = ?`, on, seriesID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if on {
		_, err = s.DB.ExecContext(ctx, `DELETE FROM series_watch WHERE series_id = ?`, seriesID)
	}
	return err
}

// Finished reports whether the metadata says the series is over. An unknown status is not finished.
func (v *SeriesVolumes) Finished() bool { return v.Status == metadata.StatusEnded }

// Complete reports whether nothing is missing and nothing is announced: every known volume is in the
// library or already requested. Without any volume information nothing is known, so it is not complete.
func (p VolumePlan) Complete(info VolumeInfo) bool {
	return info.HasInfo() && len(p.Missing) == 0 && len(p.Announced) == 0
}

// EverRequested returns the volume numbers any request of the series (in any state, so also cancelled,
// denied and failed ones) asked for. The watcher never asks for those again.
func (s *Store) EverRequested(ctx context.Context, seriesID int64) (map[float64]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT volume FROM requests WHERE series_id = ? AND volume IS NOT NULL`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[float64]bool{}
	for rows.Next() {
		var n float64
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out[n] = true
	}
	return out, rows.Err()
}

// RequestVolumes files one request per volume number for the series, as if the user had asked for
// each. status is pending or approved; decidedBy is the approver when approved. A volume that already
// has an active request returns that one (created false for it). Numbers are not checked against the
// plan; callers do that.
func (s *Store) RequestVolumes(ctx context.Context, ref *SeriesRef, numbers []float64, userID int64, status Status, decidedBy *int64) (created, existing []*Request, err error) {
	for _, n := range numbers {
		n := n
		seriesID := ref.ID
		r, isNew, err := s.Create(ctx, NewRequest{UserID: userID, MediaType: ref.Media, Title: ref.Title, Author: ref.Author, Volume: &n,
			Language: ref.Language, SeriesID: &seriesID, Status: status, DecidedBy: decidedBy})
		if err != nil {
			return created, existing, err
		}
		if isNew {
			created = append(created, r)
		} else {
			existing = append(existing, r)
		}
	}
	return created, existing, nil
}
