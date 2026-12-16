package requests

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Status is where a request stands. See migration 0014 for what each one means.
type Status string

const (
	StatusPending     Status = "pending"
	StatusApproved    Status = "approved"
	StatusSearching   Status = "searching"
	StatusDownloading Status = "downloading"
	StatusImporting   Status = "importing"
	StatusAvailable   Status = "available"
	StatusFailed      Status = "failed"
	StatusDenied      Status = "denied"
	StatusCancelled   Status = "cancelled"
)

// Active are the states of a request that is still being worked on or waits for a decision. Only
// one active request per item exists.
var Active = []Status{StatusPending, StatusApproved, StatusSearching, StatusDownloading, StatusImporting}

// IsActive reports whether s is one of Active.
func (s Status) IsActive() bool { return slices.Contains(Active, s) }

// Filters of the request list.
const (
	FilterOpen    = "open"    // active requests
	FilterPending = "pending" // waiting for approval
	FilterDone    = "done"    // available, denied, cancelled
	FilterFailed  = "failed"  // failed searches, downloads and imports
)

var filterStatuses = map[string][]Status{
	FilterOpen:    Active,
	FilterPending: {StatusPending},
	FilterDone:    {StatusAvailable, StatusDenied, StatusCancelled},
	FilterFailed:  {StatusFailed},
}

// Request is what a user asked for.
type Request struct {
	ID          int64
	UserID      int64
	UserName    string // display name, else user name
	MediaType   metadata.MediaType
	Title       string
	Author      string
	Volume      *float64
	Year        int
	ISBN        string
	Provider    string
	ProviderID  string
	CoverURL    string
	Description string
	Language    string
	SeriesID    *int64
	// Series is the name of the series of a volume request; Title is then the title of the volume where it
	// was known. Empty for requests without a series, and for old requests that carry the series name as title.
	Series       string
	BookID       *int64 // the volume the import created
	Status       Status
	StatusDetail string
	DecidedBy    *int64
	DecidedAt    *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time

	// The search (stage 3).
	SearchAttempts int
	LastSearchAt   *time.Time
	NextSearchAt   *time.Time
	// The release handed to a download client and how the download stands.
	ReleaseTitle     string
	ReleaseIndexer   string
	ReleaseProtocol  string
	ReleaseSize      int64
	ClientID         *int64
	ClientName       string
	ClientKind       Kind
	ClientItemID     string
	GrabbedAt        *time.Time
	DownloadState    State
	DownloadProgress float64 // 0 to 1
	DownloadSpeed    int64   // bytes per second
	DownloadETA      int64   // seconds; -1 unknown
	DownloadPath     string  // where the files are on this machine, once complete
}

// NewRequest is the input of Create.
type NewRequest struct {
	UserID      int64
	MediaType   metadata.MediaType
	Title       string
	Author      string
	Volume      *float64
	Year        int
	ISBN        string
	Provider    string
	ProviderID  string
	CoverURL    string
	Description string
	Language    string
	SeriesID    *int64
	// Series is the series name; filled from the series when empty (see Create).
	Series string
	Status Status // pending or approved
	// DecidedBy is set when the request starts approved.
	DecidedBy *int64
}

var createMu sync.Mutex

const requestCols = `r.id, r.user_id, COALESCE(NULLIF(u.display_name, ''), u.username), r.media_type, r.title, r.author, r.volume,
	COALESCE(r.year, 0), COALESCE(r.isbn, ''), r.provider, r.provider_id, r.cover_url, r.description, r.language, r.series_id,
	r.status, r.status_detail, r.decided_by, r.decided_at, r.created_at, r.updated_at,
	r.search_attempts, r.last_search_at, r.next_search_at, r.release_title, r.release_indexer, r.release_protocol,
	r.release_size, r.client_id, COALESCE(c.name, ''), COALESCE(c.kind, ''), r.client_item_id, r.grabbed_at,
	r.download_state, r.download_progress, r.download_speed, r.download_eta, r.download_path, r.book_id, r.series`

