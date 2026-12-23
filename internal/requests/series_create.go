package requests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// ErrSeriesHasBooks: a series with books is not removed.
var ErrSeriesHasBooks = errors.New("only a series without books can be removed")

// ProviderReadError: the series could not be read from the providers.
type ProviderReadError struct{ Err error }

func (e *ProviderReadError) Error() string { return e.Err.Error() }

// NewSeries is a series found by the request search that a user wants in a library.
type NewSeries struct {
	MediaType metadata.MediaType
	Refs      []metadata.EntryRef
	LibraryID *int64
	// Lang is the language to read the series in if Language, the one asked for, is empty.
	Lang     string
	Language string
	Total    *int      // the number of volumes typed in, if any
	Numbers  []float64 // the volumes to request
	Watch    bool      // staff only

	UserID int64
	Staff  bool
	// Status is what the requests of the user start in.
	Status Status
	// Libraries lists the libraries of the media type that the user may put a series into.
	Libraries func(context.Context) ([]int64, error)
}

// CreatedSeries is the outcome of asking for a series.
type CreatedSeries struct {
	ID        int64
	Created   bool      // false: the library had the series already
	Requested int       // requests made
	Existing  int       // volumes that were requested before
	Skipped   []float64 // volumes that cannot be requested
}

var errNoVolumeChosen = errors.New("no volume chosen")

// MaxVolumesPerCall bounds how many requests one call creates.
const MaxVolumesPerCall = 200

func (s *SeriesService) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// releasedPreview are the numbers of the previewed volumes that are released.
func releasedPreview(p *metadata.SeriesPreview, today time.Time) []float64 {
	plan := PlanPreview(p, today)
	released := slices.Clone(plan.Missing)
	for _, k := range plan.Extras {
		if slices.Contains(plan.Released, k.Number) {
			released = append(released, k.Number)
		}
	}
	return released
}

