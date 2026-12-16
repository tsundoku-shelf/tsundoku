package metadata

import (
	"context"
	"database/sql"
	"strconv"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

type renumberEnv struct {
	t  *testing.T
	db *sql.DB
}

func newRenumberEnv(t *testing.T) *renumberEnv {
	t.Helper()
	conn, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	e := &renumberEnv{t, conn}
	e.exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'Books', '/b', 'book')`)
	e.exec(`INSERT INTO series (id, library_id, title, sort_title) VALUES (1, 1, 'Die Tribute von Panem', 'Tribute')`)
	return e
}

func (e *renumberEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *renumberEnv) book(id int64, title string, number any) {
	e.t.Helper()
	e.exec(`INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES (?, 1, 1, ?, 'epub', ?, ?, 1)`,
		id, "/b/"+title+"-"+strconv.FormatInt(id, 10)+".epub", title, number)
}

func (e *renumberEnv) number(id int64) (n sql.NullFloat64) {
	e.t.Helper()
	if err := e.db.QueryRow(`SELECT number FROM books WHERE id = ?`, id).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// hungerGames returns the volumes as the provider gives them, run through mergeKnownVolumes.
func (e *renumberEnv) volumes(titles ...string) []knownVolume {
	e.t.Helper()
	var list []VolumeMetadata
	for i, t := range titles {
		list = append(list, VolumeMetadata{Number: float64(i + 1), Title: t})
	}
	known, err := mergeKnownVolumes(context.Background(), e.db, 1, []providerVolumes{{provider: "p", series: "Die Tribute von Panem", list: list}}, "de")
	if err != nil {
		e.t.Fatal(err)
	}
	return known
}

func (e *renumberEnv) run(vols []knownVolume) []Renumbering {
	e.t.Helper()
	ctx := context.Background()
	plan, err := planRenumber(ctx, e.db, 1, vols)
	if err != nil {
		e.t.Fatal(err)
	}
	done, err := applyRenumbering(ctx, e.db, 1, plan)
	if err != nil {
		e.t.Fatal(err)
	}
	return done
}

var panem = []string{"Die Tribute von Panem – Tödliche Spiele", "Gefährliche Liebe", "Flammender Zorn",
	"Das Lied von Vogel und Schlange", "Der Tag bricht an"}

func (e *renumberEnv) panemBooks() {
	e.book(1, "Die Tribute von Panem 1: Tödliche Spiele", 1)
	e.book(2, "Die Tribute von Panem 2: Gefährliche Liebe", 2)
	e.book(3, "Die Tribute von Panem 3: Flammender Zorn", 3)
}

func TestRenumberHungerGames(t *testing.T) {
	e := newRenumberEnv(t)
	e.panemBooks()
	e.book(4, "Die Tribute von Panem 4: Das Lied von Vogel und Schlange", 0.0)
	e.book(5, "Der Tag bricht an", 0.5)
	done := e.run(e.volumes(panem...))
	if len(done) != 2 {
		t.Fatalf("done: %+v", done)
	}
	if e.number(4).Float64 != 4 || e.number(5).Float64 != 5 {
		t.Errorf("numbers: %v %v", e.number(4), e.number(5))
	}
	if e.number(1).Float64 != 1 || e.number(3).Float64 != 3 {
		t.Error("matching books moved")
	}
	// The number is marked as written by the provider, so the scanner's file name rule leaves it alone.
	var kind, prov string
	if err := e.db.QueryRow(`SELECT kind, provider FROM metadata_field_sources WHERE target_type='book' AND target_id=4 AND field='number'`).Scan(&kind, &prov); err != nil || kind != "provider" || prov != "p" {
		t.Errorf("source: %q %q %v", kind, prov, err)
	}
	// A second run changes nothing.
	if again := e.run(e.volumes(panem...)); len(again) != 0 {
		t.Errorf("second run: %+v", again)
	}
}

func TestRenumberUsesLookupTitles(t *testing.T) {
	e := newRenumberEnv(t)
	e.panemBooks()
	e.book(4, "Das Lied von Vogel und Schlange", 0.0)
	vols := e.volumes("Die Tribute von Panem – Tödliche Spiele", "Gefährliche Liebe", "Flammender Zorn", "The Ballad of Songbirds and Snakes")
	e.exec(`INSERT INTO series_volume_lookups (series_id, number, language, title, provider) VALUES (1, 4, 'de', 'Die Tribute von Panem 4: Das Lied von Vogel und Schlange', 'x')`)
	if done := e.run(vols); len(done) != 1 || e.number(4).Float64 != 4 {
		t.Errorf("done %+v, number %v", done, e.number(4))
	}
}

func TestRenumberLeavesLockedBooks(t *testing.T) {
	for name, setup := range map[string]string{
		"locked": `INSERT INTO book_locked_fields (book_id, field) VALUES (4, 'number')`,
		"manual": `INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES ('book', 4, 'number', '', 'manual')`,
		"series": `UPDATE books SET series_manual = 1 WHERE id = 4`,
		"alias":  `INSERT INTO book_locked_fields (book_id, field) VALUES (4, 'index')`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newRenumberEnv(t)
			e.panemBooks()
			e.book(4, "Das Lied von Vogel und Schlange", 0.0)
			e.exec(setup)
			if done := e.run(e.volumes(panem...)); len(done) != 0 || e.number(4).Float64 != 0 {
				t.Errorf("moved: %+v %v", done, e.number(4))
			}
		})
	}
}

func TestRenumberSkipsGenericTitle(t *testing.T) {
	e := newRenumberEnv(t)
	e.panemBooks()
	e.book(4, "Band 4", 0.5)
	e.book(5, "Die Tribute von Panem 5", 0.0)
	if done := e.run(e.volumes(panem...)); len(done) != 0 {
		t.Errorf("moved: %+v", done)
	}
}

func TestRenumberAmbiguous(t *testing.T) {
	e := newRenumberEnv(t)
	e.book(1, "Das Lied von Vogel und Schlange", 0.0)
	vols := e.volumes("Das Lied von Vogel und Schlange", "Das Lied von Vogel und Schlange 2")
	if done := e.run(vols); len(done) != 0 {
		t.Errorf("moved: %+v", done)
	}
	// Two books claim the same volume with the same score: neither moves.
	e = newRenumberEnv(t)
	e.book(1, "Der Tag bricht an", 0.0)
	e.book(2, "Der Tag bricht an", 0.5)
	if done := e.run(e.volumes(panem...)); len(done) != 0 {
		t.Errorf("both claim volume 5: %+v", done)
	}
}

func TestRenumberConflict(t *testing.T) {
	e := newRenumberEnv(t)
	e.panemBooks()
	e.book(4, "Das Lied von Vogel und Schlange", 5.0) // wrong, but a well matching book sits on 4:
	e.book(6, "Das Lied von Vogel und Schlange", 4.0)
	e.book(7, "Der Tag bricht an", 0.0)
	e.book(8, "Der Tag bricht an", 5.0) // 5 is taken by a well matching book
	done := e.run(e.volumes(panem...))
	for _, r := range done {
		if r.BookID == 7 {
			t.Errorf("book 7 moved onto an occupied number: %+v", r)
		}
	}
	if e.number(7).Float64 != 0 {
		t.Errorf("book 7: %v", e.number(7))
	}
}

func TestRenumberSwap(t *testing.T) {
	e := newRenumberEnv(t)
	e.book(1, "Gefährliche Liebe", 1)
	e.book(2, "Die Tribute von Panem – Tödliche Spiele", 2)
	done := e.run(e.volumes(panem...))
	if len(done) != 2 || e.number(1).Float64 != 2 || e.number(2).Float64 != 1 {
		t.Errorf("swap: %+v %v %v", done, e.number(1), e.number(2))
	}
}

func TestMergeKnownVolumesDropsTitlesInOtherLanguages(t *testing.T) {
	e := newRenumberEnv(t)
	lists := []providerVolumes{
		{provider: "wikipedia", series: "Die Tribute von Panem", list: []VolumeMetadata{
			{Number: 1, Title: "Hunger Games", Language: "en", ReleaseDate: "2008-09-14"},
			{Number: 2, Title: "Catching Fire", Language: "en"},
		}},
	}
	known, err := mergeKnownVolumes(context.Background(), e.db, 1, lists, "de")
	if err != nil {
		t.Fatal(err)
	}
	if len(known) != 2 || known[0].title != "" || known[0].date != "2008-09-14" || known[1].title != "" || known[1].number != 2 {
		t.Fatalf("%+v", known)
	}
	// A German provider's volume is not an English one: the title goes, the number stays.
	known, err = mergeKnownVolumes(context.Background(), e.db, 1, []providerVolumes{
		{provider: "dnb", list: []VolumeMetadata{{Number: 9, Title: "Überfallen", ReleaseDate: "2020"}}},
		{provider: "hardcover", list: []VolumeMetadata{{Number: 9, Title: "Staked", Language: "en"}}},
	}, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(known) != 1 || known[0].title != "Staked" || known[0].date != "2020" {
		t.Fatalf("%+v", known)
	}
	if !needsLocalization("dnb", "", "de", "en") {
		t.Fatal("a volume without a title must be looked up")
	}
}

func TestMergeKnownVolumesCarriesAuthors(t *testing.T) {
	e := newRenumberEnv(t)
	list1 := []VolumeMetadata{{Number: 1, Title: "A"}, {Number: 2, Title: "B", Authors: []string{" Jon Canter ", "John Lloyd", "John Lloyd"}}}
	list2 := []VolumeMetadata{{Number: 1, Title: "A", Authors: []string{"Douglas Adams"}}, {Number: 2, Authors: []string{"Other"}}}
	known, err := mergeKnownVolumes(context.Background(), e.db, 1, []providerVolumes{{provider: "p", list: list1}, {provider: "q", list: list2}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(known) != 2 || known[0].author != "Douglas Adams" || known[1].author != "Jon Canter, John Lloyd" {
		t.Errorf("%+v", known)
	}
}
