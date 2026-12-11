package server

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/requests"
)

// Searching the indexers and downloading, for librarians and admins: the list of releases found,
// picking one, search again, control of the download and the status of the clients.
// See docs/requests.md, "Stage 3".

func (a *requestsAPI) downloadRoutes(r chi.Router) {
	r.Get("/requests/downloads/status", a.downloadStatus)
	r.Get("/requests/{id}/releases", a.releases)
	r.Get("/requests/{id}/releases/query", a.releaseQuery)
	r.Post("/requests/{id}/grab", a.grab)
	r.Post("/requests/{id}/search", a.searchAgain)
	r.Post("/requests/{id}/pause", a.pause)
	r.Post("/requests/{id}/resume", a.resume)
	r.Post("/requests/{id}/remove", a.removeDownload)
	r.Post("/requests/{id}/import", a.retryImport)
}

// downloadJSON is the download of a request. Everyone who sees the request sees how far it is;
// only librarians and admins see where it runs and what it is.
type downloadJSON struct {
	State    requests.State `json:"state"`
	Progress float64        `json:"progress"` // 0 to 1
	ETA      int64          `json:"eta"`      // seconds; -1 unknown
	Speed    *int64         `json:"speed,omitempty"`
	Client   string         `json:"client,omitempty"`
	Kind     requests.Kind  `json:"client_kind,omitempty"`
	Release  string         `json:"release,omitempty"`
	Indexer  string         `json:"indexer,omitempty"`
	Protocol string         `json:"protocol,omitempty"`
	Size     int64          `json:"size,omitempty"`
}

func downloadView(r *requests.Request, staff bool) *downloadJSON {
	if r.Status != requests.StatusDownloading && r.Status != requests.StatusImporting {
		return nil
	}
	d := &downloadJSON{State: r.DownloadState, Progress: r.DownloadProgress, ETA: r.DownloadETA}
	if staff {
		d.Speed, d.Client, d.Kind = &r.DownloadSpeed, r.ClientName, r.ClientKind
		d.Release, d.Indexer, d.Protocol, d.Size = r.ReleaseTitle, r.ReleaseIndexer, r.ReleaseProtocol, r.ReleaseSize
	}
	return d
}

// publicDetail is the status detail for readers: the kind of problem without the names of the
// services behind it.
func publicDetail(d string) string {
	if strings.HasPrefix(d, requests.DetailImportedInto) {
		return "imported"
	}
	for _, p := range []string{requests.DetailImportRetry, requests.DetailProwlarrDown, requests.DetailGrabFailed, requests.DetailClientError, requests.DetailNoClient} {
		if strings.HasPrefix(d, p) {
			return p
		}
	}
	if strings.HasSuffix(d, requests.DetailClientDown) {
		return requests.DetailClientDown
	}
	return d
}

// searchStates are those in which a request has no release yet.
var searchStates = []requests.Status{requests.StatusApproved, requests.StatusSearching, requests.StatusFailed}

func canSearch(r *requests.Request) bool {
	for _, s := range searchStates {
		if r.Status == s {
			return true
		}
	}
	return false
}

// serviceError answers a failure of Prowlarr, a download client or the grab itself.
func serviceError(w http.ResponseWriter, err error) {
	var re *requests.Error
	switch {
	case errors.Is(err, requests.ErrNoIndexer):
		writeErrorCode(w, http.StatusServiceUnavailable, "not_configured", "Prowlarr is not set up or switched off")
	case errors.Is(err, requests.ErrNoClient):
		writeErrorCode(w, http.StatusConflict, "no_client", "no download client is enabled for this kind of release")
	case errors.Is(err, requests.ErrBadRelease):
		writeErrorCode(w, http.StatusBadRequest, "bad_release", "the release cannot be downloaded")
	case errors.Is(err, requests.ErrUnknownRelease):
		writeErrorCode(w, http.StatusNotFound, "unknown_release", "the release is not in the search results; search again")
	case errors.Is(err, requests.ErrNoDownload):
		writeErrorCode(w, http.StatusConflict, "no_download", "the request has no download in a client")
	case errors.As(err, &re):
		writeErrorCode(w, http.StatusBadGateway, string(re.Code), re.Msg)
	case errors.Is(err, requests.ErrConflict), errors.Is(err, requests.ErrNotFound):
		requestsError(w, err)
	default:
		writeErrorCode(w, http.StatusBadGateway, "failed", err.Error())
	}
}

type releaseJSON struct {
	GUID        string          `json:"guid"`
	Title       string          `json:"title"`
	Indexer     string          `json:"indexer"`
	Protocol    string          `json:"protocol"`
	Size        int64           `json:"size"`
	Seeders     *int            `json:"seeders"`
	Leechers    *int            `json:"leechers"`
	PublishDate *time.Time      `json:"publish_date"`
	AgeDays     *int            `json:"age_days"`
	InfoURL     string          `json:"info_url,omitempty"`
	Format      string          `json:"format"`
	Language    string          `json:"language"`
	Score       float64         `json:"score"`
	Breakdown   []requests.Part `json:"breakdown"`
	Rejected    string          `json:"rejected,omitempty"`
	NotAuto     string          `json:"not_auto,omitempty"` // why the worker would not grab it by itself
	Recommended bool            `json:"recommended"`
}

// releases runs the search now and returns what was found with its score.
// releaseQuery is the query the automatic search starts with, without asking the indexers: the
// release sheet fills its search field with it right away.
func (a *requestsAPI) releaseQuery(w http.ResponseWriter, r *http.Request) {
	req, ok := a.target(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"query": a.dl.AutoQuery(r.Context(), req)})
}

