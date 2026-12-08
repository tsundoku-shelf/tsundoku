package requests

import (
	"context"
	"database/sql"
	"errors"
)

// Preferred protocols; "none" means no preference.
const (
	PreferUsenet  = "usenet"
	PreferTorrent = "torrent"
	PreferNone    = "none"

	settingPreferredProtocol = "preferred_protocol"
)

// ValidPreferred reports whether p is a known setting of the preferred protocol.
func ValidPreferred(p string) bool {
	return p == PreferUsenet || p == PreferTorrent || p == PreferNone
}

// PreferredProtocol returns the protocol releases are preferred from (default usenet).
func (s *Store) PreferredProtocol(ctx context.Context) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM request_settings WHERE key = ?`, settingPreferredProtocol).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !ValidPreferred(v)) {
		return PreferUsenet, nil
	}
	if err != nil {
		return "", err
	}
	return v, nil
}

// SetPreferredProtocol stores the preferred protocol.
func (s *Store) SetPreferredProtocol(ctx context.Context, p string) error {
	if !ValidPreferred(p) {
		return invalid("preferred_protocol", "must be usenet, torrent or none")
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO request_settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, settingPreferredProtocol, p)
	return err
}
