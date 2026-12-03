package requests

import (
	"context"
	"encoding/base32"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
)

// qbittorrent speaks the WebUI API v2 (qBittorrent 4.1 and newer) with a cookie session.
type qbittorrent struct {
	cfg ClientConfig
	tr  *transport
}

func newQBittorrent(cfg ClientConfig) *qbittorrent {
	hc := cfg.HTTP
	if hc == nil {
		hc = newHTTPClient(true)
	}
	return &qbittorrent{cfg: cfg, tr: &transport{hc: hc}}
}

func (q *qbittorrent) form(path string, v url.Values) (string, http.Header, []byte) {
	return joinURL(q.cfg.BaseURL, path), http.Header{
		"Content-Type": {"application/x-www-form-urlencoded"},
		"Referer":      {q.cfg.BaseURL + "/"}, // the WebUI rejects cross-site looking requests
	}, []byte(v.Encode())
}

func (q *qbittorrent) login(ctx context.Context) error {
	u, h, b := q.form("/api/v2/auth/login", url.Values{"username": {q.cfg.Username}, "password": {q.cfg.Password}})
	res, err := q.tr.do(ctx, http.MethodPost, u, h, b)
	if err != nil {
		return err
	}
	if res.Status == http.StatusForbidden {
		return newErr(CodeUnauthorized, "qBittorrent refused the login (HTTP 403); too many failed attempts block the address for a while")
	}
	if res.Status == http.StatusNotFound {
		return newErr(CodeNotFound, "qBittorrent's WebUI API was not found; check the URL and that qBittorrent is 4.1 or newer")
	}
	if err := statusErr(res.Status); err != nil {
		return err
	}
	body := strings.TrimSpace(string(res.Body))
	if body == "Fails." {
		return newErr(CodeUnauthorized, "wrong user name or password")
	}
	if body != "Ok." {
		return newErr(CodeBadResponse, "the answer is not qBittorrent's; is the URL right?")
	}
	return nil
}

// call sends a form request, logging in first if the session is missing or expired.
func (q *qbittorrent) call(ctx context.Context, method, path string, v url.Values) (*result, error) {
	for attempt := 0; ; attempt++ {
		var u string
		var h http.Header
		var b []byte
		if method == http.MethodGet {
			u = joinURL(q.cfg.BaseURL, path)
			if len(v) > 0 {
				u += "?" + v.Encode()
			}
			h = http.Header{"Referer": {q.cfg.BaseURL + "/"}}
		} else {
			u, h, b = q.form(path, v)
		}
		res, err := q.tr.do(ctx, method, u, h, b)
		if err != nil {
			return nil, err
		}
		if res.Status == http.StatusForbidden && attempt == 0 {
			if err := q.login(ctx); err != nil {
				return nil, err
			}
			continue
		}
		if res.Status == http.StatusForbidden {
			return nil, newErr(CodeUnauthorized, "qBittorrent refused the request (HTTP 403)")
		}
		return res, nil
	}
}

func (q *qbittorrent) Test(ctx context.Context) (string, error) {
	if err := q.login(ctx); err != nil {
		return "", err
	}
	res, err := q.call(ctx, http.MethodGet, "/api/v2/app/version", nil)
	if err != nil {
		return "", err
	}
	if err := statusErr(res.Status); err != nil {
		return "", err
	}
	return strings.TrimPrefix(strings.TrimSpace(string(res.Body)), "v"), nil
}

func (q *qbittorrent) Add(ctx context.Context, r AddRequest) (string, error) {
	v := url.Values{"urls": {r.URL}}
	if r.Category != "" {
		v.Set("category", r.Category)
	}
	res, err := q.call(ctx, http.MethodPost, "/api/v2/torrents/add", v)
	if err != nil {
		return "", err
	}
	if err := statusErr(res.Status); err != nil {
		return "", err
	}
	if strings.TrimSpace(string(res.Body)) == "Fails." {
		return "", newErr(CodeFailed, "qBittorrent did not accept the torrent")
	}
	return magnetHash(r.URL), nil
}