const requestFrom = ` FROM requests r JOIN users u ON u.id = r.user_id LEFT JOIN download_clients c ON c.id = r.client_id`

type scanner interface{ Scan(...any) error }

func scanRequest(s scanner) (*Request, error) {
	var r Request
	var mt, st, created, updated string
	var decidedAt, lastSearch, nextSearch, grabbed sql.NullString
	var volume sql.NullFloat64
	var seriesID, decidedBy, clientID, bookID sql.NullInt64
	var kind, dlState string
	if err := s.Scan(&r.ID, &r.UserID, &r.UserName, &mt, &r.Title, &r.Author, &volume, &r.Year, &r.ISBN, &r.Provider,
		&r.ProviderID, &r.CoverURL, &r.Description, &r.Language, &seriesID, &st, &r.StatusDetail, &decidedBy,
		&decidedAt, &created, &updated, &r.SearchAttempts, &lastSearch, &nextSearch, &r.ReleaseTitle, &r.ReleaseIndexer,
		&r.ReleaseProtocol, &r.ReleaseSize, &clientID, &r.ClientName, &kind, &r.ClientItemID, &grabbed, &dlState,
		&r.DownloadProgress, &r.DownloadSpeed, &r.DownloadETA, &r.DownloadPath, &bookID, &r.Series); err != nil {
		return nil, err
	}
	r.MediaType, r.Status = metadata.MediaType(mt), Status(st)
	if volume.Valid {
		r.Volume = &volume.Float64
	}
	if seriesID.Valid {
		r.SeriesID = &seriesID.Int64
	}
	if bookID.Valid {
		r.BookID = &bookID.Int64
	}
	if decidedBy.Valid {
		r.DecidedBy = &decidedBy.Int64
	}
	if decidedAt.Valid {
		t := parseTime(decidedAt.String)
		r.DecidedAt = &t
	}
	r.CreatedAt, r.UpdatedAt = parseTime(created), parseTime(updated)
	r.ClientKind, r.DownloadState = Kind(kind), State(dlState)
	if clientID.Valid {
		r.ClientID = &clientID.Int64
	}
	for _, p := range []struct {
		from sql.NullString
		to   **time.Time
	}{{lastSearch, &r.LastSearchAt}, {nextSearch, &r.NextSearchAt}, {grabbed, &r.GrabbedAt}} {
		if p.from.Valid {
			t := parseTime(p.from.String)
			*p.to = &t
		}
	}
	return &r, nil
}

func parseTime(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.UTC)
	if err != nil {
		return time.Time{}
	}
	return t
}

