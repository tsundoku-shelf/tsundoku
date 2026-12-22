package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const (
	mark1 = "11111111-1111-4111-8111-111111111111"
	mark2 = "22222222-2222-4222-8222-222222222222"
	mark3 = "33333333-3333-4333-8333-333333333333"
)

func marksOf(t *testing.T, c *client, book int) []markJSON {
	t.Helper()
	var out struct {
		Marks []markJSON `json:"marks"`
	}
	rec := c.mustDo("GET", fmt.Sprintf("/api/v1/books/%d/marks", book), "", http.StatusOK)
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Marks
}

func markURL(book int, id string) string { return fmt.Sprintf("/api/v1/books/%d/marks/%s", book, id) }

func TestReaderMarks(t *testing.T) {
	_, _, reader, _ := readerFixture(t)
	if got := strings.TrimSpace(reader.mustDo("GET", "/api/v1/books/1/marks", "", 200).Body.String()); got != `{"marks":[]}` {
		t.Errorf("empty: %s", got)
	}
	note := `{"kind":"note","locator":"5","percent":0.5,"label":"One","quote":"q","text":"hello"}`
	for range 2 { // replayed requests change nothing
		reader.mustDo("PUT", markURL(1, mark1), note, http.StatusNoContent)
	}
	reader.mustDo("PUT", markURL(1, mark2), `{"kind":"bookmark","locator":"2","percent":0.2}`, http.StatusNoContent)
	reader.mustDo("PUT", markURL(1, mark3), `{"kind":"bookmark","locator":"9","percent":0.9,"label":"","quote":"","text":""}`, http.StatusNoContent)
	got := marksOf(t, reader, 1)
	if len(got) != 3 || got[0].ID != mark2 || got[1].ID != mark1 || got[2].ID != mark3 {
		t.Fatalf("order: %+v", got)
	}
	if m := got[1]; m.Kind != "note" || m.Locator != "5" || m.Label != "One" || m.Quote != "q" || m.Text != "hello" ||
		len(m.CreatedAt) != len("2006-01-02 15:04:05") || m.UpdatedAt != m.CreatedAt {
		t.Errorf("note: %+v", m)
	}
	reader.mustDo("PUT", markURL(1, mark1), `{"kind":"note","locator":"5","percent":0.5,"text":"changed"}`, http.StatusNoContent)
	if m := marksOf(t, reader, 1)[1]; m.Text != "changed" || m.CreatedAt != got[1].CreatedAt {
		t.Errorf("update: %+v", m)
	}
	// The kind stays.
	reader.mustDo("PUT", markURL(1, mark1), `{"kind":"bookmark","locator":"5","percent":0.5}`, http.StatusConflict)
	// An id of another book is refused and nothing changes.
	reader.mustDo("PUT", markURL(2, mark1), note, http.StatusConflict)
	reader.mustDo("DELETE", markURL(2, mark1), "", http.StatusNoContent)
	if len(marksOf(t, reader, 2)) != 0 || marksOf(t, reader, 1)[1].Text != "changed" {
		t.Error("another book changed the mark")
	}
	for range 2 {
		reader.mustDo("DELETE", markURL(1, mark1), "", http.StatusNoContent)
	}
	if got := marksOf(t, reader, 1); len(got) != 2 {
		t.Errorf("after delete: %+v", got)
	}
}

func TestReaderMarksUpdatedAt(t *testing.T) {
	_, _, reader, _ := readerFixture(t)
	put := func(text, at string, want int) {
		t.Helper()
		reader.mustDo("PUT", markURL(1, mark1), `{"kind":"note","locator":"1","percent":0.1,"text":"`+text+`","updated_at":"`+at+`"}`, want)
	}
	one := func() markJSON { return marksOf(t, reader, 1)[0] }
	put("x", "yesterday", http.StatusBadRequest)
	put("first", "2020-01-01T10:00:00+02:00", http.StatusNoContent)
	if m := one(); m.CreatedAt != "2020-01-01 08:00:00" || m.UpdatedAt != m.CreatedAt {
		t.Fatalf("new: %+v", m)
	}
	put("stale", "2019-01-01T00:00:00Z", http.StatusNoContent)
	if m := one(); m.Text != "first" {
		t.Errorf("stale change won: %+v", m)
	}
	put("newer", "2020-01-02T00:00:00.123Z", http.StatusNoContent)
	if m := one(); m.Text != "newer" || m.UpdatedAt != "2020-01-02 00:00:00" || m.CreatedAt != "2020-01-01 08:00:00" {
		t.Errorf("newer: %+v", m)
	}
	put("future", "2999-01-01T00:00:00Z", http.StatusNoContent)
	if m := one(); m.Text != "future" || m.UpdatedAt >= "2999" {
		t.Errorf("clamped: %+v", m)
	}
	reader.mustDo("PUT", markURL(1, mark1), `{"kind":"note","locator":"1","percent":0.1,"text":"plain"}`, http.StatusNoContent)
	if m := one(); m.Text != "plain" {
		t.Errorf("plain save: %+v", m)
	}
}