// Create creates the series unless the library has it and requests the chosen volumes. Bad
// input is a InvalidError, a failed read of the providers a ProviderReadError.
func (s *SeriesService) Create(ctx context.Context, in NewSeries) (out CreatedSeries, failed error) {
	var none CreatedSeries
	bad := func(field, msg string) error { return &InvalidError{Field: field, Msg: msg} }
	if !in.MediaType.Valid() {
		return none, bad("media_type", "unknown media type")
	}
	staff := in.Staff
	numbers := slices.Clone(in.Numbers)
	slices.Sort(numbers)
	numbers = slices.Compact(numbers)
	switch {
	case len(numbers) > MaxVolumesPerCall:
		return none, bad("numbers", "too many volumes at once")
	case len(numbers) == 0 && !staff:
		return none, bad("numbers", "choose at least one volume")
	case in.Total != nil && (*in.Total < 1 || *in.Total > metadata.MaxPreviewTotal):
		return none, bad("total", "the number of volumes must be between 1 and 1000")
	}
	language := metadata.LanguageCode(in.Language)
	if language == "" && strings.TrimSpace(in.Language) != "" {
		return none, bad("language", "unknown language")
	}
	libs, err := in.Libraries(ctx)
	if err != nil {
		return none, err
	}
	if in.LibraryID == nil || !slices.Contains(libs, *in.LibraryID) {
		return none, bad("library_id", "choose a managed library of this type")
	}
	lang := language
	if lang == "" {
		lang = metadata.LanguageCode(in.Lang)
	}
	p, err := s.Meta.ReadSeries(ctx, in.MediaType, in.Refs, lang)
	if err != nil {
		return none, &ProviderReadError{err}
	}
	// The total typed in only stands in where the providers know nothing about the volumes.
	if p.Total == 0 && len(p.Volumes) == 0 && in.Total != nil {
		p.Total = *in.Total
	}
	released := releasedPreview(p, s.now())

	id, created, err := s.findOrCreateSeries(ctx, p, *in.LibraryID, language, staff, func(created bool) error {
		if created && !staff && !slices.ContainsFunc(numbers, func(n float64) bool { return slices.Contains(released, n) }) {
			return errNoVolumeChosen
		}
		return nil
	})
	if errors.Is(err, errNoVolumeChosen) {
		return none, bad("numbers", "none of these volumes can be requested")
	}
	if err != nil {
		return none, err
	}
	if created && !staff {
		// A new series is kept like a librarian's one until its requests are filed, so that a scan in
		// between does not take it away.
		defer func() {
			if _, err := s.Store.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE series SET wanted = ? WHERE id = ?`,
				library.WantedByReader, id); err != nil {
				slog.Error("requests: marking a series of a reader failed", "series", id, "err", err)
			}
		}()
	}
	if created {
		// Deferred: queued even if a later step fails, as a retry finds the series and would not queue it, but not
		// before the requests and the watch are made, which the lookup must not change under them.
		defer func() {
			if err := s.Meta.QueueSeriesRefresh(context.WithoutCancel(ctx), id); err != nil {
				slog.Error("requests: queueing the refresh of a new series failed", "series", id, "err", err)
				if failed == nil {
					out, failed = none, err
				}
			}
		}()
	}

	v, err := s.Store.SeriesVolumes(ctx, id)
	if err != nil {
		return none, err
	}
	// What the series itself knows (hand-kept volumes included) counts too.
	plan := PlanVolumes(v.Info, nil, nil, s.now())
	allowed := append(released, plan.Missing...)
	for _, k := range plan.Extras {
		if slices.Contains(plan.Released, k.Number) {
			allowed = append(allowed, k.Number)
		}
	}
	var want []float64
	skipped := []float64{}
	for _, n := range numbers {
		if slices.Contains(allowed, n) && !slices.Contains(v.Owned, n) && !v.Info.Hidden[n] {
			want = append(want, n)
		} else {
			skipped = append(skipped, n)
		}
	}
	ref, err := s.Store.Series(ctx, id)
	if err != nil {
		return none, err
	}
	if language != "" {
		ref.Language = language
	}
	var by *int64
	if in.Status == StatusApproved {
		by = &in.UserID
	}
	made, existing, err := s.Store.RequestVolumes(ctx, ref, want, in.UserID, in.Status, by)
	if len(made) > 0 && in.Status == StatusApproved {
		s.Downloads.Kick()
	}
	if err != nil {
		return none, err
	}
	if in.Watch && staff && !v.MarkedComplete {
		if err := s.Store.SetWatch(ctx, id, in.UserID, true, s.now()); err != nil {
			// Not wrapped: a series that vanished meanwhile is a failure here, not "not found".
			return none, fmt.Errorf("watching series %d: %v", id, err)
		}
	}
	return CreatedSeries{ID: id, Created: created, Requested: len(made), Existing: len(existing), Skipped: skipped}, nil
}

// findOrCreateSeries returns the series of the library that p describes, creating it if there is none.
// An existing one without books is marked as wanted (by a librarian if staff). check runs before the
// transaction is committed and can call it off.
func (s *SeriesService) findOrCreateSeries(ctx context.Context, p *metadata.SeriesPreview, libraryID int64, language string, staff bool,
	check func(created bool) error) (int64, bool, error) {
	s.createMu.Lock()
	defer s.createMu.Unlock()
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	// Write first: the transaction takes the write lock at once and cannot fail with SQLITE_BUSY later.
	if _, err := tx.ExecContext(ctx, `UPDATE libraries SET id = id WHERE id = ?`, libraryID); err != nil {
		return 0, false, err
	}
	want := library.WantedSeries{LibraryID: libraryID, Title: p.Title, Year: p.Year, Status: p.Status, Total: p.Total,
		Language: language, Wanted: library.WantedByStaff, ProviderIDs: p.ProviderIDs()}
	if len(p.Authors) > 0 {
		want.Author = p.Authors[0]
	}
	id, created, err := library.CreateWantedSeries(ctx, tx, want)
	if err != nil {
		return 0, false, err
	}
	if err := check(created); err != nil {
		return 0, false, err
	}
	if created {
		err = s.Meta.StoreSeries(ctx, tx, id, p, language)
	} else {
		err = keepSeries(ctx, tx, id, staff)
	}
	if err != nil {
		return 0, false, err
	}
	return id, created, tx.Commit()
}

// keepSeries marks an existing series without books as wanted, so the next scan does not remove it, and
// lets a librarian take over one a reader created.
func keepSeries(ctx context.Context, tx *sql.Tx, id int64, staff bool) error {
	wanted := library.WantedByReader
	if staff {
		wanted = library.WantedByStaff
	}
	_, err := tx.ExecContext(ctx, `UPDATE series SET wanted = ? WHERE id = ? AND (wanted = 0 OR wanted > ?)
		AND NOT EXISTS (SELECT 1 FROM books b WHERE b.series_id = series.id)`, wanted, id, wanted)
	return err
}

// Delete removes a series without books and cancels its requests.
func (s *SeriesService) Delete(ctx context.Context, id int64) error {
	var hasBooks bool
	if err := s.Store.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM books WHERE series_id = ?)`, id).Scan(&hasBooks); err != nil {
		return err
	}
	if hasBooks {
		return ErrSeriesHasBooks
	}
	open, err := s.Store.ActiveOfSeries(ctx, id)
	if err != nil {
		return err
	}
	for _, req := range open {
		s.Downloads.ForgetDownload(ctx, req)
		if _, err := s.Store.Transition(ctx, req.ID, Active, StatusCancelled, nil, ""); err != nil &&
			!errors.Is(err, ErrConflict) {
			return err
		}
	}
	res, err := s.Store.DB.ExecContext(ctx, `DELETE FROM series WHERE id = ? AND NOT EXISTS (SELECT 1 FROM books b WHERE b.series_id = series.id)`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSeriesHasBooks
	}
	os.Remove(library.SeriesCoverPath(s.Meta.DataDir, id))
	os.Remove(library.SeriesBannerPath(s.Meta.DataDir, id))
	_, err = s.Store.DB.ExecContext(ctx, library.OrphanAuthorsSQL)
	return err
}