// magnetHash returns the info hash (lower-case hex) of a magnet link, or "".
func magnetHash(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "magnet" {
		return ""
	}
	for _, xt := range u.Query()["xt"] {
		h, ok := strings.CutPrefix(strings.ToLower(xt), "urn:btih:")
		if !ok {
			continue
		}
		if len(h) == 40 {
			if _, err := hex.DecodeString(h); err == nil {
				return h
			}
		}
		if len(h) == 32 {
			if b, err := base32.StdEncoding.DecodeString(strings.ToUpper(h)); err == nil {
				return hex.EncodeToString(b)
			}
		}
	}
	return ""
}

func (q *qbittorrent) List(ctx context.Context, category string) ([]Item, error) {
	v := url.Values{}
	if category != "" {
		v.Set("category", category)
	}
	res, err := q.call(ctx, http.MethodGet, "/api/v2/torrents/info", v)
	if err != nil {
		return nil, err
	}
	if err := statusErr(res.Status); err != nil {
		return nil, err
	}
	var raw []struct {
		Hash     string  `json:"hash"`
		Name     string  `json:"name"`
		Progress float64 `json:"progress"`
		State    string  `json:"state"`
		SavePath string  `json:"save_path"`
		Size     int64   `json:"size"`
		Total    int64   `json:"total_size"`
		Category string  `json:"category"`
		DLSpeed  int64   `json:"dlspeed"`
		ETA      int64   `json:"eta"`
	}
	if err := decodeJSON(res.Body, &raw); err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(raw))
	for _, t := range raw {
		size := t.Size
		if size == 0 {
			size = t.Total
		}
		out = append(out, Item{ID: t.Hash, Name: t.Name, Progress: t.Progress, State: qbState(t.State),
			SavePath: t.SavePath, Size: size, Category: t.Category, Speed: t.DLSpeed, ETA: etaOrUnknown(t.ETA)})
	}
	return out, nil
}

func qbState(s string) State {
	switch s {
	case "error", "missingFiles":
		return StateError
	case "pausedDL", "stoppedDL":
		return StatePaused
	case "pausedUP", "stoppedUP":
		return StateCompleted
	case "uploading", "stalledUP", "forcedUP", "queuedUP":
		return StateSeeding
	case "checkingUP", "checkingDL", "checkingResumeData", "allocating", "moving":
		return StateChecking
	case "queuedDL":
		return StateQueued
	default: // downloading, stalledDL, forcedDL, metaDL, forcedMetaDL
		return StateDownloading
	}
}

// post sends a command; the first path is tried and, if this qBittorrent does not know it (the
// commands were renamed in 5.0), the second.
func (q *qbittorrent) post(ctx context.Context, v url.Values, paths ...string) error {
	for i, p := range paths {
		res, err := q.call(ctx, http.MethodPost, p, v)
		if err != nil {
			return err
		}
		if res.Status == http.StatusNotFound && i < len(paths)-1 {
			continue
		}
		return statusErr(res.Status)
	}
	return nil
}

func (q *qbittorrent) Pause(ctx context.Context, id string) error {
	return q.post(ctx, url.Values{"hashes": {id}}, "/api/v2/torrents/pause", "/api/v2/torrents/stop")
}

func (q *qbittorrent) Resume(ctx context.Context, id string) error {
	return q.post(ctx, url.Values{"hashes": {id}}, "/api/v2/torrents/resume", "/api/v2/torrents/start")
}

func (q *qbittorrent) Remove(ctx context.Context, id string, deleteFiles bool) error {
	del := "false"
	if deleteFiles {
		del = "true"
	}
	return q.post(ctx, url.Values{"hashes": {id}, "deleteFiles": {del}}, "/api/v2/torrents/delete")
}
