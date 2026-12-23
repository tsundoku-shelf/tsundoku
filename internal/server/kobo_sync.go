package server

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// koboSyncLimit is how many items one sync response carries; the device asks again while the
// response says "x-kobo-sync: continue".
const koboSyncLimit = 100

const koboSyncTokenHeader = "x-kobo-synctoken"

// koboRevisionSQL is what makes a book count as changed for a device that already has it.
const koboRevisionSQL = `(COALESCE(b.updated_at, '') || '/' || b.size_bytes || '/' || COALESCE(b.mtime, 0))`

// koboSyncToken is the state the device carries between syncs (it echoes the x-kobo-synctoken
// header). The books themselves are tracked per device in kobo_synced_books; the token only holds
// the reading-state cursor and the token of the real store, which is passed through untouched.
type koboSyncToken struct {
	Version int `json:"v"`
	// Store is the raw token of the Kobo store's own sync, if proxying is on.
	Store string `json:"store,omitempty"`
	// ReadingState is the newest read_progress.updated_at already sent, and ReadingStateIDs the books
	// sent at exactly that time (several updates can share a second).
	ReadingState    string  `json:"rs,omitempty"`
	ReadingStateIDs []int64 `json:"rsids,omitempty"`
}

// parseKoboSyncToken reads the header. A missing or unreadable token means a first sync. A value
// with a dot is a raw token of the real store (a device that was synced against the store before).
func parseKoboSyncToken(h string) (t koboSyncToken, present bool) {
	if h == "" {
		return t, false
	}
	if strings.Contains(h, ".") {
		return koboSyncToken{Version: 1, Store: h}, false
	}
	raw, err := base64.StdEncoding.DecodeString(h + strings.Repeat("=", (4-len(h)%4)%4))
	if err != nil || json.Unmarshal(raw, &t) != nil || t.Version != 1 {
		return koboSyncToken{}, false
	}
	return t, true
}

func (t koboSyncToken) encode() string {
	t.Version = 1
	raw, _ := json.Marshal(t)
	return base64.StdEncoding.EncodeToString(raw)
}

// koboBookRow is a book as the Kobo API needs it.
type koboBookRow struct {
	ID          int64
	SeriesID    sql.NullInt64
	SeriesTitle sql.NullString
	Title       string
	Number      sql.NullFloat64
	Size        int64
	Summary     sql.NullString
	Year        sql.NullInt64
	ReleaseDate sql.NullString
	Publisher   sql.NullString
	Language    sql.NullString
	ISBN        sql.NullString
	CreatedAt   string
	UpdatedAt   string
	Revision    string
	Authors     []string
}

