package requests

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// nzbget speaks NZBGet's JSON-RPC (/jsonrpc) with HTTP basic authentication.
type nzbget struct {
	cfg ClientConfig
	tr  *transport
}

func newNZBGet(cfg ClientConfig) *nzbget {
	hc := cfg.HTTP
	if hc == nil {
		hc = newHTTPClient(false)
	}
	return &nzbget{cfg: cfg, tr: &transport{hc: hc}}
}

func (n *nzbget) call(ctx context.Context, method string, params ...any) (json.RawMessage, error) {
	if params == nil {
		params = []any{}
	}
	body, _ := json.Marshal(map[string]any{"method": method, "params": params, "id": 1})
	h := basicAuth(n.cfg.Username, n.cfg.Password)
	if h == nil {
		h = http.Header{}
	}
	h.Set("Content-Type", "application/json")
	res, err := n.tr.do(ctx, http.MethodPost, joinURL(n.cfg.BaseURL, "/jsonrpc"), h, body)
	if err != nil {
		return nil, err
	}
	if err := statusErr(res.Status); err != nil {
		if res.Status == http.StatusNotFound {
			return nil, newErr(CodeNotFound, "NZBGet's /jsonrpc endpoint was not found; check the URL")
		}
		return nil, err
	}
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := decodeJSON(res.Body, &out); err != nil {
		return nil, err
	}
	if out.Error != nil {
		return nil, newErr(CodeFailed, "NZBGet: %s", out.Error.Message)
	}
	return out.Result, nil
}

func (n *nzbget) Test(ctx context.Context) (string, error) {
	r, err := n.call(ctx, "version")
	if err != nil {
		return "", err
	}
	var v string
	if json.Unmarshal(r, &v) != nil || v == "" {
		return "", newErr(CodeBadResponse, "the answer is not NZBGet's; is the URL right?")
	}
	return v, nil
}

func (n *nzbget) Add(ctx context.Context, r AddRequest) (string, error) {
	res, err := n.call(ctx, "append", r.Title, r.URL, r.Category, 0, false, false, "", 0, "SCORE", []any{})
	if err != nil {
		return "", err
	}
	var id int
	if json.Unmarshal(res, &id) != nil || id <= 0 {
		return "", newErr(CodeFailed, "NZBGet did not accept the download")
	}
	return strconv.Itoa(id), nil
}

func (n *nzbget) List(ctx context.Context, category string) ([]Item, error) {
	res, err := n.call(ctx, "listgroups", 0)
	if err != nil {
		return nil, err
	}
	var groups []struct {
		ID       int    `json:"NZBID"`
		Name     string `json:"NZBName"`
		Status   string `json:"Status"`
		Category string `json:"Category"`
		DestDir  string `json:"DestDir"`
		SizeMB   int64  `json:"FileSizeMB"`
		RemainMB int64  `json:"RemainingSizeMB"`
		PausedMB int64  `json:"PausedSizeMB"`
	}
	if err := decodeJSON(res, &groups); err != nil {
		return nil, err
	}
	items := []Item{}
	// The queue tells no speed per download; the status has the one of the whole client.
	var rate int64
	if st, err := n.call(ctx, "status"); err == nil {
		var s struct {
			Rate int64 `json:"DownloadRate"`
		}
		if decodeJSON(st, &s) == nil {
			rate = s.Rate
		}
	}
	rateGiven := false
	for _, g := range groups {
		if category != "" && g.Category != category {
			continue
		}
		it := Item{ID: strconv.Itoa(g.ID), Name: g.Name, SavePath: g.DestDir, Size: g.SizeMB << 20, Category: g.Category, ETA: -1}
		if g.SizeMB > 0 {
			it.Progress = float64(g.SizeMB-g.RemainMB) / float64(g.SizeMB)
		}
		switch {
		case g.Status == "PAUSED":
			it.State = StatePaused
		case g.Status == "QUEUED":
			it.State = StateQueued
		case strings.HasPrefix(g.Status, "DOWNLOADING"), strings.HasPrefix(g.Status, "FETCHING"):
			it.State = StateDownloading
			if !rateGiven && rate > 0 {
				it.Speed, rateGiven = rate, true
				it.ETA = g.RemainMB << 20 / rate
			}
		default: // LOADING_PARS, VERIFYING_*, REPAIRING, UNPACKING, MOVING, POST-PROCESSING
			it.State = StateProcessing
		}
		items = append(items, it)
	}
	res, err = n.call(ctx, "history", false)
	if err != nil {
		return nil, err
	}
	var hist []struct {
		ID       int    `json:"NZBID"`
		Name     string `json:"Name"`
		Status   string `json:"Status"` // SUCCESS/ALL, FAILURE/PAR, ...
		Category string `json:"Category"`
		DestDir  string `json:"DestDir"`
		SizeMB   int64  `json:"FileSizeMB"`
	}
	if err := decodeJSON(res, &hist); err != nil {
		return nil, err
	}
	for _, h := range hist {
		if category != "" && h.Category != category {
			continue
		}
		it := Item{ID: strconv.Itoa(h.ID), Name: h.Name, SavePath: h.DestDir, Size: h.SizeMB << 20, Category: h.Category, Progress: 1, ETA: -1}
		if strings.HasPrefix(h.Status, "SUCCESS") {
			it.State = StateCompleted
		} else {
			it.State, it.Progress = StateError, 0
		}
		items = append(items, it)
	}
	return items, nil
}

func (n *nzbget) edit(ctx context.Context, cmd, id string) error {
	nid, err := strconv.Atoi(id)
	if err != nil {
		return newErr(CodeFailed, "not an NZBGet ID: %q", id)
	}
	res, err := n.call(ctx, "editqueue", cmd, "", []int{nid})
	if err != nil {
		return err
	}
	var ok bool
	if json.Unmarshal(res, &ok) != nil || !ok {
		return newErr(CodeFailed, "NZBGet did not find the download")
	}
	return nil
}

func (n *nzbget) Pause(ctx context.Context, id string) error  { return n.edit(ctx, "GroupPause", id) }
func (n *nzbget) Resume(ctx context.Context, id string) error { return n.edit(ctx, "GroupResume", id) }

// Remove takes the download out of the queue; finished ones are removed from the history.
func (n *nzbget) Remove(ctx context.Context, id string, deleteFiles bool) error {
	cmd, hist := "GroupDelete", "HistoryDelete"
	if deleteFiles {
		cmd, hist = "GroupFinalDelete", "HistoryFinalDelete"
	}
	if err := n.edit(ctx, cmd, id); err == nil {
		return nil
	}
	return n.edit(ctx, hist, id)
}
