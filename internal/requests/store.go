package requests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
)

// ErrNotFound is returned for an ID that does not exist.
var ErrNotFound = errors.New("not found")

// InvalidError is input that cannot be stored; Field names the input.
type InvalidError struct {
	Field string
	Msg   string
}

func (e *InvalidError) Error() string { return e.Msg }

func invalid(field, format string, args ...any) error {
	return &InvalidError{Field: field, Msg: fmt.Sprintf(format, args...)}
}

// Store keeps the connection settings in the database; secrets are sealed with Box.
type Store struct {
	DB  *sql.DB
	Box *secrets.Box
}

func (s *Store) seal(v, context string) []byte {
	if v == "" {
		return nil
	}
	return s.Box.Seal([]byte(v), context)
}

func (s *Store) open(b []byte, context string) (string, error) {
	if len(b) == 0 {
		return "", nil
	}
	v, err := s.Box.Open(b, context)
	return string(v), err
}

func indexerCtx(id int64) string { return "indexer:" + strconv.FormatInt(id, 10) + ":api_key" }
func clientCtx(id int64, col string) string {
	return "download_client:" + strconv.FormatInt(id, 10) + ":" + col
}

// Categories are the Newznab categories searched per media type.
type Categories struct {
	Book  []int `json:"book"`
	Manga []int `json:"manga"`
	Comic []int `json:"comic"`
}

// DefaultCategories returns the defaults for a new connection.
func DefaultCategories() Categories {
	return Categories{Book: DefaultBookCategories, Manga: DefaultMangaCategories, Comic: DefaultComicCategories}
}

func joinCats(c []int) string {
	s := make([]string, len(c))
	for i, n := range c {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ",")
}

func splitCats(s string) []int {
	out := []int{}
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func checkCats(field string, c []int) error {
	if len(c) > 20 {
		return invalid(field, "too many categories")
	}
	for _, n := range c {
		if n < 1000 || n > 999999 {
			return invalid(field, "%d is not a Newznab category ID (such as 7020)", n)
		}
	}
	return nil
}

// IndexerConfig is the stored connection to Prowlarr, with the API key in clear text.
type IndexerConfig struct {
	ID         int64
	Name       string
	BaseURL    string
	APIKey     string
	Enabled    bool
	Categories Categories
	CreatedAt  string
	UpdatedAt  string
}

// IndexerInput is what an admin enters. An empty APIKey keeps the stored one.
type IndexerInput struct {
	Name       string
	BaseURL    string
	APIKey     string
	Enabled    bool
	Categories Categories
}

// Normalize validates the input and cleans it up. needKey requires an API key.
func (in *IndexerInput) Normalize(needKey bool) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		in.Name = "Prowlarr"
	}
	if utf8.RuneCountInString(in.Name) > 100 {
		return invalid("name", "the name is too long")
	}
	u, err := ValidateURL(in.BaseURL)
	if err != nil {
		return invalid("base_url", "%s", err.Error())
	}
	in.BaseURL = u
	in.APIKey = strings.TrimSpace(in.APIKey)
	if len(in.APIKey) > 512 {
		return invalid("api_key", "the API key is too long")
	}
	if needKey && in.APIKey == "" {
		return invalid("api_key", "the API key is required")
	}
	for f, c := range map[string][]int{"book": in.Categories.Book, "manga": in.Categories.Manga, "comic": in.Categories.Comic} {
		if err := checkCats("categories."+f, c); err != nil {
			return err
		}
	}
	return nil
}

const indexerCols = `id, name, base_url, api_key, enabled, cat_book, cat_manga, cat_comic, created_at, updated_at`

