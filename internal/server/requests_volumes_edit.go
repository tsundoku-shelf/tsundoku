package server

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
)

// Maintaining the volume list of a series by hand (librarians and admins). Volumes in the library are edited in
// the book itself through the metadata edit path; all others go to series_manual_volumes. See docs/requests.md.

const (
	maxVolumeNumber = 10000
	maxVolumeRows   = 1000
	maxVolumeTitle  = 500
	maxVolumeAuthor = 400
)

var volumeDateRe = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?$`)

type volumeOwnedJSON struct {
	ID          int64    `json:"id"`
	Title       string   `json:"title"`
	Authors     []string `json:"authors"`
	ReleaseDate string   `json:"release_date"`
	Edited      bool     `json:"edited"` // title, authors or release date were set by hand
}

// volumeValuesJSON is a title, author and release date; empty means "not set".
type volumeValuesJSON struct {
	Title       string `json:"title"`
	Author      string `json:"author"`
	ReleaseDate string `json:"release_date"`
}

type volumeProviderJSON struct {
	volumeValuesJSON
	Sources []string `json:"sources"` // the providers the values came from
}

type volumeEditRowJSON struct {
	Number   float64            `json:"number"`
	Status   string             `json:"status"` // owned, missing, announced or extra; empty for a hidden volume
	Owned    *volumeOwnedJSON   `json:"owned"`
	Provider volumeProviderJSON `json:"provider"`
	Manual   volumeValuesJSON   `json:"manual"`
	Hidden   bool               `json:"hidden"`
	Added    bool               `json:"added"`
}

type providerTotalJSON struct {
	Value    int    `json:"value"`
	Provider string `json:"provider"`
}

// volumeUnlistedJSON is a volume a provider lists that the plan does not count (an undated volume outside the
// total, or number 0), so it has no row.
type volumeUnlistedJSON struct {
	Number      float64 `json:"number"`
	Title       string  `json:"title"`
	ReleaseDate string  `json:"release_date"`
}

type volumesEditJSON struct {
	SeriesID     int64  `json:"series_id"`
	Total        int    `json:"total"` // 0: unknown
	TotalManual  bool   `json:"total_manual"`
	TotalLocked  bool   `json:"total_locked"`
	SeriesAuthor string `json:"series_author"`
	// ProviderTotal is what a provider says; only known while the total is not set by hand (a hand value
	// replaces the provider's one until it is reset).
	ProviderTotal *providerTotalJSON  `json:"provider_total,omitempty"`
	Rows          []volumeEditRowJSON `json:"rows"`
	// Unlisted are known volumes that are in none of the rows, ascending by number.
	Unlisted []volumeUnlistedJSON `json:"unlisted"`
}

func (a *requestsAPI) volumesEdit(w http.ResponseWriter, r *http.Request) {
	ref, ok := a.visibleSeries(w, r)
	if !ok {
		return
	}
	out, err := a.volumesEditView(r, ref)
	if err != nil {
		requestsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *requestsAPI) volumesEditView(r *http.Request, ref *requests.SeriesRef) (*volumesEditJSON, error) {
	ctx := r.Context()
	v, err := a.store.SeriesVolumes(ctx, ref.ID)
	if err != nil {
		return nil, err
	}
	prov, err := a.store.ProviderVolumes(ctx, ref.ID)
	if err != nil {
		return nil, err
	}
	manual, err := a.store.ManualVolumes(ctx, ref.ID)
	if err != nil {
		return nil, err
	}
	out := &volumesEditJSON{SeriesID: ref.ID, Total: v.Info.Total, SeriesAuthor: ref.Author, Rows: []volumeEditRowJSON{}, Unlisted: []volumeUnlistedJSON{}}
	var kind, provider sql.NullString
	err = a.db.QueryRowContext(ctx, `SELECT kind, provider FROM metadata_field_sources WHERE target_type = 'series' AND target_id = ? AND field = 'total_volumes'`, ref.ID).Scan(&kind, &provider)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var locked int
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM series_locked_fields WHERE series_id = ? AND field = 'total_volumes'`, ref.ID).Scan(&locked); err != nil {
		return nil, err
	}
	out.TotalLocked = locked > 0
	out.TotalManual = kind.String == metadata.KindManual || kind.String == metadata.KindPick
	if kind.Valid && kind.String == metadata.KindProvider && provider.String != "" && !out.TotalLocked && v.Info.Total > 0 {
		out.ProviderTotal = &providerTotalJSON{Value: v.Info.Total, Provider: provider.String}
	}

	// Who gave each known number: the provider of the lookup in the language of the series, else the provider of the list.
	listed := map[float64]string{}
	rows, err := a.db.QueryContext(ctx, `SELECT number, provider FROM series_known_volumes WHERE series_id = ?`, ref.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var n float64
		var p string
		if err := rows.Scan(&n, &p); err != nil {
			rows.Close()
			return nil, err
		}
		listed[n] = p
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	provDate := map[float64]string{}
	for _, k := range prov.Info.Known {
		provDate[k.Number] = k.Date
	}

	owned, err := a.ownedVolumes(r, ref.ID)
	if err != nil {
		return nil, err
	}
	// Every number the plan knows, with nothing owned or requested, so each is in exactly one of the lists.
	plan := requests.PlanVolumes(v.Info, nil, nil, time.Now().UTC())
	status := map[float64]string{}
	for _, n := range plan.Missing {
		status[n] = "missing"
	}
	for _, k := range plan.Announced {
		status[k.Number] = "announced"
	}
	for _, k := range plan.Extras {
		status[k.Number] = "extra"
	}
	man := map[float64]requests.ManualVolume{}
	for _, m := range manual {
		man[m.Number] = m
	}
	nums := map[float64]bool{}
	for n := range status {
		nums[n] = true
	}
	for n := range owned {
		nums[n] = true
	}
	for n := range man {
		nums[n] = true
	}
	// Hidden volumes are still listed (with their provider values), also those a provider lists but the plan does not count.
	for n := range prov.Info.Hidden {
		nums[n] = true
	}
	order := make([]float64, 0, len(nums))
	for n := range nums {
		order = append(order, n)
	}
	slices.Sort(order)
	for _, n := range order {
		row := volumeEditRowJSON{Number: n, Provider: volumeProviderJSON{Sources: []string{}}}
		if b, ok := owned[n]; ok {
			row.Status, row.Owned = "owned", b
		} else if m := man[n]; !m.Hidden {
			row.Status = status[n]
		}
		row.Provider.Title = prov.Info.Titles[n]
		row.Provider.ReleaseDate = provDate[n]
		for _, s := range []string{prov.Info.Sources[n], listed[n]} {
			if s != "" && !slices.Contains(row.Provider.Sources, s) {
				row.Provider.Sources = append(row.Provider.Sources, s)
			}
		}
		row.Provider.Author = prov.Info.Authors[n]
		if m, ok := man[n]; ok {
			row.Manual = volumeValuesJSON{Title: m.Title, Author: m.Author, ReleaseDate: m.Date}
			row.Hidden, row.Added = m.Hidden, m.Added
		}
		out.Rows = append(out.Rows, row)
	}
	for _, k := range v.Info.Known {
		if nums[k.Number] || !(k.Number >= 0) || math.IsInf(k.Number, 0) {
			continue
		}
		out.Unlisted = append(out.Unlisted, volumeUnlistedJSON{Number: k.Number, Title: v.Info.Titles[k.Number], ReleaseDate: k.Date})
	}
	slices.SortFunc(out.Unlisted, func(a, b volumeUnlistedJSON) int { return cmp.Compare(a.Number, b.Number) })
	out.Unlisted = slices.CompactFunc(out.Unlisted, func(a, b volumeUnlistedJSON) bool { return a.Number == b.Number })
	return out, nil
}