// queryBooks returns the books matching cond (a condition on alias b, which also sees s, the series).
func (k *koboAPI) queryBooks(ctx context.Context, cond string, args []any, orderLimit string) ([]koboBookRow, error) {
	rows, err := k.db.QueryContext(ctx, `
		SELECT b.id, b.series_id, s.title, b.title, b.number, b.size_bytes, b.summary, b.year, b.release_date,
		       b.publisher, b.language, b.isbn, b.created_at, COALESCE(b.updated_at, b.created_at), `+koboRevisionSQL+`
		FROM books b LEFT JOIN series s ON s.id = b.series_id
		WHERE `+cond+` `+orderLimit, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []koboBookRow
	for rows.Next() {
		var b koboBookRow
		if err := rows.Scan(&b.ID, &b.SeriesID, &b.SeriesTitle, &b.Title, &b.Number, &b.Size, &b.Summary, &b.Year,
			&b.ReleaseDate, &b.Publisher, &b.Language, &b.ISBN, &b.CreatedAt, &b.UpdatedAt, &b.Revision); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(out) == 0 {
		return out, nil
	}
	byID := map[int64]*koboBookRow{}
	ids := make([]any, len(out))
	for i := range out {
		byID[out[i].ID] = &out[i]
		ids[i] = out[i].ID
	}
	ar, err := k.db.QueryContext(ctx, `
		SELECT ba.book_id, a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id
		WHERE ba.book_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`)
		ORDER BY ba.book_id, CASE ba.role WHEN 'author' THEN 0 WHEN 'writer' THEN 0 ELSE 1 END, a.name`, ids...)
	if err != nil {
		return nil, err
	}
	defer ar.Close()
	for ar.Next() {
		var id int64
		var name string
		if err := ar.Scan(&id, &name); err != nil {
			return nil, err
		}
		if b := byID[id]; b != nil {
			b.Authors = append(b.Authors, name)
		}
	}
	return out, ar.Err()
}

// ---- entitlement and metadata ----

func koboEntitlement(b koboBookRow, removed bool) map[string]any {
	id := koboBookUUID(b.ID)
	return map[string]any{
		"Accessibility":       "Full",
		"ActivePeriod":        map[string]any{"From": koboTime(time.Now())},
		"Created":             koboTime(parseDBTime(b.CreatedAt)),
		"CrossRevisionId":     id,
		"Id":                  id,
		"IsRemoved":           removed,
		"IsHiddenFromArchive": false,
		"IsLocked":            false,
		"LastModified":        koboTime(parseDBTime(b.UpdatedAt)),
		"OriginCategory":      "Imported",
		"RevisionId":          id,
		"Status":              "Active",
	}
}

// koboLanguages maps ISO 639-2 codes to the two-letter codes the device wants.
var koboLanguages = map[string]string{
	"eng": "en", "deu": "de", "ger": "de", "fra": "fr", "fre": "fr", "spa": "es", "ita": "it", "jpn": "ja",
	"nld": "nl", "dut": "nl", "por": "pt", "rus": "ru", "zho": "zh", "chi": "zh", "kor": "ko", "pol": "pl",
	"swe": "sv", "dan": "da", "nor": "no", "fin": "fi", "ces": "cs", "cze": "cs", "tur": "tr",
}

func koboLanguage(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.IndexAny(s, "-_"); i > 0 {
		s = s[:i]
	}
	if l, ok := koboLanguages[s]; ok {
		return l
	}
	if len(s) == 2 {
		return s
	}
	return "en"
}

func (k *koboAPI) koboMetadata(r *http.Request, b koboBookRow) map[string]any {
	id := koboBookUUID(b.ID)
	pub := parseDBTime(b.CreatedAt)
	if b.ReleaseDate.Valid {
		if t := parseDBTime(b.ReleaseDate.String); !t.IsZero() {
			pub = t
		}
	} else if b.Year.Valid && b.Year.Int64 > 0 {
		pub = time.Date(int(b.Year.Int64), 1, 1, 0, 0, 0, 0, time.UTC)
	}
	m := map[string]any{
		"Categories":              []string{"00000000-0000-0000-0000-000000000001"},
		"CoverImageId":            id,
		"CrossRevisionId":         id,
		"CurrentDisplayPrice":     map[string]any{"CurrencyCode": "USD", "TotalAmount": 0},
		"CurrentLoveDisplayPrice": map[string]any{"TotalAmount": 0},
		"Description":             nullString(b.Summary),
		"DownloadUrls": []map[string]any{{
			"Format": "KEPUB", "Size": b.Size, "Platform": "Generic",
			"Url": k.baseURL(r) + "/download/" + id + "/kepub",
		}},
		"EntitlementId":          id,
		"ExternalIds":            []string{},
		"Genre":                  "00000000-0000-0000-0000-000000000001",
		"IsEligibleForKoboLove":  false,
		"IsInternetArchive":      false,
		"IsPreOrder":             false,
		"IsSocialEnabled":        true,
		"Language":               koboLanguage(b.Language.String),
		"PhoneticPronunciations": map[string]any{},
		"PublicationDate":        koboTime(pub),
		"Publisher":              map[string]any{"Imprint": "", "Name": nullString(b.Publisher)},
		"RevisionId":             id,
		"Title":                  b.Title,
		"WorkId":                 id,
	}
	if b.ISBN.Valid && b.ISBN.String != "" {
		m["Isbn"] = b.ISBN.String
	}
	if len(b.Authors) > 0 {
		roles := make([]map[string]any, len(b.Authors))
		for i, a := range b.Authors {
			roles[i] = map[string]any{"Name": a}
		}
		m["ContributorRoles"] = roles
		m["Contributors"] = b.Authors
	} else {
		m["Contributors"] = nil
	}
	if b.SeriesID.Valid && b.SeriesTitle.Valid {
		num := 1.0
		if b.Number.Valid {
			num = b.Number.Float64
		}
		m["Series"] = map[string]any{
			"Name": b.SeriesTitle.String, "Number": num, "NumberFloat": num, "Id": koboSeriesUUID(b.SeriesID.Int64),
		}
	}
	return m
}

func nullString(s sql.NullString) any {
	if s.Valid && s.String != "" {
		return s.String
	}
	return nil
}

// metadata answers GET /v1/library/{uuid}/metadata.
func (k *koboAPI) metadata(w http.ResponseWriter, r *http.Request) {
	uuid := chi.URLParam(r, "uuid")
	b, ok, err := k.lookupEligible(r, uuid)
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		k.notOurs(w, r, uuid)
		return
	}
	writeJSON(w, http.StatusOK, []any{k.koboMetadata(r, b)})
}

// notOurs handles a request about a book that is not in our library (or not visible to this user):
// our own books answer 404, anything else may be a store book, which the store knows about.
func (k *koboAPI) notOurs(w http.ResponseWriter, r *http.Request, uuid string) {
	if _, ours := koboBookID(uuid); ours || k.DisableStoreProxy {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	rest := r.URL.Path[strings.Index(r.URL.Path, "/v1/"):]
	body, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if resp, err := k.askStore(r, rest, body); err == nil && resp.status < 400 {
		resp.write(w)
		return
	}
	writeJSON(w, http.StatusOK, koboStubFor(r.Method))
}

func koboStubFor(method string) any {
	if method == http.MethodGet {
		return []any{}
	}
	return map[string]any{}
}

// deleteBook handles "remove from device": the device dropped the book, which stays synced from our
// side (it comes back only when the book changes).
func (k *koboAPI) deleteBook(w http.ResponseWriter, r *http.Request) {
	uuid := chi.URLParam(r, "uuid")
	if _, ours := koboBookID(uuid); ours {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	k.notOurs(w, r, uuid)
}

// ---- library sync ----

func (k *koboAPI) librarySync(w http.ResponseWriter, r *http.Request) {
	u, dev := currentUser(r), mustDevice(r)
	ctx := r.Context()
	tok, present := parseKoboSyncToken(r.Header.Get(koboSyncTokenHeader))
	if !present {
		// First sync, or a device that lost its token (reset): it gets everything again.
		if _, err := k.db.ExecContext(ctx, `DELETE FROM kobo_synced_books WHERE app_password_id = ?`, dev.ID); err != nil {
			serverError(w, err)
			return
		}
	}
	cond, condArgs := koboEligible(u, dev)
	results := []any{}
	more := false
	budget := koboSyncLimit

	// Books the device has but may no longer have: deleted, hidden, moved out of its libraries or no
	// longer an EPUB.
	rem, err := k.db.QueryContext(ctx, `
		SELECT sb.book_id, sb.synced_at, sb.last_modified FROM kobo_synced_books sb
		WHERE sb.app_password_id = ? AND sb.book_id NOT IN (SELECT b.id FROM books b WHERE `+cond+`)
		ORDER BY sb.book_id LIMIT ?`, append(append([]any{dev.ID}, condArgs...), budget+1)...)
	if err != nil {
		serverError(w, err)
		return
	}
	type gone struct {
		id                 int64
		syncedAt, modified string
	}
	var removed []gone
	for rem.Next() {
		var g gone
		if err := rem.Scan(&g.id, &g.syncedAt, &g.modified); err != nil {
			rem.Close()
			serverError(w, err)
			return
		}
		removed = append(removed, g)
	}
	rem.Close()
	if err := rem.Err(); err != nil {
		serverError(w, err)
		return
	}
	if len(removed) > budget {
		removed, more = removed[:budget], true
	}
	for _, g := range removed {
		id := koboBookUUID(g.id)
		results = append(results, map[string]any{"ChangedEntitlement": map[string]any{"BookEntitlement": map[string]any{
			"Accessibility": "Full", "ActivePeriod": map[string]any{"From": koboTime(time.Now())},
			"Created": koboTime(parseDBTime(g.syncedAt)), "CrossRevisionId": id, "Id": id,
			"IsRemoved": true, "IsHiddenFromArchive": false, "IsLocked": false,
			"LastModified": koboTime(time.Now()), "OriginCategory": "Imported", "RevisionId": id, "Status": "Active",
		}}})
		if _, err := k.db.ExecContext(ctx, `DELETE FROM kobo_synced_books WHERE app_password_id = ? AND book_id = ?`, dev.ID, g.id); err != nil {
			serverError(w, err)
			return
		}
	}
	budget -= len(removed)

	// New and changed books.
	embedded := map[int64]bool{}
	if budget > 0 {
		books, err := k.queryBooks(ctx, cond+` AND NOT EXISTS (SELECT 1 FROM kobo_synced_books sb
				WHERE sb.app_password_id = ? AND sb.book_id = b.id AND sb.revision = `+koboRevisionSQL+`)`,
			append(append([]any{}, condArgs...), dev.ID), "ORDER BY b.id LIMIT "+strconv.Itoa(budget+1))
		if err != nil {
			serverError(w, err)
			return
		}
		if len(books) > budget {
			books, more = books[:budget], true
		}
		known, err := k.syncedSet(ctx, dev.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		states, err := k.progressOf(ctx, u.ID, books)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, b := range books {
			item := map[string]any{
				"BookEntitlement": koboEntitlement(b, false),
				"BookMetadata":    k.koboMetadata(r, b),
				"ReadingState":    koboReadingState(b.ID, b.CreatedAt, states[b.ID]),
			}
			if known[b.ID] {
				results = append(results, map[string]any{"ChangedEntitlement": item})
			} else {
				results = append(results, map[string]any{"NewEntitlement": item})
			}
			embedded[b.ID] = true
			if _, err := k.db.ExecContext(ctx, `
				INSERT INTO kobo_synced_books (app_password_id, book_id, synced_at, last_modified, revision)
				VALUES (?, ?, datetime('now'), ?, ?)
				ON CONFLICT (app_password_id, book_id) DO UPDATE SET synced_at = excluded.synced_at,
					last_modified = excluded.last_modified, revision = excluded.revision`,
				dev.ID, b.ID, b.UpdatedAt, b.Revision); err != nil {
				serverError(w, err)
				return
			}
		}
		budget -= len(books)
	}

	// Reading progress that changed since the last sync, for books the device has.
	if budget > 0 {
		next, items, moreRS, err := k.changedStates(r, dev, tok, embedded, budget)
		if err != nil {
			serverError(w, err)
			return
		}
		results = append(results, items...)
		tok.ReadingState, tok.ReadingStateIDs = next.ReadingState, next.ReadingStateIDs
		more = more || moreRS
	} else {
		more = true
	}

	// The real store's own sync results are appended once ours are complete.
	storeContinue := false
	if !more && !k.DisableStoreProxy {
		if resp, err := k.callStore(ctx, http.MethodGet, "/v1/library/sync", r.URL.RawQuery, r.Header, nil, tok.Store); err == nil && resp.status == http.StatusOK {
			var extra []json.RawMessage
			if json.Unmarshal(resp.body, &extra) == nil {
				for _, e := range extra {
					results = append(results, e)
				}
				tok.Store = resp.header.Get(koboSyncTokenHeader)
				storeContinue = strings.EqualFold(resp.header.Get("x-kobo-sync"), "continue")
				for _, h := range []string{"x-kobo-sync-mode", "x-kobo-recent-reads"} {
					if v := resp.header.Get(h); v != "" {
						w.Header().Set(h, v)
					}
				}
			}
		}
	}
	if more || storeContinue {
		w.Header().Set("x-kobo-sync", "continue")
	}
	w.Header().Set(koboSyncTokenHeader, tok.encode())
	writeJSON(w, http.StatusOK, results)
}

func (k *koboAPI) syncedSet(ctx context.Context, device int64) (map[int64]bool, error) {
	rows, err := k.db.QueryContext(ctx, `SELECT book_id FROM kobo_synced_books WHERE app_password_id = ?`, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// koboRedirectCover builds the CDN address of a cover of a book we do not have.
func koboRedirectCover(uuid, width, height string) string {
	return "https://cdn.kobo.com/book-images/" + url.PathEscape(uuid) + "/" + width + "/" + height + "/false/image.jpg"
}