func (s *Store) scanIndexer(row interface{ Scan(...any) error }) (*IndexerConfig, error) {
	var c IndexerConfig
	var key []byte
	var b, m, cm string
	if err := row.Scan(&c.ID, &c.Name, &c.BaseURL, &key, &c.Enabled, &b, &m, &cm, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	var err error
	if c.APIKey, err = s.open(key, indexerCtx(c.ID)); err != nil {
		return nil, fmt.Errorf("indexer %d: cannot decrypt the API key (was secret.key replaced?): %w", c.ID, err)
	}
	c.Categories = Categories{Book: splitCats(b), Manga: splitCats(m), Comic: splitCats(cm)}
	return &c, nil
}

// Indexer returns the Prowlarr connection, or nil if none is set.
func (s *Store) Indexer(ctx context.Context) (*IndexerConfig, error) {
	c, err := s.scanIndexer(s.DB.QueryRowContext(ctx, `SELECT `+indexerCols+` FROM indexers ORDER BY id LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return c, err
}

// SaveIndexer creates the Prowlarr connection or updates it.
func (s *Store) SaveIndexer(ctx context.Context, in IndexerInput) (*IndexerConfig, error) {
	cur, err := s.Indexer(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.Normalize(cur == nil); err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id int64
	if cur == nil {
		res, err := tx.ExecContext(ctx, `INSERT INTO indexers (name, base_url, api_key, enabled, cat_book, cat_manga, cat_comic)
			VALUES (?, ?, X'', ?, ?, ?, ?)`, in.Name, in.BaseURL, in.Enabled,
			joinCats(in.Categories.Book), joinCats(in.Categories.Manga), joinCats(in.Categories.Comic))
		if err != nil {
			return nil, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return nil, err
		}
	} else {
		id = cur.ID
		if _, err := tx.ExecContext(ctx, `UPDATE indexers SET name = ?, base_url = ?, enabled = ?, cat_book = ?, cat_manga = ?, cat_comic = ?,
			updated_at = datetime('now') WHERE id = ?`, in.Name, in.BaseURL, in.Enabled,
			joinCats(in.Categories.Book), joinCats(in.Categories.Manga), joinCats(in.Categories.Comic), id); err != nil {
			return nil, err
		}
	}
	if in.APIKey != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE indexers SET api_key = ? WHERE id = ?`, s.seal(in.APIKey, indexerCtx(id)), id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.Indexer(ctx)
}

// DeleteIndexer removes the Prowlarr connection.
func (s *Store) DeleteIndexer(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM indexers`)
	return err
}

// ClientRecord is a stored download client, with secrets in clear text.
type ClientRecord struct {
	ID       int64
	Name     string
	Kind     Kind
	Protocol Protocol
	BaseURL  string
	Username string
	Password string
	APIKey   string
	Category string
	Enabled  bool
	Priority int
	Mapping  PathMapping
	// RemoveAfterImport takes the download out of the client once it is imported.
	RemoveAfterImport bool
	CreatedAt         string
	UpdatedAt         string
}

// Config returns what NewClient needs.
func (c *ClientRecord) Config() ClientConfig {
	return ClientConfig{Kind: c.Kind, BaseURL: c.BaseURL, Username: c.Username, Password: c.Password, APIKey: c.APIKey}
}

// ClientInput is what an admin enters. Empty secrets keep the stored ones.
type ClientInput struct {
	Name     string
	Kind     Kind
	BaseURL  string
	Username string
	Password string
	APIKey   string
	Category string
	Enabled  bool
	Priority int
	Mapping  PathMapping
	// RemoveAfterImport nil: keep the stored value; a new client gets true for usenet, false for torrents.
	RemoveAfterImport *bool
}

// Normalize validates the input and cleans it up. needSecret requires the API key of SABnzbd.
func (in *ClientInput) Normalize(needSecret bool) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return invalid("name", "the name is required")
	}
	if utf8.RuneCountInString(in.Name) > 100 {
		return invalid("name", "the name is too long")
	}
	if !in.Kind.Valid() {
		return invalid("kind", "the kind must be one of qbittorrent, transmission, deluge, sabnzbd, nzbget")
	}
	u, err := ValidateURL(in.BaseURL)
	if err != nil {
		return invalid("base_url", "%s", err.Error())
	}
	in.BaseURL = u
	in.Username = strings.TrimSpace(in.Username)
	in.APIKey = strings.TrimSpace(in.APIKey)
	in.Category = strings.TrimSpace(in.Category)
	if len(in.Username) > 200 || len(in.Password) > 512 || len(in.APIKey) > 512 {
		return invalid("password", "a credential is too long")
	}
	if utf8.RuneCountInString(in.Category) > 100 {
		return invalid("category", "the category is too long")
	}
	if in.Kind.UsesAPIKey() {
		in.Username, in.Password = "", ""
		if needSecret && in.APIKey == "" {
			return invalid("api_key", "the API key is required")
		}
	} else {
		in.APIKey = ""
		if in.Kind == Deluge {
			in.Username = "" // the web UI has a password only
			if needSecret && in.Password == "" {
				return invalid("password", "the password of the web UI is required")
			}
		}
	}
	if in.Priority < 0 || in.Priority > 1000 {
		return invalid("priority", "the priority must be between 0 and 1000")
	}
	in.Mapping.Remote = strings.TrimSpace(in.Mapping.Remote)
	in.Mapping.Local = strings.TrimSpace(in.Mapping.Local)
	if (in.Mapping.Remote == "") != (in.Mapping.Local == "") {
		return invalid("remote_path", "fill in both paths of the path mapping, or none")
	}
	if in.Mapping.Local != "" && !strings.HasPrefix(in.Mapping.Local, "/") {
		return invalid("local_path", "the local path must be absolute, e.g. /downloads")
	}
	if len(in.Mapping.Remote) > 1024 || len(in.Mapping.Local) > 1024 {
		return invalid("remote_path", "the path is too long")
	}
	return nil
}

const clientCols = `id, name, kind, protocol, base_url, username, password, api_key, category, enabled, priority, remote_path, local_path, remove_after_import, created_at, updated_at`

func (s *Store) scanClient(row interface{ Scan(...any) error }) (*ClientRecord, error) {
	var c ClientRecord
	var pw, key []byte
	var kind, proto string
	if err := row.Scan(&c.ID, &c.Name, &kind, &proto, &c.BaseURL, &c.Username, &pw, &key, &c.Category, &c.Enabled, &c.Priority,
		&c.Mapping.Remote, &c.Mapping.Local, &c.RemoveAfterImport, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.Kind, c.Protocol = Kind(kind), Protocol(proto)
	var err error
	if c.Password, err = s.open(pw, clientCtx(c.ID, "password")); err != nil {
		return nil, fmt.Errorf("download client %d: cannot decrypt the password (was secret.key replaced?): %w", c.ID, err)
	}
	if c.APIKey, err = s.open(key, clientCtx(c.ID, "api_key")); err != nil {
		return nil, fmt.Errorf("download client %d: cannot decrypt the API key (was secret.key replaced?): %w", c.ID, err)
	}
	return &c, nil
}

// Clients returns all download clients, the preferred first.
func (s *Store) Clients(ctx context.Context) ([]*ClientRecord, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+clientCols+` FROM download_clients ORDER BY priority, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ClientRecord{}
	for rows.Next() {
		c, err := s.scanClient(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Client returns one download client or ErrNotFound.
func (s *Store) Client(ctx context.Context, id int64) (*ClientRecord, error) {
	c, err := s.scanClient(s.DB.QueryRowContext(ctx, `SELECT `+clientCols+` FROM download_clients WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// CreateClient stores a new download client.
func (s *Store) CreateClient(ctx context.Context, in ClientInput) (*ClientRecord, error) {
	if err := in.Normalize(true); err != nil {
		return nil, err
	}
	remove := in.Kind.Protocol() == Usenet
	if in.RemoveAfterImport != nil {
		remove = *in.RemoveAfterImport
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO download_clients (name, kind, protocol, base_url, username, category, enabled, priority, remote_path, local_path, remove_after_import)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, in.Name, in.Kind, in.Kind.Protocol(), in.BaseURL, in.Username, in.Category,
		in.Enabled, in.Priority, in.Mapping.Remote, in.Mapping.Local, remove)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err := s.writeSecrets(ctx, tx, id, in); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.Client(ctx, id)
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (s *Store) writeSecrets(ctx context.Context, x execer, id int64, in ClientInput) error {
	if in.Password != "" {
		if _, err := x.ExecContext(ctx, `UPDATE download_clients SET password = ? WHERE id = ?`, s.seal(in.Password, clientCtx(id, "password")), id); err != nil {
			return err
		}
	}
	if in.APIKey != "" {
		if _, err := x.ExecContext(ctx, `UPDATE download_clients SET api_key = ? WHERE id = ?`, s.seal(in.APIKey, clientCtx(id, "api_key")), id); err != nil {
			return err
		}
	}
	return nil
}

// UpdateClient changes a download client. Empty secrets keep the stored ones, except that switching
// to a kind that uses the other kind of secret drops the unused one.
func (s *Store) UpdateClient(ctx context.Context, id int64, in ClientInput) (*ClientRecord, error) {
	cur, err := s.Client(ctx, id)
	if err != nil {
		return nil, err
	}
	// A kind that needs a secret the old kind did not have must bring one.
	need := in.Kind.UsesAPIKey() != cur.Kind.UsesAPIKey()
	if err := in.Normalize(need); err != nil {
		return nil, err
	}
	remove := cur.RemoveAfterImport
	if in.RemoveAfterImport != nil {
		remove = *in.RemoveAfterImport
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE download_clients SET name = ?, kind = ?, protocol = ?, base_url = ?, username = ?, category = ?,
		enabled = ?, priority = ?, remote_path = ?, local_path = ?, remove_after_import = ?, updated_at = datetime('now') WHERE id = ?`,
		in.Name, in.Kind, in.Kind.Protocol(), in.BaseURL, in.Username, in.Category, in.Enabled, in.Priority,
		in.Mapping.Remote, in.Mapping.Local, remove, id); err != nil {
		return nil, err
	}
	if in.Kind.UsesAPIKey() {
		_, err = tx.ExecContext(ctx, `UPDATE download_clients SET password = NULL WHERE id = ?`, id)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE download_clients SET api_key = NULL WHERE id = ?`, id)
	}
	if err != nil {
		return nil, err
	}
	if err := s.writeSecrets(ctx, tx, id, in); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.Client(ctx, id)
}

// DeleteClient removes a download client.
func (s *Store) DeleteClient(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM download_clients WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// LibraryRoots returns the root folders of all libraries.
func (s *Store) LibraryRoots(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT root_path FROM libraries`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
