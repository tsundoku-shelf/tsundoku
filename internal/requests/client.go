package requests

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strings"
)

// Kind is a type of download client.
type Kind string

const (
	QBittorrent  Kind = "qbittorrent"
	Transmission Kind = "transmission"
	Deluge       Kind = "deluge"
	SABnzbd      Kind = "sabnzbd"
	NZBGet       Kind = "nzbget"
)

// Kinds lists all supported download clients.
var Kinds = []Kind{QBittorrent, Transmission, Deluge, SABnzbd, NZBGet}

// Valid reports whether k is a supported kind.
func (k Kind) Valid() bool {
	for _, v := range Kinds {
		if v == k {
			return true
		}
	}
	return false
}

// Protocol is how a release is fetched.
type Protocol string

const (
	Torrent Protocol = "torrent"
	Usenet  Protocol = "usenet"
)

// Protocol derives the protocol from the kind.
func (k Kind) Protocol() Protocol {
	if k == SABnzbd || k == NZBGet {
		return Usenet
	}
	return Torrent
}

// UsesAPIKey reports whether the client authenticates with an API key instead of a password.
func (k Kind) UsesAPIKey() bool { return k == SABnzbd }

// ClientConfig is what is needed to talk to a download client. Secrets are in clear text here;
// they are never sent to the web UI.
type ClientConfig struct {
	Kind     Kind
	BaseURL  string
	Username string
	Password string // not used by SABnzbd
	APIKey   string // SABnzbd only
	// HTTP replaces the default client (tests).
	HTTP *http.Client
}

// State is the state of a download, the same for all clients.
type State string

const (
	StateQueued      State = "queued"
	StateDownloading State = "downloading"
	StateSeeding     State = "seeding" // downloaded; torrents keep sharing
	StatePaused      State = "paused"
	StateChecking    State = "checking"
	StateProcessing  State = "processing" // usenet: unpacking, repairing
	StateCompleted   State = "completed"
	StateError       State = "error"
)

// Item is a download in a client.
type Item struct {
	ID       string  `json:"id"` // hash (torrents) or queue ID (usenet)
	Name     string  `json:"name"`
	Progress float64 `json:"progress"` // 0 to 1
	State    State   `json:"state"`
	SavePath string  `json:"save_path"` // as the client sees it; see PathMapping
	Size     int64   `json:"size"`      // bytes
	Category string  `json:"category"`
	Speed    int64   `json:"speed"` // download speed in bytes per second
	ETA      int64   `json:"eta"`   // seconds left; -1 if unknown
}

// AddRequest hands a release to a client.
type AddRequest struct {
	// URL is a magnet link or the address of a .torrent or .nzb file (as Prowlarr gives it).
	URL      string
	Title    string // shown by usenet clients
	Category string // category or label; empty for none
}

// DownloadClient is a connection to a torrent or usenet client.
type DownloadClient interface {
	// Test checks address and credentials and returns the version of the client.
	Test(ctx context.Context) (string, error)
	// Add queues a release and returns its ID, or "" if the client does not tell it.
	Add(ctx context.Context, r AddRequest) (string, error)
	// List returns the downloads in a category (all if empty).
	List(ctx context.Context, category string) ([]Item, error)
	Pause(ctx context.Context, id string) error
	Resume(ctx context.Context, id string) error
	Remove(ctx context.Context, id string, deleteFiles bool) error
}

// NewClient returns the implementation for cfg.Kind.
func NewClient(cfg ClientConfig) (DownloadClient, error) {
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	switch cfg.Kind {
	case QBittorrent:
		return newQBittorrent(cfg), nil
	case Transmission:
		return newTransmission(cfg), nil
	case Deluge:
		return newDeluge(cfg), nil
	case SABnzbd:
		return newSABnzbd(cfg), nil
	case NZBGet:
		return newNZBGet(cfg), nil
	}
	return nil, errors.New("unknown download client kind")
}

// PathMapping translates paths as the download client sees them (Remote) into paths on this
// machine (Local), for clients that run in another container or on another host.
type PathMapping struct {
	Remote string
	Local  string
}

// hasDotDot tells whether a path (either separator style) has a ".." segment.
func hasDotDot(p string) bool {
	for _, seg := range strings.Split(strings.ReplaceAll(p, `\`, "/"), "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// Map returns p with the Remote prefix replaced by Local; p itself (cleaned) if there is no mapping
// or p is outside Remote. Windows-style remote paths (backslashes) are understood. A path with ".."
// segments, or a mapping that has some, cannot be mapped safely and gives "".
func (m PathMapping) Map(p string) string {
	if p == "" || hasDotDot(p) || hasDotDot(m.Remote) || hasDotDot(m.Local) {
		return ""
	}
	sep := func(s string) string { return strings.ReplaceAll(s, `\`, "/") }
	if m.Remote == "" || m.Local == "" {
		return path.Clean(p)
	}
	rem := path.Clean(sep(m.Remote))
	if rem == "/" || rem == "." {
		rem = ""
	}
	local := path.Clean(m.Local)
	pp := path.Clean(sep(p))
	if pp == rem && rem != "" {
		return local
	}
	if rem == "" && strings.HasPrefix(pp, "/") {
		return path.Clean(local + pp)
	}
	if rem != "" && strings.HasPrefix(pp, rem+"/") {
		return path.Clean(local + pp[len(rem):])
	}
	return pp
}

// etaOrUnknown maps the "unknown" markers of the clients (negative values, qBittorrent's 8640000)
// to -1.
func etaOrUnknown(s int64) int64 {
	if s < 0 || s >= 8640000 {
		return -1
	}
	return s
}
