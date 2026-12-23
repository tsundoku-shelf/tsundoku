package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
)

// requestsAPI configures the services behind requests: Prowlarr and the download clients. Admins
// only. Secrets are write-only: the answers say whether one is stored, never what it is.
type requestsAPI struct {
	store *requests.Store
	db    *sql.DB
	meta  *metadata.Service
	box   *secrets.Box
	dl    *requests.Service
	// series changes series and their volume lists.
	series *requests.SeriesService
}

func (a *requestsAPI) routes(r chi.Router) {
	a.itemRoutes(r)
	a.volumeRoutes(r)
	a.seriesRoutes(r)
	admin := r.With(requireRole(auth.RoleAdmin))
	admin.Get("/requests/prowlarr", a.getProwlarr)
	admin.Put("/requests/prowlarr", a.putProwlarr)
	admin.Delete("/requests/prowlarr", a.deleteProwlarr)
	admin.Post("/requests/prowlarr/test", a.testProwlarr)
	admin.Post("/requests/prowlarr/categories", a.prowlarrCategories)
	admin.Get("/requests/settings", a.getSettings)
	admin.Put("/requests/settings", a.putSettings)

	admin.Get("/requests/download-clients", a.listClients)
	admin.Post("/requests/download-clients", a.createClient)
	admin.Post("/requests/download-clients/test", a.testClientDraft)
	admin.Put("/requests/download-clients/{id}", a.updateClient)
	admin.Delete("/requests/download-clients/{id}", a.deleteClient)
	admin.Post("/requests/download-clients/{id}/test", a.testClientStored)

	admin.Get("/requests/import-targets", a.getImportTargets)
	admin.Put("/requests/import-targets", a.putImportTargets)
}

type categoriesJSON struct {
	Book  []int `json:"book"`
	Manga []int `json:"manga"`
	Comic []int `json:"comic"`
}

type prowlarrJSON struct {
	Configured bool           `json:"configured"`
	Name       string         `json:"name"`
	BaseURL    string         `json:"base_url"`
	HasAPIKey  bool           `json:"has_api_key"`
	Enabled    bool           `json:"enabled"`
	Categories categoriesJSON `json:"categories"`
}

func nonNil(s []int) []int {
	if s == nil {
		return []int{}
	}
	return s
}

func prowlarrView(c *requests.IndexerConfig) prowlarrJSON {
	if c == nil {
		d := requests.DefaultCategories()
		return prowlarrJSON{Name: "Prowlarr", Enabled: true, Categories: categoriesJSON{d.Book, d.Manga, d.Comic}}
	}
	return prowlarrJSON{Configured: true, Name: c.Name, BaseURL: c.BaseURL, HasAPIKey: c.APIKey != "", Enabled: c.Enabled,
		Categories: categoriesJSON{nonNil(c.Categories.Book), nonNil(c.Categories.Manga), nonNil(c.Categories.Comic)}}
}

type prowlarrInput struct {
	Name       string          `json:"name"`
	BaseURL    string          `json:"base_url"`
	APIKey     string          `json:"api_key"` // empty keeps the stored key
	Enabled    *bool           `json:"enabled"`
	Categories *categoriesJSON `json:"categories"`
}

