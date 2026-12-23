package server

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"slices"
	"time"
	_ "time/tzdata" // the container has no time zone database
)

// The reading log: the hours in which a user read and the books they finished (see
// migrations/0045_reading_log.sql). Times are given as they are stored in the database, UTC
// "2006-01-02 15:04:05". Bulk marking of a series is not reading and records nothing.

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// storedProgress is what a read_progress row said before a write.
type storedProgress struct {
	percent   float64
	completed bool
}

// progressBefore reads the row a write is about to replace, nil without one. Call it in the
// transaction that writes.
func progressBefore(ctx context.Context, tx *sql.Tx, userID, bookID int64) (*storedProgress, error) {
	var p storedProgress
	err := tx.QueryRowContext(ctx, `SELECT percent, completed FROM read_progress WHERE user_id = ? AND book_id = ?`,
		userID, bookID).Scan(&p.percent, &p.completed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}

// recordProgress logs an applied write of a reader or device. Merely opening a book is not reading:
// the hour counts only if the position moved. A book that becomes completed is a finish.
func recordProgress(ctx context.Context, ex execer, userID, bookID int64, prev *storedProgress, percent float64, completed bool, at string) error {
	moved := prev == nil && percent > 0 || prev != nil && math.Abs(percent-prev.percent) > 1e-9
	if moved {
		if _, err := ex.ExecContext(ctx, `INSERT OR IGNORE INTO reading_hours (user_id, hour) VALUES (?, substr(?, 1, 13))`,
			userID, at); err != nil {
			return err
		}
	}
	if completed && (prev == nil || !prev.completed) {
		return recordFinish(ctx, ex, userID, bookID, at)
	}
	return nil
}

// restoredProgress logs a state that PUT /progress/restore wrote. Back to not completed takes back the
// finish that marking it read made. Back to completed after reading brings back the finish that marking it
// unread removed, unless the book still has one. Never an hour: undoing is not reading.
func restoredProgress(ctx context.Context, ex execer, userID int64, p progressState, at string) error {
	if !p.Completed {
		return undoFinish(ctx, ex, userID, p.BookID)
	}
	if p.Locator == "" { // only ever ticked as read
		return nil
	}
	_, err := ex.ExecContext(ctx, `INSERT INTO reading_finishes (user_id, book_id, finished_at)
		SELECT ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM reading_finishes WHERE user_id = ? AND book_id = ?)`,
		userID, p.BookID, at, userID, p.BookID)
	return err
}

// recordFinish adds a finish, unless the book was finished in the 7 days before: paging back from
// the last page and forward again is one finish.
func recordFinish(ctx context.Context, ex execer, userID, bookID int64, at string) error {
	_, err := ex.ExecContext(ctx, `INSERT INTO reading_finishes (user_id, book_id, finished_at)
		SELECT ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM reading_finishes
			WHERE user_id = ? AND book_id = ? AND finished_at > datetime(?, '-7 days'))`,
		userID, bookID, at, userID, bookID, at)
	return err
}

// undoFinish removes a finish of the last 24 hours: marking as unread then corrects a slip.
func undoFinish(ctx context.Context, ex execer, userID, bookID int64) error {
	_, err := ex.ExecContext(ctx, `DELETE FROM reading_finishes
		WHERE user_id = ? AND book_id = ? AND finished_at > datetime('now', '-24 hours')`, userID, bookID)
	return err
}

type readingYearJSON struct {
	Year       int     `json:"year"`
	Total      int     `json:"total"`
	Months     [12]int `json:"months"`
	Days       int     `json:"days"`
	Streak     int     `json:"streak"`
	BestStreak int     `json:"best_streak"`
}

// readingYearOf summarises the log as seen from the time zone loc at the time now.
func readingYearOf(hours, finishes []time.Time, now time.Time, loc *time.Location) readingYearJSON {
	// A local calendar day, as midnight UTC so that the next day is always 24 hours on.
	day := func(t time.Time) time.Time {
		y, m, d := t.In(loc).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	today := day(now)
	out := readingYearJSON{Year: today.Year()}
	for _, f := range finishes {
		if d := day(f); d.Year() == out.Year {
			out.Total++
			out.Months[d.Month()-1]++
		}
	}
	read := map[time.Time]bool{}
	for _, h := range hours {
		read[day(h)] = true
	}
	days := make([]time.Time, 0, len(read))
	for d := range read {
		days = append(days, d)
		if d.Year() == out.Year {
			out.Days++
		}
	}
	slices.SortFunc(days, time.Time.Compare)
	run := 0
	for i, d := range days {
		if i == 0 || !d.Equal(days[i-1].AddDate(0, 0, 1)) {
			run = 0
		}
		run++
		out.BestStreak = max(out.BestStreak, run)
	}
	d := today
	if !read[d] {
		d = d.AddDate(0, 0, -1) // today is not over yet
	}
	for ; read[d]; d = d.AddDate(0, 0, -1) {
		out.Streak++
	}
	return out
}

// readingYear answers GET /reading/year?tz= with the current user's year.
func (a *readerAPI) readingYear(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("tz") // empty means UTC
	loc, err := time.LoadLocation(name)
	if err != nil || name == "Local" {
		writeError(w, http.StatusBadRequest, "tz must be an IANA time zone name")
		return
	}
	uid := currentUser(r).ID
	hours, err := a.logTimes(r.Context(), "2006-01-02 15", `SELECT hour FROM reading_hours WHERE user_id = ?`, uid)
	if err != nil {
		serverError(w, err)
		return
	}
	finishes, err := a.logTimes(r.Context(), time.DateTime, `SELECT finished_at FROM reading_finishes WHERE user_id = ?`, uid)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, readingYearOf(hours, finishes, time.Now(), loc))
}

func (a *readerAPI) logTimes(ctx context.Context, layout, query string, userID int64) ([]time.Time, error) {
	rows, err := a.db.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		t, err := time.Parse(layout, s)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
