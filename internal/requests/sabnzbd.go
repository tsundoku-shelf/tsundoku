package requests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// sabnzbd speaks SABnzbd's API (api?mode=...&apikey=...&output=json).
type sabnzbd struct {
	cfg ClientConfig
	tr  *transport
}

func newSABnzbd(cfg ClientConfig) *sabnzbd {
	hc := cfg.HTTP
	if hc == nil {
		hc = newHTTPClient(false)
	}
	return &sabnzbd{cfg: cfg, tr: &transport{hc: hc}}
}

// api calls the API and returns the decoded object. SABnzbd answers errors as {"status": false,
// "error": "..."} and sometimes with HTTP 200.
func (s *sabnzbd) api(ctx context.Context, q url.Values) (map[string]json.RawMessage, error) {
	q.Set("output", "json")
	q.Set("apikey", s.cfg.APIKey)
	res, err := s.tr.do(ctx, http.MethodGet, joinURL(s.cfg.BaseURL, "/api")+"?"+q.Encode(), nil, nil)
	if err != nil {
		return nil, err
	}
	if res.Status == http.StatusUnauthorized || res.Status == http.StatusForbidden {
		return nil, newErr(CodeUnauthorized, "SABnzbd refused the API key")
	}
	if err := statusErr(res.Status); err != nil {
		return nil, err
	}
	var out map[string]json.RawMessage
	if err := decodeJSON(res.Body, &out); err != nil {
		return nil, err
	}
	if raw, ok := out["error"]; ok {
		var msg string
		_ = json.Unmarshal(raw, &msg)
		if strings.Contains(strings.ToLower(msg), "api key") {
			return nil, newErr(CodeUnauthorized, "SABnzbd: %s", msg)
		}
		return nil, newErr(CodeFailed, "SABnzbd: %s", msg)
	}
	if raw, ok := out["status"]; ok && string(raw) == "false" {
		return nil, newErr(CodeFailed, "SABnzbd did not accept the request")
	}
	return out, nil
}

func (s *sabnzbd) Test(ctx context.Context) (string, error) {
	// "version" works without a key, so a protected call comes first.
	if _, err := s.api(ctx, url.Values{"mode": {"queue"}, "limit": {"1"}}); err != nil {
		return "", err
	}
	out, err := s.api(ctx, url.Values{"mode": {"version"}})
	if err != nil {
		return "", err
	}
	var v string
	_ = json.Unmarshal(out["version"], &v)
	return v, nil
}

func (s *sabnzbd) Add(ctx context.Context, r AddRequest) (string, error) {
	q := url.Values{"mode": {"addurl"}, "name": {r.URL}}
	if r.Title != "" {
		q.Set("nzbname", r.Title)
	}
	if r.Category != "" {
		q.Set("cat", r.Category)
	}
	out, err := s.api(ctx, q)
	if err != nil {
		return "", err
	}
	var ids []string
	_ = json.Unmarshal(out["nzo_ids"], &ids)
	if len(ids) > 0 {
		return ids[0], nil
	}
	return "", nil
}

func (s *sabnzbd) List(ctx context.Context, category string) ([]Item, error) {
	out, err := s.api(ctx, url.Values{"mode": {"queue"}})
	if err != nil {
		return nil, err
	}
	var queue struct {
		KBPerSec string `json:"kbpersec"`
		Slots    []struct {
			ID     string `json:"nzo_id"`
			Name   string `json:"filename"`
			Pct    string `json:"percentage"`
			Status string `json:"status"`
			MB     string `json:"mb"`
			Cat    string `json:"cat"`
			Left   string `json:"timeleft"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(out["queue"], &queue); err != nil {
		return nil, newErr(CodeBadResponse, "unexpected answer to the queue request")
	}
	items := []Item{}
	kbps, _ := strconv.ParseFloat(queue.KBPerSec, 64)
	speedGiven := false
	for _, sl := range queue.Slots {
		if category != "" && sl.Cat != category {
			continue
		}
		pct, _ := strconv.ParseFloat(sl.Pct, 64)
		mb, _ := strconv.ParseFloat(sl.MB, 64)
		st := StateDownloading
		switch strings.ToLower(sl.Status) {
		case "paused":
			st = StatePaused
		case "queued", "grabbing", "fetching", "propagating":
			st = StateQueued
		}
		it := Item{ID: sl.ID, Name: sl.Name, Progress: pct / 100, State: st, Size: int64(mb * 1024 * 1024), Category: sl.Cat, ETA: -1}
		if st == StateDownloading {
			it.ETA = parseTimeLeft(sl.Left)
			if !speedGiven { // SABnzbd only tells the speed of the whole queue
				it.Speed, speedGiven = int64(kbps*1024), true
			}
		}
		items = append(items, it)
	}
	out, err = s.api(ctx, url.Values{"mode": {"history"}, "limit": {"100"}})
	if err != nil {
		return nil, err
	}
	var hist struct {
		Slots []struct {
			ID      string `json:"nzo_id"`
			Name    string `json:"name"`
			Storage string `json:"storage"`
			Bytes   int64  `json:"bytes"`
			Status  string `json:"status"`
			Cat     string `json:"category"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(out["history"], &hist); err != nil {
		return nil, newErr(CodeBadResponse, "unexpected answer to the history request")
	}
	for _, sl := range hist.Slots {
		if category != "" && sl.Cat != category {
			continue
		}
		it := Item{ID: sl.ID, Name: sl.Name, SavePath: sl.Storage, Size: sl.Bytes, Category: sl.Cat, Progress: 1, ETA: -1}
		switch strings.ToLower(sl.Status) {
		case "completed":
			it.State = StateCompleted
		case "failed":
			it.State, it.Progress = StateError, 0
		default: // Verifying, Repairing, Extracting, Moving, Running ...
			it.State = StateProcessing
		}
		items = append(items, it)
	}
	return items, nil
}

func (s *sabnzbd) Pause(ctx context.Context, id string) error {
	_, err := s.api(ctx, url.Values{"mode": {"queue"}, "name": {"pause"}, "value": {id}})
	return err
}

func (s *sabnzbd) Resume(ctx context.Context, id string) error {
	_, err := s.api(ctx, url.Values{"mode": {"queue"}, "name": {"resume"}, "value": {id}})
	return err
}

// Remove deletes the job from the queue or, if it is finished, from the history.
func (s *sabnzbd) Remove(ctx context.Context, id string, deleteFiles bool) error {
	del := "0"
	if deleteFiles {
		del = "1"
	}
	for _, mode := range []string{"queue", "history"} {
		out, err := s.api(ctx, url.Values{"mode": {mode}, "name": {"delete"}, "value": {id}, "del_files": {del}})
		if err != nil {
			return err
		}
		if string(out["status"]) == "true" {
			return nil
		}
	}
	return nil
}

// parseTimeLeft reads SABnzbd's "H:MM:SS" (or "D:HH:MM:SS") into seconds; -1 if it is not one.
func parseTimeLeft(s string) int64 {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 || len(parts) > 4 {
		return -1
	}
	var total int64
	for _, p := range parts {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n < 0 {
			return -1
		}
		total = total*60 + n
	}
	if len(parts) == 4 { // days are not base 60
		d, _ := strconv.ParseInt(parts[0], 10, 64)
		h, _ := strconv.ParseInt(parts[1], 10, 64)
		m, _ := strconv.ParseInt(parts[2], 10, 64)
		sec, _ := strconv.ParseInt(parts[3], 10, 64)
		total = ((d*24+h)*60+m)*60 + sec
	}
	return total
}