func requestsError(w http.ResponseWriter, err error) {
	var inv *requests.InvalidError
	switch {
	case errors.As(err, &inv):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": inv.Msg, "field": inv.Field})
	case errors.Is(err, requests.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, requests.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	default:
		serverError(w, err)
	}
}

func (a *requestsAPI) getProwlarr(w http.ResponseWriter, r *http.Request) {
	c, err := a.store.Indexer(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, prowlarrView(c))
}

func (a *requestsAPI) putProwlarr(w http.ResponseWriter, r *http.Request) {
	var in prowlarrInput
	if !decode(w, r, &in) {
		return
	}
	cur, err := a.store.Indexer(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if cur != nil && strings.TrimSpace(in.APIKey) == "" && !sameOriginInput(cur.BaseURL, in.BaseURL) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": errSecretOrigin("API key"), "field": "api_key"})
		return
	}
	n := requests.IndexerInput{Name: in.Name, BaseURL: in.BaseURL, APIKey: in.APIKey, Enabled: true, Categories: requests.DefaultCategories()}
	if cur != nil {
		n.Enabled, n.Categories = cur.Enabled, cur.Categories
	}
	if in.Enabled != nil {
		n.Enabled = *in.Enabled
	}
	if in.Categories != nil {
		n.Categories = requests.Categories{Book: in.Categories.Book, Manga: in.Categories.Manga, Comic: in.Categories.Comic}
	}
	c, err := a.store.SaveIndexer(r.Context(), n)
	if err != nil {
		requestsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, prowlarrView(c))
}

func (a *requestsAPI) deleteProwlarr(w http.ResponseWriter, r *http.Request) {
	if err := a.store.DeleteIndexer(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// testResult is the answer of a connection test. A failed test is a normal answer (HTTP 200 with
// ok false): the request itself worked.
type testResult struct {
	OK      bool   `json:"ok"`
	Version string `json:"version,omitempty"`
	Code    string `json:"code,omitempty"`  // see requests.ErrorCode
	Error   string `json:"error,omitempty"` // in English, for the details
}

func runTest(ctx context.Context, f func(context.Context) (string, error)) testResult {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	v, err := f(ctx)
	if err != nil {
		return testResult{Code: string(requests.CodeOf(err)), Error: err.Error()}
	}
	return testResult{OK: true, Version: v}
}

// errSecretOrigin is the answer when a stored secret would be sent to another server.
func errSecretOrigin(what string) string {
	return "the address changed to another server: enter the " + what + " again"
}

// sameOriginInput compares the stored address with one from a request; an invalid new address
// counts as different (validation reports it anyway).
func sameOriginInput(stored, in string) bool {
	u, err := requests.ValidateURL(in)
	return err == nil && requests.SameOrigin(stored, u)
}

func (a *requestsAPI) testProwlarr(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BaseURL string `json:"base_url"`
		APIKey  string `json:"api_key"` // empty: the stored key
	}
	if !decode(w, r, &in) {
		return
	}
	u, err := requests.ValidateURL(in.BaseURL)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error(), "field": "base_url"})
		return
	}
	key := in.APIKey
	if key == "" {
		cur, err := a.store.Indexer(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		if cur != nil {
			if !requests.SameOrigin(cur.BaseURL, u) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": errSecretOrigin("API key"), "field": "api_key"})
				return
			}
			key = cur.APIKey
		}
	}
	if key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the API key is required", "field": "api_key"})
		return
	}
	p := &requests.Prowlarr{BaseURL: u, APIKey: key}
	writeJSON(w, http.StatusOK, runTest(r.Context(), p.Test))
}

type categoryJSON struct {
	ID       int            `json:"id"`
	Name     string         `json:"name"`
	Children []categoryJSON `json:"children"`
}

func categoryView(cs []requests.Category) []categoryJSON {
	out := make([]categoryJSON, len(cs))
	for i, c := range cs {
		out[i] = categoryJSON{ID: c.ID, Name: c.Name, Children: categoryView(c.Children)}
	}
	return out
}

// prowlarrCategories lists the categories to pick from: Prowlarr's tree for the given address and
// key (empty: the stored ones) or, if Prowlarr cannot be asked, the standard Newznab list
// (source "default"). Always HTTP 200: the picker works either way.
func (a *requestsAPI) prowlarrCategories(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BaseURL string `json:"base_url"`
		APIKey  string `json:"api_key"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	cur, err := a.store.Indexer(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	base, key := in.BaseURL, in.APIKey
	if cur != nil {
		if base == "" {
			base = cur.BaseURL
		}
		// The stored key goes only to the stored server.
		if key == "" && requests.SameOrigin(cur.BaseURL, base) {
			key = cur.APIKey
		}
	}
	answer := func(src string, cs []requests.Category, errMsg string) {
		writeJSON(w, http.StatusOK, map[string]any{"source": src, "items": categoryView(cs), "error": errMsg})
	}
	u, err := requests.ValidateURL(base)
	if err != nil || key == "" {
		answer("default", requests.DefaultCategoryTree(), "")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	cs, err := (&requests.Prowlarr{BaseURL: u, APIKey: key}).Categories(ctx)
	if err != nil {
		answer("default", requests.DefaultCategoryTree(), err.Error())
		return
	}
	answer("prowlarr", cs, "")
}

func (a *requestsAPI) getSettings(w http.ResponseWriter, r *http.Request) {
	p, err := a.store.PreferredProtocol(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"preferred_protocol": p})
}

// putSettings sets the preferred protocol: {"preferred_protocol": "usenet" | "torrent" | "none"}.
func (a *requestsAPI) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PreferredProtocol *string `json:"preferred_protocol"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.PreferredProtocol != nil {
		if err := a.store.SetPreferredProtocol(r.Context(), *in.PreferredProtocol); err != nil {
			requestsError(w, err)
			return
		}
	}
	a.getSettings(w, r)
}

