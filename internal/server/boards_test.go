package server

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func (e *searchEnv) do(user, method, path, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Test-User", user)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *searchEnv) must(want int, user, method, path, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	rec := e.do(user, method, path, body)
	if rec.Code != want {
		e.t.Fatalf("%s %s %s %s = %d, want %d: %s", user, method, path, body, rec.Code, want, rec.Body)
	}
	return rec
}

func (e *searchEnv) newBoard(user, body string) boardJSON {
	e.t.Helper()
	var b boardJSON
	if err := json.Unmarshal(e.must(201, user, "POST", "/boards", body).Body.Bytes(), &b); err != nil {
		e.t.Fatal(err)
	}
	return b
}

func (e *searchEnv) boards(user, query string) []boardJSON {
	e.t.Helper()
	var out []boardJSON
	if err := json.Unmarshal(e.must(200, user, "GET", "/boards"+query, "").Body.Bytes(), &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

// summary is "name:count" per board, with "*" where the asked item is on it.
func summary(list []boardJSON) []string {
	out := []string{}
	for _, b := range list {
		s := fmt.Sprintf("%s:%d", b.Name, b.ItemCount)
		if b.Contains != nil && *b.Contains {
			s += "*"
		}
		out = append(out, s)
	}
	return out
}

func wantBoards(t *testing.T, e *searchEnv, user, query string, want ...string) {
	t.Helper()
	if got := summary(e.boards(user, query)); !slices.Equal(got, want) {
		t.Errorf("%s GET /boards%s = %v, want %v", user, query, got, want)
	}
}

func wantItems(t *testing.T, e *searchEnv, user string, board int64, query string, want ...string) {
	t.Helper()
	code, out := e.items(user, fmt.Sprintf("/boards/%d/items%s", board, query))
	if code != 200 {
		t.Fatalf("items %s: status %d", query, code)
	}
	if got := out.names(out); !slices.Equal(got, want) || out.Total != len(want) {
		t.Errorf("%s items%s: got %q (total %d), want %q", user, query, got, out.Total, want)
	}
}

func (e *searchEnv) add(user string, board int64, body string) {
	e.t.Helper()
	e.must(204, user, "PUT", fmt.Sprintf("/boards/%d/items", board), body)
}

func TestBoardsCRUD(t *testing.T) {
	e := newSearchEnv(t)
	wantBoards(t, e, "reader", "")
	if body := strings.TrimSpace(e.do("reader", "GET", "/boards", "").Body.String()); body != "[]" {
		t.Errorf("empty list = %s", body)
	}
	a := e.newBoard("reader", `{"name":"  Lieblinge  "}`)
	if a.Name != "Lieblinge" || a.ItemCount != 0 || a.Contains != nil {
		t.Errorf("created %+v", a)
	}
	b := e.newBoard("reader", `{"name":"Später","series_id":1}`)
	c := e.newBoard("reader", `{"name":"Ärger","book_id":2}`)
	wantBoards(t, e, "reader", "", "Lieblinge:0", "Später:1", "Ärger:1")
	wantBoards(t, e, "reader", "?series=1", "Lieblinge:0", "Später:1*", "Ärger:1")
	wantBoards(t, e, "reader", "?book=2", "Lieblinge:0", "Später:1", "Ärger:1*")
	if s := e.do("reader", "GET", "/boards", "").Body.String(); strings.Contains(s, "contains") {
		t.Errorf("contains without a question: %s", s)
	}
	e.must(400, "reader", "GET", "/boards?series=x", "")
	e.must(400, "reader", "GET", "/boards?series=1&book=2", "")

	// Names: length in runes, no control characters, unique without case, also beyond ASCII.
	for _, bad := range []string{`""`, `"   "`, `"a\nb"`, `"a\u0000"`, `"` + strings.Repeat("ä", 61) + `"`} {
		rec := e.must(400, "reader", "POST", "/boards", `{"name":`+bad+`}`)
		if !strings.Contains(rec.Body.String(), "name must have 1 to 60 characters") {
			t.Errorf("%s: %s", bad, rec.Body)
		}
	}
	e.newBoard("reader", `{"name":"`+strings.Repeat("ä", 60)+`"}`)
	for _, dup := range []string{"lieblinge", "ärger", "ÄRGER", "A\u0308rger"} {
		rec := e.must(409, "reader", "POST", "/boards", `{"name":"`+dup+`"}`)
		if !strings.Contains(rec.Body.String(), "a board with this name already exists") {
			t.Errorf("%s: %s", dup, rec.Body)
		}
	}
	e.must(400, "reader", "POST", "/boards", `{"name":"x","series_id":1,"book_id":2}`)
	e.must(400, "reader", "POST", "/boards", `{"name":"`+strings.Repeat("x", 70<<10)+`"}`)

	e.must(409, "reader", "PATCH", fmt.Sprintf("/boards/%d", b.ID), `{"name":"LIEBLINGE"}`)
	e.must(400, "reader", "PATCH", fmt.Sprintf("/boards/%d", b.ID), `{"name":""}`)
	rec := e.must(200, "reader", "PATCH", fmt.Sprintf("/boards/%d", b.ID), `{"name":"SPÄTER"}`)
	if !strings.Contains(rec.Body.String(), `"name":"SPÄTER","item_count":1}`) {
		t.Errorf("renamed: %s", rec.Body)
	}

	e.must(204, "reader", "DELETE", fmt.Sprintf("/boards/%d", a.ID), "")
	e.must(404, "reader", "DELETE", fmt.Sprintf("/boards/%d", a.ID), "")
	e.must(204, "reader", "PUT", "/boards/order", fmt.Sprintf(`{"ids":[%d]}`, c.ID))
	wantBoards(t, e, "reader", "", "Ärger:1", "SPÄTER:1", strings.Repeat("ä", 60)+":0")
	e.must(400, "reader", "PUT", "/boards/order", fmt.Sprintf(`{"ids":[%d,%d]}`, b.ID, a.ID))
}

func TestBoardsIsolation(t *testing.T) {
	e := newSearchEnv(t)
	own := e.newBoard("reader", `{"name":"Mine","series_id":1}`)
	// The same name is free for another user.
	other := e.newBoard("admin", `{"name":"Mine"}`)
	wantBoards(t, e, "admin", "?series=1", "Mine:0")
	p := fmt.Sprintf("/boards/%d", own.ID)
	for _, req := range [][3]string{
		{"PATCH", p, `{"name":"x"}`},
		{"DELETE", p, ""},
		{"GET", p + "/items", ""},
		{"PUT", p + "/items", `{"series_id":1}`},
		{"DELETE", p + "/items/series/1", ""},
		{"DELETE", p + "/items/book/1", ""},
		{"PUT", p + "/items/order", `{"items":[]}`},
	} {
		for _, user := range []string{"admin", "kid"} { // not even an admin
			rec := e.must(404, user, req[0], req[1], req[2])
			if !strings.Contains(rec.Body.String(), "board not found") {
				t.Errorf("%s %s: %s", req[0], req[1], rec.Body)
			}
		}
	}
	e.must(400, "reader", "PUT", "/boards/order", fmt.Sprintf(`{"ids":[%d]}`, other.ID))
	wantBoards(t, e, "reader", "", "Mine:1")
}

func TestBoardsVisibility(t *testing.T) {
	e := newSearchEnv(t)
	// Series 2 is adult, library 2 (series 3, books 4 and 5) is not assigned to reader and kid.
	kid := e.newBoard("kid", `{"name":"K"}`)
	p := fmt.Sprintf("/boards/%d/items", kid.ID)
	for body, msg := range map[string]string{
		`{"series_id":2}`: "series not found", `{"series_id":3}`: "series not found", `{"series_id":99}`: "series not found",
		`{"book_id":4}`: "book not found", `{"book_id":5}`: "book not found", `{"book_id":99}`: "book not found",
	} {
		if rec := e.must(404, "kid", "PUT", p, body); !strings.Contains(rec.Body.String(), msg) {
			t.Errorf("%s: %s", body, rec.Body)
		}
		e.must(404, "kid", "POST", "/boards", `{"name":"N",`+body[1:])
	}
	e.must(400, "kid", "PUT", p, `{}`)
	e.must(400, "kid", "PUT", p, `{"series_id":1,"book_id":1}`)
	wantBoards(t, e, "kid", "", "K:0") // a refused item makes no board

	// A reader loses access: hidden entries leave the list and the counts, but stay on the board.
	e.exec(`INSERT INTO user_libraries (user_id, library_id) VALUES (2, 2)`)
	b := e.newBoard("reader", `{"name":"R","series_id":2}`)
	for _, body := range []string{`{"series_id":3}`, `{"book_id":4}`, `{"book_id":5}`, `{"series_id":1}`} {
		e.add("reader", b.ID, body)
	}
	wantBoards(t, e, "reader", "?book=4", "R:5*")
	e.exec(`DELETE FROM user_libraries WHERE user_id = 2 AND library_id = 2`)
	wantBoards(t, e, "reader", "?book=4", "R:2")
	wantBoards(t, e, "reader", "?series=3", "R:2")
	for _, sort := range []string{"own", "title", "author", "added", "read", "year"} {
		_, out := e.items("reader", fmt.Sprintf("/boards/%d/items?sort=%s", b.ID, sort))
		if out.Total != 2 {
			t.Errorf("%s: %v", sort, out.names(out))
		}
	}
	e.exec(`UPDATE users SET max_age_rating = 10 WHERE id = 2`)
	age := 10
	e.users["reader"].MaxAgeRating = &age
	e.users["reader"].AllowUnrated = true
	wantBoards(t, e, "reader", "", "R:1")
	wantItems(t, e, "reader", b.ID, "", "s:Drachenreiter")

	// Reordering the visible entries keeps the hidden ones behind them, in their order.
	e.must(204, "reader", "PUT", fmt.Sprintf("/boards/%d/items/order", b.ID), `{"items":[{"type":"series","id":1}]}`)
	e.users["reader"].MaxAgeRating = nil
	e.exec(`INSERT INTO user_libraries (user_id, library_id) VALUES (2, 2)`)
	wantItems(t, e, "reader", b.ID, "", "s:Drachenreiter", "s:Tränen der Nacht", "s:Dune Chronicles", "b:Dune", "b:Book One")
}

func TestBoardsItemsAndOrder(t *testing.T) {
	e := newSearchEnv(t)
	b := e.newBoard("admin", `{"name":"B","series_id":1}`)
	p := fmt.Sprintf("/boards/%d/items", b.ID)
	e.add("admin", b.ID, `{"book_id":4}`)
	e.add("admin", b.ID, `{"book_id":2}`)
	e.add("admin", b.ID, `{"series_id":1}`) // already there: stays first
	e.add("admin", b.ID, `{"book_id":4}`)
	wantBoards(t, e, "admin", "", "B:3")
	wantItems(t, e, "admin", b.ID, "", "s:Drachenreiter", "b:Dune", "b:Band 2")
	wantItems(t, e, "admin", b.ID, "?sort=nonsense", "s:Drachenreiter", "b:Dune", "b:Band 2")
	wantItems(t, e, "admin", b.ID, "?sort=own&order=desc", "b:Band 2", "b:Dune", "s:Drachenreiter")

	// Listed first; unknown and repeated entries are ignored, the rest follows in its order.
	e.must(204, "admin", "PUT", p+"/order", `{"items":[{"type":"book","id":2},{"type":"series","id":99},{"type":"book","id":1},{"type":"book","id":2}]}`)
	wantItems(t, e, "admin", b.ID, "", "b:Band 2", "s:Drachenreiter", "b:Dune")

	// The single volume carries what the client needs; both kinds say their library.
	e.exec(`INSERT INTO read_progress (user_id, book_id, locator, percent) VALUES (1, 2, 'x', 0.5)`)
	var out struct {
		Sort, Order string
		Items       []itemJSON
	}
	if err := json.Unmarshal(e.must(200, "admin", "GET", p, "").Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Sort != "own" || out.Order != "asc" {
		t.Errorf("sort %q %q", out.Sort, out.Order)
	}
	v := out.Items[0].Book
	if v.LibraryID != 1 || v.SeriesID == nil || *v.SeriesID != 1 || v.Number == nil || *v.Number != 2 ||
		v.SeriesTitle == nil || *v.SeriesTitle != "Drachenreiter" || v.Progress == nil || v.Progress.Percent != 0.5 {
		t.Errorf("single volume %+v", v)
	}
	s := out.Items[1].Series
	if s.LibraryID != 1 || len(s.VolumeCovers) != 2 || len(s.VolumeProgress) != 2 || s.VolumeProgress[1] != 0.5 {
		t.Errorf("series %+v", s)
	}
	if u := out.Items[2].Book; u.LibraryID != 2 || u.SeriesID != nil || len(u.Authors) != 1 {
		t.Errorf("standalone %+v", u)
	}
	// A one-shot series comes with its volume.
	e.exec(`UPDATE series SET status = 'ended' WHERE id = 3`)
	e.add("admin", b.ID, `{"series_id":3}`)
	e.exec(`UPDATE books SET path = '/lib/n/Dune Chronicles.epub' WHERE id = 5`)
	if s := e.must(200, "admin", "GET", p, "").Body.String(); !strings.Contains(s, `"one_shot":{"id":5,`) {
		t.Errorf("no one_shot: %s", s)
	}

	for range 2 { // idempotent
		e.must(204, "admin", "DELETE", p+"/series/1", "")
		e.must(204, "admin", "DELETE", p+"/book/4", "")
	}
	e.must(400, "admin", "DELETE", p+"/book/x", "")
	wantItems(t, e, "admin", b.ID, "", "b:Band 2", "s:Dune Chronicles")

	// Deleted books and series leave the boards; a deleted board or user takes its entries.
	e.add("admin", b.ID, `{"series_id":1}`)
	e.exec(`DELETE FROM books WHERE id = 2`)
	e.exec(`DELETE FROM books WHERE id = 5`)
	e.exec(`DELETE FROM series WHERE id = 3`)
	wantItems(t, e, "admin", b.ID, "", "s:Drachenreiter")
	e.must(204, "admin", "DELETE", fmt.Sprintf("/boards/%d", b.ID), "")
	r := e.newBoard("reader", `{"name":"R","series_id":1}`)
	e.exec(`DELETE FROM users WHERE id = ?`, 2)
	var n int
	if err := e.db.QueryRow(`SELECT (SELECT COUNT(*) FROM board_items) + (SELECT COUNT(*) FROM boards WHERE id = ?)`, r.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("left over: %d %v", n, err)
	}
}

func TestBoardsSortModes(t *testing.T) {
	e := sortFixture(t)
	// A series "Alpha" with volumes 2 and 10, beside the single volumes of it.
	e.exec(`INSERT INTO books (id, series_id, library_id, path, format, title, number, size_bytes, year, created_at) VALUES
		(32, 10, 1, '/lib/m/a10', 'cbz', 'A10', 10, 1, 1980, '2024-06-01 00:00:00')`)
	e.exec(`UPDATE books SET year = 1965, created_at = '2023-01-01 00:00:00' WHERE id = 4`)
	b := e.newBoard("admin", `{"name":"S"}`)
	for _, body := range []string{`{"book_id":32}`, `{"book_id":4}`, `{"series_id":1}`, `{"book_id":31}`, `{"series_id":10}`, `{"book_id":20}`} {
		e.add("admin", b.ID, body)
	}
	// Alpha (series), Alpha 2, Alpha 10, Drachenreiter, Dune (library 2), Gamma.
	title := []string{"s:Alpha", "b:A2", "b:A10", "s:Drachenreiter", "b:Dune", "b:Gamma"}
	wantItems(t, e, "admin", b.ID, "?sort=title", title...)
	rev := slices.Clone(title)
	slices.Reverse(rev)
	wantItems(t, e, "admin", b.ID, "?sort=title&order=desc", rev...)
	// Abel/Funke/Herbert/Zorn: Drachenreiter and Gamma "funke", Dune "frank herbert", Alpha and its volumes "zed zorn".
	wantItems(t, e, "admin", b.ID, "?sort=author", "b:Dune", "s:Drachenreiter", "b:Gamma", "s:Alpha", "b:A2", "b:A10")
	wantItems(t, e, "admin", b.ID, "?sort=added", "s:Alpha", "b:A10", "s:Drachenreiter", "b:Gamma", "b:A2", "b:Dune")
	wantItems(t, e, "admin", b.ID, "?sort=year", "b:A2", "s:Alpha", "b:Gamma", "s:Drachenreiter", "b:A10", "b:Dune")
	e.exec(`INSERT INTO read_progress (user_id, book_id, locator, percent, updated_at) VALUES
		(1, 1, 'x', 1, '2024-01-01 00:00:00'), (1, 4, 'x', 1, '2024-03-01 00:00:00'), (1, 31, 'x', 1, '2024-02-01 00:00:00')`)
	// The series Alpha counts its volume 31; unread ones follow by title.
	wantItems(t, e, "admin", b.ID, "?sort=read", "b:Dune", "s:Alpha", "b:A2", "s:Drachenreiter", "b:A10", "b:Gamma")
	// The library's own sorting is unchanged.
	wantOrder(t, e, "admin", "?sort=title", "s:Alpha", "s:Beta", "s:Drachenreiter", "b:Gamma", "s:Tränen der Nacht", "b:Tränenmeer")
}

func TestBoardsLimits(t *testing.T) {
	e := newSearchEnv(t)
	e.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 99)
		INSERT INTO boards (user_id, name, name_key, position) SELECT 2, 'n' || i, 'n' || i, i FROM n`)
	b := e.newBoard("reader", `{"name":"hundredth"}`)
	rec := e.must(400, "reader", "POST", "/boards", `{"name":"one more"}`)
	if !strings.Contains(rec.Body.String(), "at most 100 boards") {
		t.Errorf("boards: %s", rec.Body)
	}

	e.exec(`WITH RECURSIVE n(i) AS (SELECT 1000 UNION ALL SELECT i + 1 FROM n WHERE i < 2998)
		INSERT INTO books (id, library_id, path, format, title, size_bytes) SELECT i, 1, '/lib/m/x' || i, 'epub', 'x' || i, 1 FROM n`)
	e.exec(`INSERT INTO board_items (board_id, book_id, position) SELECT ?, id, id FROM books WHERE id >= 1000`, b.ID)
	e.add("reader", b.ID, `{"series_id":1}`)
	p := fmt.Sprintf("/boards/%d/items", b.ID)
	rec = e.must(400, "reader", "PUT", p, `{"book_id":1}`)
	if !strings.Contains(rec.Body.String(), "at most 2000 items") {
		t.Errorf("items: %s", rec.Body)
	}
	e.add("reader", b.ID, `{"series_id":1}`) // already there: fine on a full board

	// A full board can be listed and reordered.
	var order []string
	for i := 2998; i >= 1000; i-- {
		order = append(order, fmt.Sprintf(`{"type":"book","id":%d}`, i))
	}
	order = append(order, `{"type":"series","id":1}`)
	e.must(204, "reader", "PUT", p+"/order", `{"items":[`+strings.Join(order, ",")+`]}`)
	_, out := e.items("reader", p)
	if out.Total != 2000 || out.Items[0].Book.ID != 2998 || out.Items[1999].Series == nil {
		t.Errorf("total %d", out.Total)
	}
}

func TestBoardsSortPref(t *testing.T) {
	e := newSearchEnv(t)
	e.must(204, "kid", "PUT", "/library-sort/boards", `{"sort":"own"}`)
	if s := e.must(200, "kid", "GET", "/library-sort", "").Body.String(); !strings.Contains(s, `"boards":{"sort":"own","order":"asc","hide_read":false}`) {
		t.Errorf("saved: %s", s)
	}
	e.must(204, "kid", "PUT", "/library-sort/boards", `{"sort":"added","hide_read":true}`)
	if s := e.must(200, "kid", "GET", "/library-sort", "").Body.String(); !strings.Contains(s, `"boards":{"sort":"added","order":"desc","hide_read":true}`) {
		t.Errorf("saved: %s", s)
	}
	e.must(400, "kid", "PUT", "/library-sort/boards", `{"sort":"nonsense"}`)
	e.must(400, "kid", "PUT", "/library-sort/all", `{"sort":"own"}`)
	e.must(400, "kid", "PUT", "/library-sort/1", `{"sort":"own"}`)
	e.must(204, "kid", "DELETE", "/library-sort/boards", "")
}