func (a *requestsAPI) releases(w http.ResponseWriter, r *http.Request) {
	req, ok := a.target(w, r)
	if !ok {
		return
	}
	custom := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(custom) > 200 {
		writeError(w, http.StatusBadRequest, "the query is too long (200 characters at most)")
		return
	}
	ranked, err := a.dl.Releases(r.Context(), req, custom)
	if err != nil {
		serviceError(w, err)
		return
	}
	now := time.Now()
	out := make([]releaseJSON, 0, len(ranked))
	for _, s := range ranked {
		rl := s.Release
		j := releaseJSON{GUID: rl.GUID, Title: rl.Title, Indexer: rl.Indexer, Protocol: rl.Protocol, Size: rl.Size, Seeders: rl.Seeders,
			Leechers: rl.Leechers, InfoURL: safeInfoURL(rl.InfoURL), Format: s.Score.Format, Language: s.Score.Language, Score: s.Score.Total,
			Breakdown: s.Score.Parts, Rejected: s.Score.Rejected, NotAuto: s.Score.NotAuto, Recommended: s.Recommended}
		if !rl.PublishDate.IsZero() && rl.PublishDate.Year() > 1970 {
			t := rl.PublishDate
			days := int(now.Sub(t).Hours() / 24)
			j.PublishDate, j.AgeDays = &t, &days
		}
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "query": a.dl.AutoQuery(r.Context(), req), "wanted_language": requests.LanguageCode(a.dl.Wanted(r.Context(), req).Language)})
}

// safeInfoURL keeps only web addresses; the page links to it.
func safeInfoURL(u string) string {
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	return ""
}

type grabInput struct {
	GUID        string `json:"guid"`
	DownloadURL string `json:"download_url"`
	Protocol    string `json:"protocol"`
	Title       string `json:"title"`
}

func (a *requestsAPI) grab(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	req, ok := a.target(w, r)
	if !ok {
		return
	}
	var in grabInput
	if !decode(w, r, &in) {
		return
	}
	if !canSearch(req) {
		writeError(w, http.StatusConflict, "the request is "+string(req.Status)+" and cannot be given another release")
		return
	}
	var out *requests.Request
	var err error
	switch {
	case in.GUID != "":
		out, err = a.dl.GrabByGUID(r.Context(), req, in.GUID, searchStates)
	case in.DownloadURL != "" && (in.Protocol == "torrent" || in.Protocol == "usenet"):
		if err = a.dl.CheckAddress(r.Context(), in.DownloadURL); err == nil {
			rel := requests.Release{Title: strings.TrimSpace(in.Title), Protocol: in.Protocol, DownloadURL: in.DownloadURL, Indexer: "manual"}
			if rel.Title == "" {
				rel.Title = req.Title
			}
			if strings.HasPrefix(in.DownloadURL, "magnet:") {
				rel.DownloadURL, rel.MagnetURL = "", in.DownloadURL
			}
			out, err = a.dl.Grab(r.Context(), req.ID, rel, searchStates)
		}
	default:
		writeError(w, http.StatusBadRequest, "guid, or download_url and protocol (torrent or usenet), is required")
		return
	}
	if err != nil {
		serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.requestView(u, out))
}

func (a *requestsAPI) searchAgain(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	req, ok := a.target(w, r)
	if !ok {
		return
	}
	out, err := a.store.SearchAgain(r.Context(), req.ID)
	if err != nil {
		serviceError(w, err)
		return
	}
	a.dl.Kick()
	writeJSON(w, http.StatusOK, a.requestView(u, out))
}

func (a *requestsAPI) control(w http.ResponseWriter, r *http.Request, do func(*requests.Request) error) {
	u := currentUser(r)
	req, ok := a.target(w, r)
	if !ok {
		return
	}
	if err := do(req); err != nil {
		serviceError(w, err)
		return
	}
	out, err := a.store.Request(r.Context(), req.ID)
	if err != nil {
		requestsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.requestView(u, out))
}

func (a *requestsAPI) pause(w http.ResponseWriter, r *http.Request) {
	a.control(w, r, func(req *requests.Request) error { return a.dl.Pause(r.Context(), req) })
}

func (a *requestsAPI) resume(w http.ResponseWriter, r *http.Request) {
	a.control(w, r, func(req *requests.Request) error { return a.dl.Resume(r.Context(), req) })
}

// removeDownload takes the download out of the client. The request goes back to "approved" (search
// again) or, with cancel, to "cancelled".
func (a *requestsAPI) removeDownload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeleteFiles bool `json:"delete_files"`
		Cancel      bool `json:"cancel"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	a.control(w, r, func(req *requests.Request) error {
		_, err := a.dl.Remove(r.Context(), req, in.DeleteFiles, in.Cancel)
		return err
	})
}

func (a *requestsAPI) downloadStatus(w http.ResponseWriter, r *http.Request) {
	st, err := a.dl.Status(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	var speed int64
	active := 0
	for _, c := range st {
		speed += c.Speed
		active += c.Active
	}
	writeJSON(w, http.StatusOK, map[string]any{"clients": st, "active": active, "speed": speed})
}

// retryImport imports a download again, after a failed import and the settings were fixed.
func (a *requestsAPI) retryImport(w http.ResponseWriter, r *http.Request) {
	a.control(w, r, func(req *requests.Request) error {
		_, err := a.dl.RetryImport(r.Context(), req.ID)
		return err
	})
}