// Request returns one request or ErrNotFound.
func (s *Store) Request(ctx context.Context, id int64) (*Request, error) {
	r, err := scanRequest(s.DB.QueryRowContext(ctx, `SELECT `+requestCols+requestFrom+` WHERE r.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// Limits of the text fields.
const (
	maxTitle = 300
	maxText  = 200
	maxDesc  = 2000
	maxURL   = 2000
)

func (n *NewRequest) validate() error {
	n.Title, n.Author = strings.TrimSpace(n.Title), strings.TrimSpace(n.Author)
	n.Description, n.CoverURL = strings.TrimSpace(n.Description), strings.TrimSpace(n.CoverURL)
	n.Series = strings.TrimSpace(n.Series)
	switch {
	case !n.MediaType.Valid():
		return invalid("media_type", "unknown media type")
	case n.Title == "":
		return invalid("title", "the title is required")
	case utf8.RuneCountInString(n.Title) > maxTitle:
		return invalid("title", "the title is too long")
	case utf8.RuneCountInString(n.Author) > maxText:
		return invalid("author", "the author is too long")
	case utf8.RuneCountInString(n.Series) > maxTitle:
		return invalid("series", "the series name is too long")
	case utf8.RuneCountInString(n.Description) > maxDesc:
		n.Description = string([]rune(n.Description)[:maxDesc])
	case len(n.Provider) > 60 || len(n.ProviderID) > 200:
		return invalid("provider", "the provider ID is too long")
	case (n.Provider == "") != (n.ProviderID == ""):
		return invalid("provider", "provider and provider_id go together")
	case n.Volume != nil && (*n.Volume < 0 || *n.Volume > 100000):
		return invalid("volume", "the volume number is out of range")
	case n.Year != 0 && (n.Year < 1000 || n.Year > 3000):
		return invalid("year", "the year is out of range")
	case len(n.Language) > 12:
		return invalid("language", "the language is too long")
	case n.CoverURL != "" && (len(n.CoverURL) > maxURL || !(strings.HasPrefix(n.CoverURL, "http://") || strings.HasPrefix(n.CoverURL, "https://"))):
		return invalid("cover_url", "the cover address must be an http or https URL")
	}
	if n.ISBN != "" {
		if n.ISBN = metadata.NormalizeISBN(n.ISBN); n.ISBN == "" {
			return invalid("isbn", "invalid ISBN")
		}
	}
	if n.Status != StatusPending && n.Status != StatusApproved {
		n.Status = StatusPending
	}
	return nil
}

func volumeEq(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func nameKey(s string) string {
	f := strings.Fields(metadata.NormalizeTitle(s))
	slices.Sort(f)
	return strings.Join(f, " ")
}

// Same reports whether an existing request asks for what n describes: the same ID at the same
// provider, the same ISBN, or the same normalized title and author, for the same volume.
func (r *Request) Same(n *NewRequest) bool {
	if r.MediaType != n.MediaType || !volumeEq(r.Volume, n.Volume) {
		return false
	}
	if n.Provider != "" && r.Provider == n.Provider && r.ProviderID == n.ProviderID {
		return true
	}
	// One volume of one series, whatever its title says (the series name or the title of the volume).
	if n.SeriesID != nil && r.SeriesID != nil && *n.SeriesID == *r.SeriesID && n.Volume != nil {
		return true
	}
	if n.ISBN != "" && r.ISBN == n.ISBN {
		return true
	}
	if metadata.NormalizeTitle(r.Title) != metadata.NormalizeTitle(n.Title) || metadata.NormalizeTitle(n.Title) == "" {
		return false
	}
	return r.Author == "" || n.Author == "" || nameKey(r.Author) == nameKey(n.Author)
}

// Active returns the active requests of a media type, newest first.
func (s *Store) Active(ctx context.Context, mt metadata.MediaType) ([]*Request, error) {
	return s.query(ctx, `r.media_type = ? AND r.status IN `+placeholders(len(Active)), append([]any{string(mt)}, statusArgs(Active)...)...)
}

// Create stores a request. If an active request for the same item exists, it is returned instead
// and created is false.
func (s *Store) Create(ctx context.Context, n NewRequest) (r *Request, created bool, err error) {
	if err := n.validate(); err != nil {
		return nil, false, err
	}
	s.fillSeries(ctx, &n)
	createMu.Lock()
	defer createMu.Unlock()
	open, err := s.Active(ctx, n.MediaType)
	if err != nil {
		return nil, false, err
	}
	for _, o := range open {
		if o.Same(&n) {
			return o, false, nil
		}
	}
	var decidedAt any
	if n.Status == StatusApproved && n.DecidedBy != nil {
		decidedAt = time.Now().UTC().Format("2006-01-02 15:04:05")
	} else {
		n.DecidedBy = nil
	}
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO requests (user_id, media_type, title, author, volume, year, isbn, provider, provider_id, cover_url,
		                      description, language, series_id, series, status, decided_by, decided_at)
		VALUES (?, ?, ?, ?, ?, NULLIF(?, 0), NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.UserID, string(n.MediaType), n.Title, n.Author, n.Volume, n.Year, n.ISBN, n.Provider, n.ProviderID, n.CoverURL,
		n.Description, n.Language, n.SeriesID, n.Series, string(n.Status), n.DecidedBy, decidedAt)
	if err != nil {
		return nil, false, err
	}
	id, _ := res.LastInsertId()
	r, err = s.Request(ctx, id)
	return r, err == nil, err
}

func placeholders(n int) string { return "(" + strings.TrimSuffix(strings.Repeat("?,", n), ",") + ")" }

func statusArgs(ss []Status) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = string(s)
	}
	return out
}

func (s *Store) query(ctx context.Context, where string, args ...any) ([]*Request, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+requestCols+requestFrom+` WHERE `+where+` ORDER BY r.id DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Request
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// List returns the requests of a filter ("open", "pending", "done", "failed"), newest first; onlyUser limits
// them to one user's.
func (s *Store) List(ctx context.Context, filter string, onlyUser *int64) ([]*Request, error) {
	st, ok := filterStatuses[filter]
	if !ok {
		return nil, invalid("filter", "unknown filter")
	}
	where, args := `r.dismissed_at IS NULL AND r.status IN `+placeholders(len(st)), statusArgs(st)
	if onlyUser != nil {
		where += ` AND r.user_id = ?`
		args = append(args, *onlyUser)
	}
	return s.query(ctx, where, args...)
}

// Counts returns the number of requests per filter.
func (s *Store) Counts(ctx context.Context, onlyUser *int64) (map[string]int, error) {
	out := map[string]int{}
	for f, st := range filterStatuses {
		q := `SELECT COUNT(*) FROM requests WHERE dismissed_at IS NULL AND status IN ` + placeholders(len(st))
		args := statusArgs(st)
		if onlyUser != nil {
			q += ` AND user_id = ?`
			args = append(args, *onlyUser)
		}
		var n int
		if err := s.DB.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
			return nil, err
		}
		out[f] = n
	}
	return out, nil
}

// Dismiss hides a finished request from the lists. The row stays: the series watcher still counts its
// volume as asked for. ErrNotFound if the request does not exist, is already hidden or (with onlyUser) is
// someone else's, ErrConflict if it is still active.
func (s *Store) Dismiss(ctx context.Context, id int64, onlyUser *int64) error {
	where, args := `id = ? AND dismissed_at IS NULL`, []any{id}
	if onlyUser != nil {
		where += ` AND user_id = ?`
		args = append(args, *onlyUser)
	}
	var st string
	if err := s.DB.QueryRowContext(ctx, `SELECT status FROM requests WHERE `+where, args...).Scan(&st); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if Status(st).IsActive() {
		return ErrConflict
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE requests SET dismissed_at = datetime('now') WHERE `+where+` AND status NOT IN `+placeholders(len(Active)),
		append(args, statusArgs(Active)...)...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrConflict
	}
	return nil
}

// DismissFinished hides all finished requests of a filter ("done" or "failed") and returns how many;
// onlyUser limits it to one user's.
func (s *Store) DismissFinished(ctx context.Context, filter string, onlyUser *int64) (int, error) {
	if filter != FilterDone && filter != FilterFailed {
		return 0, invalid("filter", "only finished requests can be cleared")
	}
	st := filterStatuses[filter]
	q := `UPDATE requests SET dismissed_at = datetime('now') WHERE dismissed_at IS NULL AND status IN ` + placeholders(len(st))
	args := statusArgs(st)
	if onlyUser != nil {
		q += ` AND user_id = ?`
		args = append(args, *onlyUser)
	}
	res, err := s.DB.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// ErrConflict is returned when a request is no longer in a state that allows the change.
var ErrConflict = errors.New("the request is not in a state that allows this")

// Transition moves a request from one of the states in from to to, atomically. decider is the user
// who decided (approve, deny) or nil; detail is stored as the status detail. ErrConflict if the
// request is in another state, ErrNotFound if it does not exist.
func (s *Store) Transition(ctx context.Context, id int64, from []Status, to Status, decider *int64, detail string) (*Request, error) {
	detail = strings.TrimSpace(detail)
	if r := []rune(detail); len(r) > 500 {
		detail = string(r[:500])
	}
	decidedAt := any(nil)
	if decider != nil {
		decidedAt = time.Now().UTC().Format("2006-01-02 15:04:05")
	}
	q := `UPDATE requests SET status = ?, status_detail = ?, updated_at = datetime('now')`
	args := []any{string(to), detail}
	if decider != nil {
		q += `, decided_by = ?, decided_at = ?`
		args = append(args, *decider, decidedAt)
	}
	q += ` WHERE id = ? AND status IN ` + placeholders(len(from))
	args = append(args, id)
	args = append(args, statusArgs(from)...)
	res, err := s.DB.ExecContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.Request(ctx, id); err != nil {
			return nil, err
		}
		return nil, ErrConflict
	}
	return s.Request(ctx, id)
}

// fillSeries completes a request for a volume of a series: it records the series name and, where the
// title is only the series name (or empty) and the metadata knows the title of the volume, replaces the
// title by the volume's own. A title the requester chose is kept. Errors are not fatal: the request is
// made with what it has.
func (s *Store) fillSeries(ctx context.Context, n *NewRequest) {
	if n.SeriesID == nil {
		return
	}
	ref, err := s.Series(ctx, *n.SeriesID)
	if err != nil {
		return
	}
	if n.Series == "" {
		n.Series = ref.Title
	}
	if n.Volume == nil {
		return
	}
	v, err := s.SeriesVolumes(ctx, *n.SeriesID)
	if err != nil {
		return
	}
	if a := volumeAuthor(n.Author, ref.Author, v.Info.Authors[*n.Volume]); a != "" {
		n.Author = a
	}
	if t := strings.TrimSpace(n.Title); t != "" && metadata.NormalizeTitle(t) != metadata.NormalizeTitle(ref.Title) {
		return
	}
	if title := v.Info.Titles[*n.Volume]; title != "" {
		n.Title = title
	}
	// An author entered by hand for the volume is the one searched for, even over one the requester chose
	// for the series (Info.Authors above only replaces an empty author or the series author).
	if author := v.Info.ManualAuthors[*n.Volume]; author != "" {
		n.Author = author
	}
}

// volumeAuthor returns the author a request for one volume of a series should carry instead of current,
// or "" to keep it. The author of the series is not necessarily the author of every volume: a known volume
// author replaces an empty author or the author of the series (names compared ignoring case); an author the
// requester chose is kept.
func volumeAuthor(current, series, volume string) string {
	volume = strings.TrimSpace(volume)
	current = strings.TrimSpace(current)
	if volume == "" || strings.EqualFold(current, volume) {
		return ""
	}
	if current == "" || strings.EqualFold(metadata.NormalizeTitle(current), metadata.NormalizeTitle(series)) {
		return volume
	}
	return ""
}

// refreshVolumeAuthor corrects the author of a request made before the volume's author was known: if the
// request carries the author of the series and the metadata now names another author for its volume, the
// stored author is replaced. It returns the author to use.
func (s *Store) refreshVolumeAuthor(ctx context.Context, r *Request) string {
	if r.SeriesID == nil || r.Volume == nil || r.Author == "" {
		return r.Author
	}
	ref, err := s.Series(ctx, *r.SeriesID)
	if err != nil || ref.Author == "" {
		return r.Author
	}
	v, err := s.SeriesVolumes(ctx, *r.SeriesID)
	if err != nil {
		return r.Author
	}
	a := volumeAuthor(r.Author, ref.Author, v.Info.Authors[*r.Volume])
	if a == "" || strings.TrimSpace(r.Author) == "" {
		return r.Author
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE requests SET author = ? WHERE id = ?`, a, r.ID); err != nil {
		return r.Author
	}
	r.Author = a
	return a
}
