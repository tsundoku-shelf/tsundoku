package library_test

import (
	"context"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

func TestDeleteKeepsTheLibraryWhenItsBooksCannotBeListed(t *testing.T) {
	for _, table := range []string{"books", "series"} {
		t.Run(table, func(t *testing.T) {
			e := newEnv(t, library.KindBook)
			// The IDs cannot be read from a view without them; everything else still works.
			for _, q := range []string{
				`ALTER TABLE ` + table + ` RENAME TO hidden`,
				`CREATE VIEW ` + table + ` AS SELECT 'x' AS id, ` + e.str(`SELECT CAST(id AS TEXT) FROM libraries`) + ` AS library_id`,
			} {
				if _, err := e.db.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			if err := e.service().Delete(context.Background(), e.lib.ID); err == nil {
				t.Error("no error")
			}
			if n := e.count(`SELECT COUNT(*) FROM libraries`); n != 1 {
				t.Errorf("libraries = %d", n)
			}
		})
	}
}
