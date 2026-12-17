package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// Editing and merging authors. Authors are global rows; a rename or merge changes them for every library. The old
// names become alternative spellings (author_aliases), see ResolveAuthor.

// Errors of EditAuthor and MergeAuthors.
var ErrAuthorNotFound = errors.New("author not found")

// AuthorInvalidError is a value that is not accepted; Field is the JSON field.
type AuthorInvalidError struct{ Field, Msg string }

func (e *AuthorInvalidError) Error() string { return e.Msg }

// AuthorConflictError: the name belongs to another author (as its name or as one of its spellings).
type AuthorConflictError struct {
	ID   int64
	Name string
}

func (e *AuthorConflictError) Error() string {
	return fmt.Sprintf("there is already an author %q", e.Name)
}

// AuthorPatch is an edit of an author; fields that are nil are not touched, an empty value clears the field.
type AuthorPatch struct {
	Name      *string `json:"name"`
	SortName  *string `json:"sort_name"`
	Biography *string `json:"biography"`
	Born      *string `json:"born"`
	Died      *string `json:"died"`
	Website   *string `json:"website"`
}

func (p *AuthorPatch) clean() error {
	for _, c := range []struct {
		field string
		v     *string
		max   int
	}{{"name", p.Name, 200}, {"sort_name", p.SortName, 200}, {"biography", p.Biography, 20000},
		{"born", p.Born, 40}, {"died", p.Died, 40}, {"website", p.Website, 500}} {
		if c.v == nil {
			continue
		}
		*c.v = strings.TrimSpace(strings.ReplaceAll(*c.v, "\r\n", "\n"))
		if !utf8.ValidString(*c.v) || utf8.RuneCountInString(*c.v) > c.max {
			return &AuthorInvalidError{c.field, fmt.Sprintf("%s is too long (at most %d characters)", c.field, c.max)}
		}
	}
	if p.Name != nil && *p.Name == "" {
		return &AuthorInvalidError{"name", "name must not be empty"}
	}
	if p.Website != nil && *p.Website != "" {
		l := strings.ToLower(*p.Website)
		if !strings.HasPrefix(l, "http://") && !strings.HasPrefix(l, "https://") {
			return &AuthorInvalidError{"website", "website must start with http:// or https://"}
		}
	}
	return nil
}