type clientJSON struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Protocol   string `json:"protocol"`
	BaseURL    string `json:"base_url"`
	Username   string `json:"username"`
	HasPass    bool   `json:"has_password"`
	HasAPIKey  bool   `json:"has_api_key"`
	Category   string `json:"category"`
	Enabled    bool   `json:"enabled"`
	Priority   int    `json:"priority"`
	RemotePath string `json:"remote_path"`
	LocalPath  string `json:"local_path"`
	// RemoveAfterImport takes a download out of the client once it is in the library.
	RemoveAfterImport bool `json:"remove_after_import"`
}

func clientView(c *requests.ClientRecord) clientJSON {
	return clientJSON{ID: c.ID, Name: c.Name, Kind: string(c.Kind), Protocol: string(c.Protocol), BaseURL: c.BaseURL,
		Username: c.Username, HasPass: c.Password != "", HasAPIKey: c.APIKey != "", Category: c.Category,
		Enabled: c.Enabled, Priority: c.Priority, RemotePath: c.Mapping.Remote, LocalPath: c.Mapping.Local,
		RemoveAfterImport: c.RemoveAfterImport}
}

type clientInput struct {
	ID         int64  `json:"id"` // test only: take stored secrets of this client
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	BaseURL    string `json:"base_url"`
	Username   string `json:"username"`
	Password   string `json:"password"` // empty keeps the stored one
	APIKey     string `json:"api_key"`  // empty keeps the stored one
	Category   string `json:"category"`
	Enabled    *bool  `json:"enabled"`
	Priority   *int   `json:"priority"`
	RemotePath string `json:"remote_path"`
	LocalPath  string `json:"local_path"`
	// RemoveAfterImport: absent keeps the stored value (a new client: on for usenet, off for torrents).
	RemoveAfterImport *bool `json:"remove_after_import"`
}

func (in clientInput) toInput(enabled bool, priority int) requests.ClientInput {
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if in.Priority != nil {
		priority = *in.Priority
	}
	return requests.ClientInput{Name: in.Name, Kind: requests.Kind(in.Kind), BaseURL: in.BaseURL, Username: in.Username,
		Password: in.Password, APIKey: in.APIKey, Category: in.Category, Enabled: enabled, Priority: priority,
		Mapping: requests.PathMapping{Remote: in.RemotePath, Local: in.LocalPath}, RemoveAfterImport: in.RemoveAfterImport}
}

func (a *requestsAPI) listClients(w http.ResponseWriter, r *http.Request) {
	cs, err := a.store.Clients(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]clientJSON, 0, len(cs))
	for _, c := range cs {
		out = append(out, clientView(c))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *requestsAPI) createClient(w http.ResponseWriter, r *http.Request) {
	var in clientInput
	if !decode(w, r, &in) {
		return
	}
	c, err := a.store.CreateClient(r.Context(), in.toInput(true, 0))
	if err != nil {
		requestsError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, clientView(c))
}

func clientID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "not found")
		return 0, false
	}
	return id, true
}

func (a *requestsAPI) updateClient(w http.ResponseWriter, r *http.Request) {
	id, ok := clientID(w, r)
	if !ok {
		return
	}
	var in clientInput
	if !decode(w, r, &in) {
		return
	}
	cur, err := a.store.Client(r.Context(), id)
	if err != nil {
		requestsError(w, err)
		return
	}
	// Secrets of the old kind or address must not carry over to another server.
	if !sameOriginInput(cur.BaseURL, in.BaseURL) {
		if k := requests.Kind(in.Kind); k.Valid() {
			if k.UsesAPIKey() && strings.TrimSpace(in.APIKey) == "" && cur.APIKey != "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": errSecretOrigin("API key"), "field": "api_key"})
				return
			}
			if !k.UsesAPIKey() && in.Password == "" && cur.Password != "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": errSecretOrigin("password"), "field": "password"})
				return
			}
		}
	}
	c, err := a.store.UpdateClient(r.Context(), id, in.toInput(cur.Enabled, cur.Priority))
	if err != nil {
		requestsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, clientView(c))
}