func TestReaderMarksAccess(t *testing.T) {
	ts, admin, reader, _ := readerFixture(t)
	// Two users may use the same id; each sees and changes only the own mark.
	admin.mustDo("PUT", markURL(1, mark1), `{"kind":"note","locator":"1","percent":0.1,"text":"admin"}`, http.StatusNoContent)
	if got := marksOf(t, reader, 1); len(got) != 0 {
		t.Errorf("foreign marks visible: %+v", got)
	}
	reader.mustDo("PUT", markURL(1, mark1), `{"kind":"note","locator":"2","percent":0.2,"text":"reader"}`, http.StatusNoContent)
	if a, r := marksOf(t, admin, 1), marksOf(t, reader, 1); len(a) != 1 || a[0].Text != "admin" || len(r) != 1 || r[0].Text != "reader" {
		t.Errorf("isolation: %+v %+v", a, r)
	}
	reader.mustDo("DELETE", markURL(1, mark1), "", http.StatusNoContent)
	if len(marksOf(t, admin, 1)) != 1 {
		t.Error("deleted another user's mark")
	}
	// Book 4 is in a library the reader may not see.
	reader.mustDo("GET", "/api/v1/books/4/marks", "", http.StatusNotFound)
	reader.mustDo("PUT", markURL(4, mark2), `{"kind":"bookmark","locator":"1","percent":0}`, http.StatusNotFound)
	reader.mustDo("DELETE", markURL(4, mark2), "", http.StatusNotFound)
	ts.client().mustDo("GET", "/api/v1/books/1/marks", "", http.StatusUnauthorized)

	// Deleting the book removes its marks.
	if _, err := ts.db.Exec(`DELETE FROM books WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM book_marks`).Scan(&n); err != nil || n != 0 {
		t.Errorf("marks left: %d %v", n, err)
	}
}

func TestReaderMarksValidation(t *testing.T) {
	_, _, reader, _ := readerFixture(t)
	long := func(n int) string { return strings.Repeat("x", n) }
	ok := `{"kind":"bookmark","locator":"1","percent":0.5}`
	for _, id := range []string{"1", long(36), mark1 + "0"} {
		reader.mustDo("PUT", markURL(1, id), ok, http.StatusBadRequest)
		reader.mustDo("DELETE", markURL(1, id), "", http.StatusBadRequest)
	}
	for name, body := range map[string]string{
		"no kind":            `{"locator":"1","percent":0.5}`,
		"bad kind":           `{"kind":"highlight","locator":"1","percent":0.5}`,
		"no locator":         `{"kind":"bookmark","percent":0.5}`,
		"long locator":       `{"kind":"bookmark","locator":"` + long(2049) + `","percent":0.5}`,
		"no percent":         `{"kind":"bookmark","locator":"1"}`,
		"percent high":       `{"kind":"bookmark","locator":"1","percent":1.1}`,
		"percent low":        `{"kind":"bookmark","locator":"1","percent":-0.1}`,
		"long label":         `{"kind":"bookmark","locator":"1","percent":0,"label":"` + long(501) + `"}`,
		"long quote":         `{"kind":"bookmark","locator":"1","percent":0,"quote":"` + long(8001) + `"}`,
		"long text":          `{"kind":"note","locator":"1","percent":0,"text":"` + long(20001) + `"}`,
		"blank note":         `{"kind":"note","locator":"1","percent":0,"text":" \n\t"}`,
		"bookmark with text": `{"kind":"bookmark","locator":"1","percent":0,"text":"x"}`,
		"unknown field":      `{"kind":"bookmark","locator":"1","percent":0,"id":"x"}`,
		"not JSON":           `x`,
	} {
		if rec := reader.do("PUT", markURL(1, mark1), body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// The limits themselves are accepted.
	reader.mustDo("PUT", markURL(1, mark2), `{"kind":"note","locator":"`+long(2048)+`","percent":1,"label":"`+long(500)+
		`","quote":"`+long(8000)+`","text":"`+long(20000)+`"}`, http.StatusNoContent)
}

func TestReaderMarksLimit(t *testing.T) {
	ts, _, reader, _ := readerFixture(t)
	var uid int
	if err := ts.db.QueryRow(`SELECT id FROM users WHERE username = 'reader'`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO book_marks (user_id, book_id, id, kind, locator, percent)
		SELECT ?, 1, printf('00000000-0000-4000-8000-%012d', i), 'bookmark', '1', 0 FROM n`, maxMarksPerBook, uid); err != nil {
		t.Fatal(err)
	}
	body := `{"kind":"bookmark","locator":"2","percent":0.5}`
	reader.mustDo("PUT", markURL(1, mark1), body, http.StatusConflict)
	reader.mustDo("PUT", markURL(1, "00000000-0000-4000-8000-000000000001"), body, http.StatusNoContent)
	reader.mustDo("PUT", markURL(2, mark1), body, http.StatusNoContent)
}