// ownedVolumes returns the books of the series that have a number, by number (the first one if several share it).
func (a *requestsAPI) ownedVolumes(r *http.Request, seriesID int64) (map[float64]*volumeOwnedJSON, error) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT id, number, title, COALESCE(release_date, '') FROM books
		WHERE series_id = ? AND number IS NOT NULL ORDER BY number, id`, seriesID)
	if err != nil {
		return nil, err
	}
	out := map[float64]*volumeOwnedJSON{}
	byID := map[int64]*volumeOwnedJSON{}
	for rows.Next() {
		var n float64
		b := &volumeOwnedJSON{Authors: []string{}}
		if err := rows.Scan(&b.ID, &n, &b.Title, &b.ReleaseDate); err != nil {
			rows.Close()
			return nil, err
		}
		if _, dup := out[n]; !dup {
			out[n], byID[b.ID] = b, b
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	rows, err = a.db.QueryContext(r.Context(), `SELECT s.target_id FROM metadata_field_sources s JOIN books b ON b.id = s.target_id
		WHERE s.target_type = 'book' AND b.series_id = ? AND s.kind = 'manual' AND s.field IN ('title', 'authors', 'release_date')`, seriesID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		if b := byID[id]; b != nil {
			b.Edited = true
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	rows, err = a.db.QueryContext(r.Context(), `SELECT ba.book_id, a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id
		JOIN books b ON b.id = ba.book_id WHERE b.series_id = ? ORDER BY ba.book_id, ba.rowid`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		if b := byID[id]; b != nil && !slices.Contains(b.Authors, name) {
			b.Authors = append(b.Authors, name)
		}
	}
	return out, rows.Err()
}

type volumePutRow struct {
	Number      float64  `json:"number"`
	Title       string   `json:"title"`
	Author      string   `json:"author"`
	ReleaseDate string   `json:"release_date"`
	Hidden      bool     `json:"hidden"`
	Added       bool     `json:"added"`
	BookID      *int64   `json:"book_id"`
	NewNumber   *float64 `json:"new_number"`
}

type volumesPut struct {
	Total      metadata.OptFloat `json:"total"` // absent: unchanged; null: unknown (0)
	ResetTotal bool              `json:"reset_total"`
	Volumes    []volumePutRow    `json:"volumes"`
	Removed    []float64         `json:"removed"`
}

func badVolumes(field, msg string) error { return &requests.InvalidError{Field: field, Msg: msg} }

func validNumber(n float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0) && n > 0 && n <= maxVolumeNumber
}

// volumeBookEdit is a change of the book of an owned row.
type volumeBookEdit struct {
	id    int64
	patch metadata.Patch
}

func (a *requestsAPI) putVolumes(w http.ResponseWriter, r *http.Request) {
	ref, ok := a.visibleSeries(w, r)
	if !ok {
		return
	}
	var in volumesPut
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := a.applyVolumes(r, ref, &in); err != nil {
		var inv *metadata.InvalidError
		if errors.As(err, &inv) {
			metadataError(w, err)
			return
		}
		requestsError(w, err)
		return
	}
	out, err := a.volumesEditView(r, ref)
	if err != nil {
		requestsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *requestsAPI) applyVolumes(r *http.Request, ref *requests.SeriesRef, in *volumesPut) error {
	ctx := r.Context()
	if len(in.Volumes) > maxVolumeRows || len(in.Removed) > maxVolumeRows {
		return badVolumes("volumes", "too many volumes (at most 1000)")
	}
	if in.Total.Set && in.Total.Value != nil && (*in.Total.Value < 0 || *in.Total.Value > maxVolumeNumber || *in.Total.Value != math.Trunc(*in.Total.Value)) {
		return badVolumes("total", "total volumes must be a whole number between 0 and 10000")
	}
	owned, err := a.ownedVolumes(r, ref.ID)
	if err != nil {
		return err
	}
	seen := map[float64]bool{}
	var books []volumeBookEdit
	var upsert []requests.ManualVolume
	ownedNumber := map[float64]bool{}
	for n := range owned {
		ownedNumber[n] = true
	}
	var dropNumbers []float64 // manual rows to delete
	for i := range in.Volumes {
		v := &in.Volumes[i]
		if !validNumber(v.Number) {
			return badVolumes("number", "a volume number must be between 0 and 10000")
		}
		if seen[v.Number] {
			return badVolumes("number", "a volume number appears twice")
		}
		seen[v.Number] = true
		v.Title, v.Author, v.ReleaseDate = strings.TrimSpace(v.Title), strings.TrimSpace(v.Author), strings.TrimSpace(v.ReleaseDate)
		if utf8.RuneCountInString(v.Title) > maxVolumeTitle || !utf8.ValidString(v.Title) {
			return badVolumes("title", "a title is too long (at most 500 characters)")
		}
		if utf8.RuneCountInString(v.Author) > maxVolumeAuthor || !utf8.ValidString(v.Author) {
			return badVolumes("author", "an author is too long (at most 400 characters)")
		}
		if v.ReleaseDate != "" && !volumeDateRe.MatchString(v.ReleaseDate) {
			return badVolumes("release_date", "a release date must look like 2019, 2019-05 or 2019-05-17")
		}
		if v.NewNumber != nil && !validNumber(*v.NewNumber) {
			return badVolumes("new_number", "a volume number must be between 0 and 10000")
		}
		if v.BookID != nil {
			var cur *metadata.View
			var seriesOf sql.NullInt64
			if err := a.db.QueryRowContext(ctx, `SELECT series_id FROM books WHERE id = ?`, *v.BookID).Scan(&seriesOf); err != nil || !seriesOf.Valid || seriesOf.Int64 != ref.ID {
				return badVolumes("book_id", "the book is not part of the series")
			}
			cur, err = a.meta.View(ctx, metadata.Target{Type: metadata.TargetBook, ID: *v.BookID})
			if err != nil {
				return err
			}
			p := bookPatch(cur, v)
			if err := p.Validate(metadata.TargetBook); err != nil {
				return err
			}
			if !p.Empty() {
				books = append(books, volumeBookEdit{id: *v.BookID, patch: p})
			}
			dropNumbers = append(dropNumbers, v.Number)
			continue
		}
		if v.Hidden && ownedNumber[v.Number] {
			v.Hidden = false // a volume in the library cannot be hidden
		}
		if v.Hidden && v.Added {
			dropNumbers = append(dropNumbers, v.Number) // an added volume that is hidden is simply removed
			continue
		}
		if v.Title == "" && v.Author == "" && v.ReleaseDate == "" && !v.Hidden && !v.Added {
			dropNumbers = append(dropNumbers, v.Number)
			continue
		}
		upsert = append(upsert, requests.ManualVolume{Number: v.Number, Title: v.Title, Author: v.Author, Date: v.ReleaseDate, Hidden: v.Hidden, Added: v.Added})
	}
	for _, n := range in.Removed {
		if !validNumber(n) {
			return badVolumes("removed", "a volume number must be between 0 and 10000")
		}
		dropNumbers = append(dropNumbers, n)
	}
	var totalPatch *metadata.Patch
	cur, err := a.store.SeriesVolumes(ctx, ref.ID)
	if err != nil {
		return err
	}
	switch {
	case in.ResetTotal:
	case in.Total.Set:
		total := 0
		if in.Total.Value != nil {
			total = int(*in.Total.Value)
		}
		if total != cur.Info.Total {
			totalPatch = &metadata.Patch{TotalVolumes: &total, Locked: map[string]bool{string(metadata.FieldTotalVolumes): true}}
			if err := totalPatch.Validate(metadata.TargetSeries); err != nil {
				return err
			}
		}
	}

	// All input is valid: write. The edits go through the metadata service (manual, locked, written back to
	// the files like the edit sheet does); the hand-kept rows follow in one transaction.
	series := metadata.Target{Type: metadata.TargetSeries, ID: ref.ID}
	if in.ResetTotal {
		if err := a.meta.Edit(ctx, series, metadata.Patch{Locked: map[string]bool{string(metadata.FieldTotalVolumes): false}}); err != nil {
			return err
		}
		if err := a.meta.Reset(ctx, series, metadata.FieldTotalVolumes); err != nil {
			return err
		}
	} else if totalPatch != nil {
		if err := a.meta.Edit(ctx, series, *totalPatch); err != nil {
			return err
		}
	}
	for _, b := range books {
		if err := a.meta.Edit(ctx, metadata.Target{Type: metadata.TargetBook, ID: b.id}, b.patch); err != nil {
			return err
		}
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, n := range dropNumbers {
		if _, err := tx.ExecContext(ctx, `DELETE FROM series_manual_volumes WHERE series_id = ? AND number = ?`, ref.ID, n); err != nil {
			return err
		}
	}
	for _, m := range upsert {
		if _, err := tx.ExecContext(ctx, `INSERT INTO series_manual_volumes (series_id, number, title, author, release_date, hidden, added)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (series_id, number) DO UPDATE SET title = excluded.title, author = excluded.author, release_date = excluded.release_date,
				hidden = excluded.hidden, added = excluded.added, updated_at = datetime('now')`,
			ref.ID, m.Number, m.Title, m.Author, m.Date, m.Hidden, m.Added); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// bookPatch is what has to change on a book so it shows the values of the row: only fields that differ,
// each manual and locked. The title is never emptied.
func bookPatch(cur *metadata.View, v *volumePutRow) metadata.Patch {
	var p metadata.Patch
	lock := func(f metadata.Field) {
		if p.Locked == nil {
			p.Locked = map[string]bool{}
		}
		p.Locked[string(f)] = true
	}
	if v.Title != "" && v.Title != cur.Values.Title {
		t := v.Title
		p.Title = &t
		lock(metadata.FieldTitle)
	}
	if v.ReleaseDate != cur.Values.ReleaseDate {
		d := v.ReleaseDate
		p.ReleaseDate = &d
		lock(metadata.FieldReleaseDate)
	}
	var names []string
	for _, a := range cur.Values.Authors {
		if !slices.Contains(names, a.Name) {
			names = append(names, a.Name)
		}
	}
	var want []string
	for _, n := range strings.Split(v.Author, ",") {
		if n = strings.TrimSpace(n); n != "" && !slices.Contains(want, n) {
			want = append(want, n)
		}
	}
	if !slices.Equal(names, want) {
		people := make([]metadata.Person, 0, len(want))
		for _, n := range want {
			role := metadata.RoleAuthor
			if i := slices.IndexFunc(cur.Values.Authors, func(a metadata.Person) bool { return a.Name == n }); i >= 0 {
				role = cur.Values.Authors[i].Role
			}
			people = append(people, metadata.Person{Name: n, Role: role})
		}
		p.Authors = &people
		lock(metadata.FieldAuthors)
	}
	if v.NewNumber != nil && (cur.Values.Number == nil || *cur.Values.Number != *v.NewNumber) {
		p.Number = metadata.OptFloat{Set: true, Value: v.NewNumber}
		lock(metadata.FieldNumber)
	}
	return p
}
