package server

import (
	"context"
	"database/sql"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
)

// SeriesService maintains series for requests: their volume list kept by hand.
type SeriesService struct {
	Store *requests.Store
	Meta  *metadata.Service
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

func badVolumes(field, msg string) error { return &requests.InvalidError{Field: field, Msg: msg} }

func validNumber(n float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0) && n > 0 && n <= maxVolumeNumber
}

// volumeBookEdit is a change of the book of an owned row.
type volumeBookEdit struct {
	id    int64
	patch metadata.Patch
}

// ApplyVolumes validates the whole list and then writes it: volumes in the library are edited in the book
// itself, all others go to series_manual_volumes. Bad input is a requests.InvalidError or a
// metadata.InvalidError, and nothing is written then.
func (s *SeriesService) ApplyVolumes(ctx context.Context, ref *requests.SeriesRef, in VolumeEdits) error {
	if len(in.Volumes) > maxVolumeRows || len(in.Removed) > maxVolumeRows {
		return badVolumes("volumes", "too many volumes (at most 1000)")
	}
	if in.Total.Set && in.Total.Value != nil && (*in.Total.Value < 0 || *in.Total.Value > maxVolumeNumber || *in.Total.Value != math.Trunc(*in.Total.Value)) {
		return badVolumes("total", "total volumes must be a whole number between 0 and 10000")
	}
	ownedNumber, err := ownedNumbers(ctx, s.Store.DB, ref.ID)
	if err != nil {
		return err
	}
	seen := map[float64]bool{}
	var books []volumeBookEdit
	var upsert []requests.ManualVolume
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
			if !bookInSeries(ctx, s.Store.DB, *v.BookID, ref.ID) {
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
		upsert = append(upsert, requests.ManualVolume{Number: v.Number, Title: v.Title, Author: v.Author, Date: v.ReleaseDate, Hidden: v.Hidden, Added: v.Added})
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

	// All input is valid: write. The edits go through the metadata service (manual, locked, written back to
	// the files like the edit sheet does); the hand-kept rows follow in one transaction.
	series := metadata.Target{Type: metadata.TargetSeries, ID: ref.ID}
	if in.ResetTotal {
		if err := s.Meta.Edit(ctx, series, metadata.Patch{Locked: map[string]bool{string(metadata.FieldTotalVolumes): false}}); err != nil {
			return err
		}
		if err := s.Meta.Reset(ctx, series, metadata.FieldTotalVolumes); err != nil {
			return err
		}
	} else if totalPatch != nil {
		if err := s.Meta.Edit(ctx, series, *totalPatch); err != nil {
			return err
		}
	}
	for _, b := range books {
		if err := s.Meta.Edit(ctx, metadata.Target{Type: metadata.TargetBook, ID: b.id}, b.patch); err != nil {
			return err
		}
	}
	return saveManualVolumes(ctx, s.Store.DB, ref.ID, dropNumbers, upsert)
}

// ownedNumbers are the volume numbers of the books of a series.
func ownedNumbers(ctx context.Context, db *sql.DB, seriesID int64) (map[float64]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT number FROM books WHERE series_id = ? AND number IS NOT NULL`, seriesID)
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
func bookInSeries(ctx context.Context, db *sql.DB, bookID, seriesID int64) bool {
	var seriesOf sql.NullInt64
	err := db.QueryRowContext(ctx, `SELECT series_id FROM books WHERE id = ?`, bookID).Scan(&seriesOf)
	return err == nil && seriesOf.Valid && seriesOf.Int64 == seriesID
}

// saveManualVolumes deletes the hand-kept rows of the dropped numbers and stores the others, all in one
// transaction.
func saveManualVolumes(ctx context.Context, db *sql.DB, seriesID int64, drop []float64, upsert []requests.ManualVolume) error {
	tx, err := db.BeginTx(ctx, nil)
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
