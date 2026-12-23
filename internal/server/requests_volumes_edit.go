package server

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
)

// Maintaining the volume list of a series by hand (librarians and admins). Volumes in the library are edited in
// the book itself through the metadata edit path; all others go to series_manual_volumes. See docs/requests.md.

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
	if err := rows.Err(); err != nil {
		return nil, err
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
	if err := rows.Err(); err != nil {
		return nil, err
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
	if err := rows.Err(); err != nil {
		return nil, err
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

// edits is the request as the series service takes it.
func (in *volumesPut) edits() requests.VolumeEdits {
	rows := make([]requests.VolumeRow, len(in.Volumes))
	for i, v := range in.Volumes {
		rows[i] = requests.VolumeRow(v)
	}
	return requests.VolumeEdits{Total: in.Total, ResetTotal: in.ResetTotal, Volumes: rows, Removed: in.Removed}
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
	if err := a.series.ApplyVolumes(r.Context(), ref, in.edits()); err != nil {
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
