package requests

import (
	"context"
	"database/sql"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// SeriesService maintains the series that requests are about: their volume list kept by hand.
// There is to be one per server, as it keeps two calls from creating a series twice.
type SeriesService struct {
	Store *Store
	Meta  *metadata.Service
	// Downloads is told about new and cancelled requests; may be nil for changing volume lists.
	Downloads *Service
	// Now replaces the clock (tests).
	Now func() time.Time

	// createMu makes finding and creating a series one step.
	createMu sync.Mutex
}

const (
	maxVolumeNumber = 10000
	maxVolumeRows   = 1000
	maxVolumeTitle  = 500
	maxVolumeAuthor = 400
)

var volumeDateRe = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?$`)

// VolumeRow is what was entered for one volume. A row with a BookID changes that book.
type VolumeRow struct {
	Number      float64
	Title       string
	Author      string
	ReleaseDate string
	Hidden      bool
	Added       bool
	BookID      *int64
	NewNumber   *float64
}

// VolumeEdits is a change of the volume list of a series.
type VolumeEdits struct {
	Total      metadata.OptFloat // not set: unchanged; nil: unknown (0)
	ResetTotal bool
	Volumes    []VolumeRow
	Removed    []float64
}

func badVolumes(field, msg string) error { return &InvalidError{Field: field, Msg: msg} }

func validNumber(n float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0) && n > 0 && n <= maxVolumeNumber
}

// volumeBookEdit is a change of the book of an owned row.
type volumeBookEdit struct {
	id    int64
	patch metadata.Patch
}

// ApplyVolumes validates the whole list and then writes it: volumes in the library are edited in the book
// itself, all others go to series_manual_volumes. Bad input is a InvalidError or a
// metadata.InvalidError, and nothing is written then.
func (s *SeriesService) ApplyVolumes(ctx context.Context, ref *SeriesRef, in VolumeEdits) error {
	if len(in.Volumes) > maxVolumeRows || len(in.Removed) > maxVolumeRows {
		return badVolumes("volumes", "too many volumes (at most 1000)")
	}
	if in.Total.Set && in.Total.Value != nil && (*in.Total.Value < 0 || *in.Total.Value > maxVolumeNumber || *in.Total.Value != math.Trunc(*in.Total.Value)) {
		return badVolumes("total", "total volumes must be a whole number between 0 and 10000")
	}
	ownedNumber, err := s.Store.ownedNumbers(ctx, ref.ID)
	if err != nil {
		return err
	}
	seen := map[float64]bool{}
	var books []volumeBookEdit
	var upsert []ManualVolume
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
			if !s.Store.bookInSeries(ctx, *v.BookID, ref.ID) {
				return badVolumes("book_id", "the book is not part of the series")
			}
			cur, err := s.Meta.View(ctx, metadata.Target{Type: metadata.TargetBook, ID: *v.BookID})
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
		upsert = append(upsert, ManualVolume{Number: v.Number, Title: v.Title, Author: v.Author, Date: v.ReleaseDate, Hidden: v.Hidden, Added: v.Added})
	}
	for _, n := range in.Removed {
		if !validNumber(n) {
			return badVolumes("removed", "a volume number must be between 0 and 10000")
		}
		dropNumbers = append(dropNumbers, n)
	}
	var totalPatch *metadata.Patch
	cur, err := s.Store.SeriesVolumes(ctx, ref.ID)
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

	// All input is valid: write, in one transaction so that the list is never half saved. The edits go through
	// the metadata service (manual, locked, written back to the files like the edit sheet does).
	series := metadata.Target{Type: metadata.TargetSeries, ID: ref.ID}
	var after []metadata.AfterCommit
	err = db.InTx(ctx, s.Store.DB, func(tx *sql.Tx) error {
		after = nil // the function runs again if the database was busy
		do := func(a metadata.AfterCommit, err error) error {
			after = append(after, a)
			return err
		}
		if in.ResetTotal {
			unlock := metadata.Patch{Locked: map[string]bool{string(metadata.FieldTotalVolumes): false}}
			if err := do(s.Meta.EditTx(ctx, tx, series, unlock)); err != nil {
				return err
			}
			if err := do(s.Meta.ResetTx(ctx, tx, series, metadata.FieldTotalVolumes)); err != nil {
				return err
			}
		} else if totalPatch != nil {
			if err := do(s.Meta.EditTx(ctx, tx, series, *totalPatch)); err != nil {
				return err
			}
		}
		for _, b := range books {
			if err := do(s.Meta.EditTx(ctx, tx, metadata.Target{Type: metadata.TargetBook, ID: b.id}, b.patch)); err != nil {
				return err
			}
		}
		return saveManualVolumes(ctx, tx, ref.ID, dropNumbers, upsert)
	})
	if err != nil {
		return err
	}
	// Everything is saved: a failure here must not keep the later books from being queued for write-back.
	var failed error
	for _, a := range after {
		if err := a(); err != nil && failed == nil {
			failed = err
		}
	}
	return failed
}

// bookPatch is what has to change on a book so it shows the values of the row: only fields that differ,
// each manual and locked. The title is never emptied.
func bookPatch(cur *metadata.View, v *VolumeRow) metadata.Patch {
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
