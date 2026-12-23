package library

import (
	"context"
	"database/sql"
	"log/slog"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

// failingRows answers every query with one row and then an error, and records what is written.
type failingRows struct {
	*sql.DB
	row   string // the columns of the good row
	bad   string // the same columns, failing when the row is reached
	wrote bool
}

func (f *failingRows) QueryContext(ctx context.Context, _ string, _ ...any) (*sql.Rows, error) {
	return f.DB.QueryContext(ctx, "SELECT "+f.row+" UNION ALL SELECT "+f.bad)
}

func (f *failingRows) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	f.wrote = true
	return f.DB.ExecContext(ctx, q, args...)
}

func TestRowsEndingEarlyAreAnError(t *testing.T) {
	conn, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	ctx := context.Background()
	const overflow = "abs(-9223372036854775807 - 1)" // fails when evaluated
	one := func() *failingRows { return &failingRows{DB: conn, row: "1", bad: overflow} }
	two := func() *failingRows { return &failingRows{DB: conn, row: "1, 1", bad: "2, " + overflow} }
	write := func(f *failingRows) func(func(bannerDB) error) error {
		return func(fn func(bannerDB) error) error { return fn(f) }
	}

	t.Run("SeriesTags", func(t *testing.T) {
		f := &failingRows{DB: conn, row: "'genre', 'a'", bad: "'genre', " + overflow}
		if genres, _, err := SeriesTags(ctx, f, 1); err == nil || genres != nil {
			t.Errorf("genres %q, err %v", genres, err)
		}
	})
	t.Run("RemoveEmptySeries", func(t *testing.T) {
		f := one()
		if _, err := RemoveEmptySeries(ctx, f, "", 1); err == nil || f.wrote {
			t.Errorf("err %v, wrote %v", err, f.wrote)
		}
	})
	t.Run("generateBanners", func(t *testing.T) {
		f := one()
		if _, err := generateBanners(ctx, f, t.TempDir(), 0, slog.Default(), write(f)); err == nil {
			t.Error("no error")
		}
	})
	t.Run("refreshBannerFocus", func(t *testing.T) {
		f := two()
		if _, err := refreshBannerFocus(ctx, f, t.TempDir(), 0, 0, slog.Default(), write(f)); err == nil || f.wrote {
			t.Errorf("err %v, wrote %v", err, f.wrote)
		}
	})
}