// orNull stores an empty string as NULL.
func orNull(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// EditAuthor changes an author. A new name makes the old one an alternative spelling. If the new name already
// belongs to another author (ignoring case) it returns *AuthorConflictError and changes nothing. It reports
// whether the name or a field the files carry (author.nfo) changed.
func EditAuthor(ctx context.Context, db *sql.DB, id int64, p AuthorPatch) (changed bool, err error) {
	if err := p.clean(); err != nil {
		return false, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var name string
	var sort, bio, born, died, site sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT name, sort_name, biography, born, died, website FROM authors WHERE id = ?`, id).
		Scan(&name, &sort, &bio, &born, &died, &site)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrAuthorNotFound
	}
	if err != nil {
		return false, err
	}
	if p.Name != nil && *p.Name != name {
		if err := checkAuthorName(ctx, tx, id, *p.Name); err != nil {
			return false, err
		}
	}
	// Without a sort name of its own, the sort name follows the name.
	if p.Name != nil && p.SortName == nil && (!sort.Valid || sort.String == "" || sort.String == sortName(name)) {
		s := sortName(*p.Name)
		p.SortName = &s
	}
	set := func(dst *sql.NullString, v *string) {
		if v != nil && *v != dst.String {
			*dst = sql.NullString{String: *v, Valid: *v != ""}
			changed = true
		}
	}
	set(&sort, p.SortName)
	set(&bio, p.Biography)
	set(&born, p.Born)
	set(&died, p.Died)
	set(&site, p.Website)
	if _, err := tx.ExecContext(ctx, `UPDATE authors SET sort_name = ?, biography = ?, born = ?, died = ?, website = ? WHERE id = ?`,
		orNull(sort.String), orNull(bio.String), orNull(born.String), orNull(died.String), orNull(site.String), id); err != nil {
		return false, err
	}
	if p.Name != nil && *p.Name != name {
		if err := renameAuthor(ctx, tx, id, name, *p.Name); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, tx.Commit()
}

// checkAuthorName returns *AuthorConflictError if name belongs to an author other than id.
func checkAuthorName(ctx context.Context, tx *sql.Tx, id int64, name string) error {
	var other int64
	var otherName string
	err := tx.QueryRowContext(ctx, `SELECT id, name FROM authors WHERE id <> ? AND name = ? COLLATE NOCASE LIMIT 1`, id, name).Scan(&other, &otherName)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT a.id, a.name FROM author_aliases al JOIN authors a ON a.id = al.author_id
			WHERE al.author_id <> ? AND al.name = ? LIMIT 1`, id, name).Scan(&other, &otherName)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return &AuthorConflictError{ID: other, Name: otherName}
}

// renameAuthor sets the name and keeps the old one as an alternative spelling.
func renameAuthor(ctx context.Context, tx *sql.Tx, id int64, old, name string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM author_aliases WHERE author_id = ? AND (name = ? OR name = ?)`, id, old, name); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE authors SET name = ?, order_key = ? WHERE id = ?`, name, orNull(OrderKey(name)), id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO author_aliases (name, order_key, author_id) VALUES (?, ?, ?)`, old, orNull(OrderKey(old)), id)
	return err
}

// RemoveAuthorAlias forgets an alternative spelling; files that still carry it create their own author again on the
// next scan. It reports whether there was one.
func RemoveAuthorAlias(ctx context.Context, db *sql.DB, id int64, alias string) (bool, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM author_aliases WHERE author_id = ? AND name = ?`, id, alias)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// AuthorAliases lists the alternative spellings of an author.
func AuthorAliases(ctx context.Context, db *sql.DB, id int64) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM author_aliases WHERE author_id = ? ORDER BY name COLLATE NOCASE, name`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// MergeAuthors moves everything of the authors in from over to the author target and deletes them. Their names (and
// spellings they had) become spellings of target, so files that still carry them keep leading to it. Empty fields of
// target are filled from the others. name, if not empty, becomes the name of the surviving author; it must be the
// name or a spelling of one of the authors involved. All in one transaction.
func MergeAuthors(ctx context.Context, db *sql.DB, dataDir string, target int64, from []int64, name string) error {
	from = slices.Compact(slices.Sorted(slices.Values(from)))
	from = slices.DeleteFunc(from, func(id int64) bool { return id == target })
	if len(from) == 0 {
		return &AuthorInvalidError{"from", "nothing to merge"}
	}
	name = strings.TrimSpace(name)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	type row struct {
		id                int64
		name              string
		bio, born, died   sql.NullString
		site, ext         sql.NullString
		source, hash, url sql.NullString
		ref, checked      sql.NullString
		version, mtime    sql.NullInt64
		portraitLocked    bool
		hasPortrait       bool
		spellings         []string
	}
	load := func(id int64) (*row, error) {
		r := &row{id: id}
		err := tx.QueryRowContext(ctx, `SELECT name, biography, born, died, website, external_ids, image_source, image_hash, image_url,
			image_ref, image_checked_at, image_version, image_mtime, image_locked FROM authors WHERE id = ?`, id).
			Scan(&r.name, &r.bio, &r.born, &r.died, &r.site, &r.ext, &r.source, &r.hash, &r.url, &r.ref, &r.checked,
				&r.version, &r.mtime, &r.portraitLocked)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrAuthorNotFound
		}
		if err != nil {
			return nil, err
		}
		r.hasPortrait = r.version.Int64 != 0
		rows, err := tx.QueryContext(ctx, `SELECT name FROM author_aliases WHERE author_id = ?`, id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return nil, err
			}
			r.spellings = append(r.spellings, n)
		}
		return r, rows.Err()
	}
	tgt, err := load(target)
	if err != nil {
		return err
	}
	known := append([]string{tgt.name}, tgt.spellings...)
	var copiedPortrait string // the target's file, if it was made here
	for _, sid := range from {
		src, err := load(sid)
		if err != nil {
			return err
		}
		known = append(known, src.name)
		known = append(known, src.spellings...)

		// Links. UPDATE OR IGNORE moves what does not exist on the target yet (keeping the role and the order of the
		// credits); what is left is a duplicate of a credit the target has.
		for _, q := range []string{
			`UPDATE OR IGNORE book_authors SET author_id = ? WHERE author_id = ?`,
			`DELETE FROM book_authors WHERE author_id = ?`,
			`UPDATE OR IGNORE series_authors SET author_id = ? WHERE author_id = ?`,
			`DELETE FROM series_authors WHERE author_id = ?`,
			`UPDATE series SET author_id = ? WHERE author_id = ?`,
			`UPDATE author_aliases SET author_id = ? WHERE author_id = ?`,
		} {
			args := []any{target, sid}
			if strings.HasPrefix(q, "DELETE") {
				args = []any{sid}
			}
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO author_aliases (name, order_key, author_id) VALUES (?, ?, ?)`, src.name, orNull(OrderKey(src.name)), target); err != nil {
			return err
		}

		// Fields the target lacks.
		fill := func(dst *sql.NullString, v sql.NullString) {
			if strings.TrimSpace(dst.String) == "" && strings.TrimSpace(v.String) != "" {
				*dst = v
			}
		}
		fill(&tgt.bio, src.bio)
		fill(&tgt.born, src.born)
		fill(&tgt.died, src.died)
		fill(&tgt.site, src.site)
		fill(&tgt.ext, src.ext)
		if !tgt.hasPortrait && src.hasPortrait {
			if err := copyPortrait(dataDir, sid, target); err == nil {
				copiedPortrait = AuthorPortraitPath(dataDir, target)
				tgt.hasPortrait = true
				tgt.source, tgt.hash, tgt.url, tgt.ref, tgt.checked = src.source, src.hash, src.url, src.ref, src.checked
				tgt.version, tgt.mtime, tgt.portraitLocked = src.version, src.mtime, src.portraitLocked
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM authors WHERE id = ?`, sid); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE authors SET biography = ?, born = ?, died = ?, website = ?, external_ids = ?,
		image_source = ?, image_hash = ?, image_url = ?, image_ref = ?, image_checked_at = ?, image_version = ?, image_mtime = ?, image_locked = ?
		WHERE id = ?`, orNull(tgt.bio.String), orNull(tgt.born.String), orNull(tgt.died.String), orNull(tgt.site.String), orNull(tgt.ext.String),
		tgt.source.String, tgt.hash, tgt.url, tgt.ref, tgt.checked, tgt.version.Int64, tgt.mtime, tgt.portraitLocked, target); err != nil {
		return err
	}
	if name != "" && name != tgt.name {
		if !slices.ContainsFunc(known, func(k string) bool { return strings.EqualFold(k, name) }) {
			return &AuthorInvalidError{"name", "the name must be one of the spellings of the merged authors"}
		}
		if err := renameAuthor(ctx, tx, target, tgt.name, name); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		if copiedPortrait != "" {
			_ = os.Remove(copiedPortrait)
		}
		return err
	}
	for _, sid := range from {
		_ = os.Remove(AuthorPortraitPath(dataDir, sid))
	}
	return nil
}

// copyPortrait copies the stored portrait file of one author to another.
func copyPortrait(dataDir string, from, to int64) error {
	in, err := os.Open(AuthorPortraitPath(dataDir, from))
	if err != nil {
		return err
	}
	defer in.Close()
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	return media.WriteFileAtomic(AuthorPortraitPath(dataDir, to), data)
}
