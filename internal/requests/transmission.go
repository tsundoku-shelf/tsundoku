package requests

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// transmission speaks the RPC protocol; the session ID is requested with the 409 handshake.
type transmission struct {
	cfg       ClientConfig
	tr        *transport
	sessionID string
}

func newTransmission(cfg ClientConfig) *transmission {
	hc := cfg.HTTP
	if hc == nil {
		hc = newHTTPClient(false)
	}
	return &transmission{cfg: cfg, tr: &transport{hc: hc}}
}

func (t *transmission) endpoint() string {
	b := strings.TrimRight(t.cfg.BaseURL, "/")
	if strings.HasSuffix(b, "/rpc") {
		return b
	}
	if strings.HasSuffix(b, "/transmission") {
		return b + "/rpc"
	}
	return b + "/transmission/rpc"
}

func (t *transmission) rpc(ctx context.Context, method string, args map[string]any) (map[string]json.RawMessage, error) {
	body, _ := json.Marshal(map[string]any{"method": method, "arguments": args})
	var res *result
	for attempt := 0; attempt < 2; attempt++ {
		h := basicAuth(t.cfg.Username, t.cfg.Password)
		if h == nil {
			h = http.Header{}
		}
		h.Set("Content-Type", "application/json")
		if t.sessionID != "" {
			h.Set("X-Transmission-Session-Id", t.sessionID)
		}
		var err error
		res, err = t.tr.do(ctx, http.MethodPost, t.endpoint(), h, body)
		if err != nil {
			return nil, err
		}
		if res.Status == http.StatusConflict {
			t.sessionID = res.Header.Get("X-Transmission-Session-Id")
			if t.sessionID == "" {
				return nil, newErr(CodeBadResponse, "the answer is not Transmission's; is the URL right?")
			}
			continue
		}
		break
	}
	if res.Status == http.StatusConflict {
		return nil, newErr(CodeFailed, "Transmission keeps refusing the session ID")
	}
	if err := statusErr(res.Status); err != nil {
		return nil, err
	}
	var out struct {
		Result    string                     `json:"result"`
		Arguments map[string]json.RawMessage `json:"arguments"`
	}
	if err := decodeJSON(res.Body, &out); err != nil {
		return nil, err
	}
	if out.Result != "success" {
		return nil, newErr(CodeFailed, "Transmission: %s", out.Result)
	}
	return out.Arguments, nil
}

func (t *transmission) Test(ctx context.Context) (string, error) {
	args, err := t.rpc(ctx, "session-get", nil)
	if err != nil {
		return "", err
	}
	var v string
	_ = json.Unmarshal(args["version"], &v)
	if v == "" {
		return "", newErr(CodeBadResponse, "the answer is not Transmission's; is the URL right?")
	}
	return v, nil
}

func (t *transmission) Add(ctx context.Context, r AddRequest) (string, error) {
	a := map[string]any{"filename": r.URL}
	if r.Category != "" {
		a["labels"] = []string{r.Category}
	}
	args, err := t.rpc(ctx, "torrent-add", a)
	if err != nil {
		return "", err
	}
	for _, k := range []string{"torrent-added", "torrent-duplicate"} {
		var tor struct {
			Hash string `json:"hashString"`
		}
		if json.Unmarshal(args[k], &tor) == nil && tor.Hash != "" {
			return tor.Hash, nil
		}
	}
	return "", nil
}

func (t *transmission) List(ctx context.Context, category string) ([]Item, error) {
	args, err := t.rpc(ctx, "torrent-get", map[string]any{"fields": []string{
		"hashString", "name", "percentDone", "status", "downloadDir", "totalSize", "error", "labels", "rateDownload", "eta"}})
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Hash    string   `json:"hashString"`
		Name    string   `json:"name"`
		Percent float64  `json:"percentDone"`
		Status  int      `json:"status"`
		Dir     string   `json:"downloadDir"`
		Size    int64    `json:"totalSize"`
		Error   int      `json:"error"`
		Labels  []string `json:"labels"`
		Rate    int64    `json:"rateDownload"`
		ETA     int64    `json:"eta"`
	}
	if err := json.Unmarshal(args["torrents"], &raw); err != nil {
		return nil, newErr(CodeBadResponse, "unexpected answer to torrent-get")
	}
	out := make([]Item, 0, len(raw))
	for _, x := range raw {
		cat := ""
		match := category == ""
		for _, l := range x.Labels {
			if l == category {
				match = true
			}
			if cat == "" {
				cat = l
			}
		}
		if category != "" && match {
			cat = category
		}
		if !match {
			continue
		}
		it := Item{ID: x.Hash, Name: x.Name, Progress: x.Percent, SavePath: x.Dir, Size: x.Size, Category: cat, Speed: x.Rate, ETA: etaOrUnknown(x.ETA)}
		switch {
		case x.Error != 0:
			it.State = StateError
		case x.Status == 0 && x.Percent >= 1:
			it.State = StateCompleted
		case x.Status == 0:
			it.State = StatePaused
		case x.Status == 1 || x.Status == 2:
			it.State = StateChecking
		case x.Status == 3:
			it.State = StateQueued
		case x.Status == 5 || x.Status == 6:
			it.State = StateSeeding
		default:
			it.State = StateDownloading
		}
		out = append(out, it)
	}
	return out, nil
}

func (t *transmission) Pause(ctx context.Context, id string) error {
	_, err := t.rpc(ctx, "torrent-stop", map[string]any{"ids": []string{id}})
	return err
}

func (t *transmission) Resume(ctx context.Context, id string) error {
	_, err := t.rpc(ctx, "torrent-start", map[string]any{"ids": []string{id}})
	return err
}

func (t *transmission) Remove(ctx context.Context, id string, deleteFiles bool) error {
	_, err := t.rpc(ctx, "torrent-remove", map[string]any{"ids": []string{id}, "delete-local-data": deleteFiles})
	return err
}