func (a *requestsAPI) deleteClient(w http.ResponseWriter, r *http.Request) {
	id, ok := clientID(w, r)
	if !ok {
		return
	}
	if err := a.store.DeleteClient(r.Context(), id); err != nil {
		requestsError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *requestsAPI) testClientStored(w http.ResponseWriter, r *http.Request) {
	id, ok := clientID(w, r)
	if !ok {
		return
	}
	c, err := a.store.Client(r.Context(), id)
	if err != nil {
		requestsError(w, err)
		return
	}
	a.runClientTest(w, r, c.Config())
}

// testClientDraft tests settings that are not saved yet. An empty secret is taken from the stored
// client given by id, so editing a client does not mean typing its password again.
func (a *requestsAPI) testClientDraft(w http.ResponseWriter, r *http.Request) {
	var in clientInput
	if !decode(w, r, &in) {
		return
	}
	kind := requests.Kind(in.Kind)
	if !kind.Valid() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown kind of download client", "field": "kind"})
		return
	}
	u, err := requests.ValidateURL(in.BaseURL)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error(), "field": "base_url"})
		return
	}
	cfg := requests.ClientConfig{Kind: kind, BaseURL: u, Username: in.Username, Password: in.Password, APIKey: in.APIKey}
	if in.ID != 0 && (cfg.Password == "" || cfg.APIKey == "") {
		cur, err := a.store.Client(r.Context(), in.ID)
		if err != nil {
			requestsError(w, err)
			return
		}
		if requests.SameOrigin(cur.BaseURL, u) {
			if cfg.Password == "" {
				cfg.Password = cur.Password
			}
			if cfg.APIKey == "" {
				cfg.APIKey = cur.APIKey
			}
		} else if (kind.UsesAPIKey() && cfg.APIKey == "" && cur.APIKey != "") ||
			(!kind.UsesAPIKey() && cfg.Password == "" && cur.Password != "") {
			field, what := "password", "password"
			if kind.UsesAPIKey() {
				field, what = "api_key", "API key"
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": errSecretOrigin(what), "field": field})
			return
		}
	}
	if kind.UsesAPIKey() {
		cfg.Username, cfg.Password = "", ""
		if cfg.APIKey == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the API key is required", "field": "api_key"})
			return
		}
	} else {
		cfg.APIKey = ""
		if kind == requests.Deluge {
			cfg.Username = ""
		}
	}
	a.runClientTest(w, r, cfg)
}

func (a *requestsAPI) runClientTest(w http.ResponseWriter, r *http.Request, cfg requests.ClientConfig) {
	cl, err := requests.NewClient(cfg)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, runTest(r.Context(), cl.Test))
}

type importTargetJSON struct {
	Selected  *int64              `json:"selected"`  // chosen by an admin; null: automatic
	Effective *int64              `json:"effective"` // where imports go now; null: nowhere
	Libraries []importLibraryJSON `json:"libraries"` // managed libraries of this kind
}

type importLibraryJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (a *requestsAPI) importTargetsView(ctx context.Context) (map[string]importTargetJSON, error) {
	t, err := a.store.ImportTargets(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]importTargetJSON{}
	for mt, c := range t {
		j := importTargetJSON{Selected: c.Selected, Effective: c.Effective, Libraries: []importLibraryJSON{}}
		for _, l := range c.Options {
			j.Libraries = append(j.Libraries, importLibraryJSON{ID: l.ID, Name: l.Name})
		}
		out[string(mt)] = j
	}
	return out, nil
}

func (a *requestsAPI) getImportTargets(w http.ResponseWriter, r *http.Request) {
	v, err := a.importTargetsView(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// putImportTargets sets the library per media type: {"book": 3, "manga": null}. Types that are left
// out stay as they are; null means automatic.
func (a *requestsAPI) putImportTargets(w http.ResponseWriter, r *http.Request) {
	var in map[string]*int64
	if !decode(w, r, &in) {
		return
	}
	choices := map[metadata.MediaType]*int64{}
	for k, v := range in {
		choices[metadata.MediaType(k)] = v
	}
	if err := a.store.SetImportTargets(r.Context(), choices); err != nil {
		requestsError(w, err)
		return
	}
	a.getImportTargets(w, r)
}
