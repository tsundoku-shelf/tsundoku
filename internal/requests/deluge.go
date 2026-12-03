package requests

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
)

// deluge speaks the JSON-RPC of the Deluge WebUI (/json). The web UI must be connected to a daemon.
type deluge struct {
	cfg    ClientConfig
	tr     *transport
	nextID int
	authed bool
}

func newDeluge(cfg ClientConfig) *deluge {
	hc := cfg.HTTP
	if hc == nil {
		hc = newHTTPClient(true)
	}
	return &deluge{cfg: cfg, tr: &transport{hc: hc}}
}

func (d *deluge) call(ctx context.Context, method string, params ...any) (json.RawMessage, error) {
	if params == nil {
		params = []any{}
	}
	d.nextID++
	body, _ := json.Marshal(map[string]any{"method": method, "params": params, "id": d.nextID})
	res, err := d.tr.do(ctx, http.MethodPost, joinURL(d.cfg.BaseURL, "/json"),
		http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json"}}, body)
	if err != nil {
		return nil, err
	}
	if err := statusErr(res.Status); err != nil {
		if res.Status == http.StatusNotFound {
			return nil, newErr(CodeNotFound, "Deluge's /json endpoint was not found; use the address of the Deluge web UI")
		}
		return nil, err
	}
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	if err := decodeJSON(res.Body, &out); err != nil {
		return nil, err
	}
	if out.Error != nil {
		if out.Error.Code == 1 { // "Not authenticated"
			d.authed = false
			return nil, newErr(CodeUnauthorized, "Deluge: %s", out.Error.Message)
		}
		return nil, newErr(CodeFailed, "Deluge: %s", out.Error.Message)
	}
	return out.Result, nil
}

// connect logs in and makes sure the web UI is connected to a daemon.
func (d *deluge) connect(ctx context.Context) error {
	if d.authed {
		return nil
	}
	r, err := d.call(ctx, "auth.login", d.cfg.Password)
	if err != nil {
		return err
	}
	var ok bool
	if json.Unmarshal(r, &ok) != nil || !ok {
		return newErr(CodeUnauthorized, "wrong password for the Deluge web UI")
	}
	d.authed = true
	r, err = d.call(ctx, "web.connected")
	if err != nil {
		return err
	}
	if json.Unmarshal(r, &ok) == nil && ok {
		return nil
	}
	r, err = d.call(ctx, "web.get_hosts")
	if err != nil {
		return err
	}
	var hosts [][]any
	if json.Unmarshal(r, &hosts) != nil || len(hosts) == 0 || len(hosts[0]) == 0 {
		return newErr(CodeFailed, "the Deluge web UI knows no daemon to connect to")
	}
	id, _ := hosts[0][0].(string)
	_, err = d.call(ctx, "web.connect", id)
	return err
}

func (d *deluge) Test(ctx context.Context) (string, error) {
	if err := d.connect(ctx); err != nil {
		return "", err
	}
	r, err := d.call(ctx, "daemon.info")
	if err != nil {
		return "", err
	}
	var v string
	_ = json.Unmarshal(r, &v)
	return v, nil
}

func (d *deluge) Add(ctx context.Context, r AddRequest) (string, error) {
	if err := d.connect(ctx); err != nil {
		return "", err
	}
	var id string
	if strings.HasPrefix(r.URL, "magnet:") {
		res, err := d.call(ctx, "core.add_torrent_magnet", r.URL, map[string]any{})
		if err != nil {
			return "", err
		}
		_ = json.Unmarshal(res, &id)
	} else {
		res, err := d.call(ctx, "web.download_torrent_from_url", r.URL, "")
		if err != nil {
			return "", err
		}
		var path string
		if json.Unmarshal(res, &path) != nil || path == "" {
			return "", newErr(CodeFailed, "Deluge could not fetch the torrent file")
		}
		res, err = d.call(ctx, "web.add_torrents", []any{map[string]any{"path": path, "options": map[string]any{}}})
		if err != nil {
			return "", err
		}
		var added [][]any // [[true, "hash"]]
		if json.Unmarshal(res, &added) == nil && len(added) > 0 && len(added[0]) == 2 {
			if ok, _ := added[0][0].(bool); ok {
				id, _ = added[0][1].(string)
			}
		}
	}
	if id == "" && magnetHash(r.URL) != "" {
		id = magnetHash(r.URL)
	}
	if id != "" && r.Category != "" {
		// Labels need the Label plugin; without it the torrent is added unlabelled.
		_, _ = d.call(ctx, "label.add", r.Category)
		_, _ = d.call(ctx, "label.set_torrent", id, r.Category)
	}
	return id, nil
}

func (d *deluge) List(ctx context.Context, category string) ([]Item, error) {
	if err := d.connect(ctx); err != nil {
		return nil, err
	}
	res, err := d.call(ctx, "web.update_ui", []string{"name", "progress", "state", "save_path", "total_size", "label", "download_payload_rate", "eta"}, map[string]any{})
	if err != nil {
		return nil, err
	}
	var ui struct {
		Torrents map[string]struct {
			Name     string  `json:"name"`
			Progress float64 `json:"progress"` // 0 to 100
			State    string  `json:"state"`
			SavePath string  `json:"save_path"`
			Size     int64   `json:"total_size"`
			Label    string  `json:"label"`
			Rate     int64   `json:"download_payload_rate"`
			ETA      float64 `json:"eta"`
		} `json:"torrents"`
	}
	if err := decodeJSON(res, &ui); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(ui.Torrents))
	for id := range ui.Torrents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := []Item{}
	for _, id := range ids {
		x := ui.Torrents[id]
		if category != "" && x.Label != category {
			continue
		}
		it := Item{ID: id, Name: x.Name, Progress: x.Progress / 100, SavePath: x.SavePath, Size: x.Size, Category: x.Label, Speed: x.Rate, ETA: etaOrUnknown(int64(x.ETA))}
		switch x.State {
		case "Error":
			it.State = StateError
		case "Paused":
			it.State = StatePaused
			if it.Progress >= 1 {
				it.State = StateCompleted
			}
		case "Seeding":
			it.State = StateSeeding
		case "Queued":
			it.State = StateQueued
		case "Checking", "Allocating", "Moving":
			it.State = StateChecking
		default:
			it.State = StateDownloading
		}
		out = append(out, it)
	}
	return out, nil
}

func (d *deluge) simple(ctx context.Context, method string, params ...any) error {
	if err := d.connect(ctx); err != nil {
		return err
	}
	_, err := d.call(ctx, method, params...)
	return err
}

func (d *deluge) Pause(ctx context.Context, id string) error {
	return d.simple(ctx, "core.pause_torrent", []string{id})
}

func (d *deluge) Resume(ctx context.Context, id string) error {
	return d.simple(ctx, "core.resume_torrent", []string{id})
}

func (d *deluge) Remove(ctx context.Context, id string, deleteFiles bool) error {
	return d.simple(ctx, "core.remove_torrent", id, deleteFiles)
}
