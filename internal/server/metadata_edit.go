package server

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/logsafe"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Manual correction of metadata: edit, origins, locks, reset, live search and cover. Admins and
// librarians only, for what they may see.

func (a *metadataAPI) editRoutes(lib chi.Router) {
	for _, typ := range []metadata.TargetType{metadata.TargetSeries, metadata.TargetBook} {
		p := "/" + string(typ) + "s/{id}/metadata"
		if typ == metadata.TargetSeries {
			p = "/series/{id}/metadata"
		}
		lib.Get(p, a.getEntry(typ))
		lib.Patch(p, a.patchEntry(typ))
		lib.Post(p+"/reset/{field}", a.resetField(typ))
		lib.Get(p+"/search", a.search(typ))
		lib.Get(p+"/candidate", a.candidate(typ))
		lib.Get(p+"/proposal", a.proposal(typ))
		lib.Post(p+"/apply", a.applyPicks(typ))
		lib.Get(p+"/field-search", a.fieldSearch(typ))
		cover := strings.TrimSuffix(p, "/metadata") + "/cover"
		lib.Put(cover, a.putCover(typ))
		lib.Get(p+"/candidate-cover", a.candidateCover(typ))
		lib.Get(p+"/job", a.targetJob(typ))
	}
	// The series picture: upload (multipart "file"), remove, and make one from the cover of a volume.
	lib.Post("/series/{id}/banner", a.postBanner)
	lib.Delete("/series/{id}/banner", a.deleteBanner)
	lib.Post("/series/{id}/banner/generate", a.generateBanner)
	// Choose the picture from what the providers offer: list offers, show one, take one.
	lib.Get("/series/{id}/banner/candidates", a.bannerCandidates)
	lib.Get("/series/{id}/banner/candidate-image", a.bannerCandidateImage)
	lib.Post("/series/{id}/banner/choose", a.chooseBanner)
}

// bannerCandidateJSON is a picture a provider offers, with the address to show it from.
type bannerCandidateJSON struct {
	metadata.BannerOffer
	// URL shows the picture through this server (the page only loads images from its own origin).
	URL string `json:"url"`
}

// bannerCandidates lists the pictures the providers offer for the series; q (default: the series title) searches by text.
func (a *metadataAPI) bannerCandidates(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeTarget(w, r, metadata.Target{Type: metadata.TargetSeries, ID: id}) {
		return
	}
	offers, err := a.svc.BannerOffers(r.Context(), id, r.URL.Query().Get("q"))
	if err != nil {
		metadataError(w, err)
		return
	}
	out := make([]bannerCandidateJSON, len(offers))
	for i, o := range offers {
		out[i] = bannerCandidateJSON{BannerOffer: o, URL: fmt.Sprintf("/api/v1/series/%d/banner/candidate-image?provider=%s&token=%s",
			id, url.QueryEscape(o.Provider), url.QueryEscape(o.Token))}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// bannerCandidateImage shows an offered picture; only pictures a provider offered in a recent search can be asked for.
func (a *metadataAPI) bannerCandidateImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeTarget(w, r, metadata.Target{Type: metadata.TargetSeries, ID: id}) {
		return
	}
	q := r.URL.Query()
	data, err := a.svc.BannerOfferImage(r.Context(), id, q.Get("provider"), q.Get("token"))
	if err != nil {
		metadataError(w, err)
		return
	}
	writeCoverImage(w, r, data)
}

// chooseBanner makes an offered picture the series picture: {"provider": "anilist", "token": "..."}.
func (a *metadataAPI) chooseBanner(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider string `json:"provider"`
		Token    string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	a.bannerAction(w, r, func(id int64) error { return a.svc.ChooseBanner(r.Context(), id, in.Provider, in.Token) })
}

// bannerAction runs a change of the series picture and answers with the entry of the editor.
func (a *metadataAPI) bannerAction(w http.ResponseWriter, r *http.Request, fn func(id int64) error) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	t := metadata.Target{Type: metadata.TargetSeries, ID: id}
	if !a.canSeeTarget(w, r, t) {
		return
	}
	if err := fn(id); err != nil {
		metadataError(w, err)
		return
	}
	e, err := a.entryView(r, t)
	if err != nil {
		metadataError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

// postBanner takes the picture as multipart field "file" (or the raw body with an image content type).
func (a *metadataAPI) postBanner(w http.ResponseWriter, r *http.Request) {
	a.bannerAction(w, r, func(id int64) error {
		mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		data, err := readUpload(w, r, mt)
		if err != nil {
			var inv *metadata.InvalidError
			if errors.As(err, &inv) {
				inv.Field = "banner"
			}
			return err
		}
		return a.svc.SetBannerImage(r.Context(), id, data)
	})
}

func (a *metadataAPI) deleteBanner(w http.ResponseWriter, r *http.Request) {
	a.bannerAction(w, r, func(id int64) error { return a.svc.RemoveBanner(r.Context(), id) })
}

// generateBanner makes the picture from a volume's cover: {"book_id": 12}, or without a body the first volume.
func (a *metadataAPI) generateBanner(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BookID int64 `json:"book_id"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	a.bannerAction(w, r, func(id int64) error {
		if in.BookID != 0 {
			var n int
			if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM books WHERE id = ? AND series_id = ?`, in.BookID, id).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return &metadata.InvalidError{Msg: "the volume is not part of the series", Field: "banner"}
			}
		}
		return a.svc.GenerateBanner(r.Context(), id, in.BookID)
	})
}

// entryJSON is a series or book with the origin and lock of each value.
type entryJSON struct {
	TargetType string            `json:"target_type"`
	ID         int64             `json:"id"`
	LibraryID  int64             `json:"library_id"`
	Values     map[string]any    `json:"values"`
	Origins    map[string]string `json:"origins"` // "file", "nfo", "manual" or a provider ID; only fields with a value
	Locked     []string          `json:"locked"`
	CoverURL   string            `json:"cover_url"`
	Roles      []string          `json:"roles"`
	// SeriesTitle is the title of the series a book belongs to (books only).
	SeriesTitle string           `json:"series_title,omitempty"`
	Fields      []metadata.Field `json:"fields"` // fields that apply to this kind of entry
	// SearchProviders can be asked for candidates (enabled, right media type and capability).
	SearchProviders []metadata.ProviderRef `json:"search_providers"`
	// Banner is the series picture (series only): source, version and the volumes a picture can be made from.
	Banner *bannerJSON `json:"banner,omitempty"`
	// Matches are the providers this entry is matched with (status auto or confirmed), newest first.
	Matches []matchJSON `json:"matches"`
}

// matchJSON is one provider match of an entry.
type matchJSON struct {
	Provider  string  `json:"provider"`
	Status    string  `json:"status"`
	MatchedAt *string `json:"matched_at"` // RFC 3339, UTC
}

// bannerJSON describes the series picture in the editor.
type bannerJSON struct {
	library.BannerInfo
	// Volumes are the volumes of the series with a cover, in order.
	Volumes []bannerVolume `json:"volumes"`
}

type bannerVolume struct {
	ID     int64    `json:"id"`
	Number *float64 `json:"number"`
	Title  string   `json:"title"`
}

func people(ps []metadata.Person) []metadata.Person {
	if ps == nil {
		return []metadata.Person{}
	}
	return ps
}

func strs(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func (a *metadataAPI) entryView(r *http.Request, t metadata.Target) (*entryJSON, error) {
	v, err := a.svc.View(r.Context(), t)
	if err != nil {
		return nil, err
	}
	f := v.Values
	e := &entryJSON{TargetType: string(t.Type), ID: t.ID, LibraryID: v.LibraryID, Origins: map[string]string{},
		Locked: []string{}, Roles: metadata.Roles(), Fields: metadata.EditableFields(t.Type)}
	if t.Type == metadata.TargetSeries {
		e.CoverURL = fmt.Sprintf("/api/v1/series/%d/cover", t.ID)
		e.Values = map[string]any{
			"title": f.Title, "sort_title": f.SortTitle, "original_title": f.OriginalTitle, "alt_titles": strs(f.AltTitles),
			"summary": f.Summary, "publisher": f.Publisher, "year": f.Year, "language": f.Language, "status": f.Status,
			"total_volumes": f.TotalVolumes, "age_rating": f.AgeRating, "reading_direction": v.ReadingDirection,
			"genres": strs(f.Genres), "tags": strs(f.Tags), "authors": people(f.Authors),
		}
	} else {
		var version int64
		if err := a.db.QueryRowContext(r.Context(), `SELECT `+unixUpdated+` FROM books b WHERE b.id = ?`, t.ID).Scan(&version); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		e.CoverURL = bookCoverURL(t.ID, version)
		e.Values = map[string]any{
			"title": f.Title, "summary": f.Summary, "publisher": f.Publisher, "release_date": f.ReleaseDate,
			"year": f.Year, "language": f.Language, "age_rating": f.AgeRating, "authors": people(f.Authors),
			"isbn": f.ISBN, "number": f.Number,
		}
	}
	e.SeriesTitle = v.SeriesTitle
	e.Values["cover"] = f.Cover != ""
	for field, o := range v.Origins {
		e.Origins[string(field)] = o
	}
	for field, on := range v.Locked {
		if on {
			e.Locked = append(e.Locked, string(field))
		}
	}
	sortStrings(e.Locked)
	if e.SearchProviders, err = a.svc.SearchProviders(r.Context(), t); err != nil {
		return nil, err
	}
	if e.Matches, err = a.matchesView(r, t); err != nil {
		return nil, err
	}
	if t.Type == metadata.TargetSeries {
		if e.Banner, err = a.bannerView(r, t.ID); err != nil {
			return nil, err
		}
	}
	return e, nil
}

func (a *metadataAPI) matchesView(r *http.Request, t metadata.Target) ([]matchJSON, error) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT provider, status, matched_at FROM metadata_matches
		WHERE target_type = ? AND target_id = ? AND status IN ('auto', 'confirmed')
		ORDER BY matched_at IS NULL, matched_at DESC, provider`, string(t.Type), t.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []matchJSON{}
	for rows.Next() {
		var m matchJSON
		var at sql.NullString
		if err := rows.Scan(&m.Provider, &m.Status, &at); err != nil {
			return nil, err
		}
		if at.Valid && at.String != "" {
			s := at.String
			if ts, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
				s = ts.UTC().Format(time.RFC3339)
			}
			m.MatchedAt = &s
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (a *metadataAPI) bannerView(r *http.Request, id int64) (*bannerJSON, error) {
	info, err := a.svc.BannerInfo(r.Context(), id)
	if err != nil {
		return nil, err
	}
	b := &bannerJSON{BannerInfo: info, Volumes: []bannerVolume{}}
	if !info.CanGenerate {
		return b, nil
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT id, number, title FROM books WHERE series_id = ? AND has_cover = 1
		ORDER BY number IS NULL, number, id LIMIT 1000`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v bannerVolume
		if err := rows.Scan(&v.ID, &v.Number, &v.Title); err != nil {
			return nil, err
		}
		b.Volumes = append(b.Volumes, v)
	}
	return b, rows.Err()
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func (a *metadataAPI) getEntry(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		e, err := a.entryView(r, t)
		if err != nil {
			metadataError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, e)
	}
}

func (a *metadataAPI) patchEntry(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		var p metadata.Patch
		if !decode(w, r, &p) {
			return
		}
		if err := a.svc.Edit(r.Context(), t, p); err != nil {
			metadataError(w, err)
			return
		}
		e, err := a.entryView(r, t)
		if err != nil {
			metadataError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, e)
	}
}

func (a *metadataAPI) resetField(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		if err := a.svc.Reset(r.Context(), t, metadata.Field(chi.URLParam(r, "field"))); err != nil {
			metadataError(w, err)
			return
		}
		e, err := a.entryView(r, t)
		if err != nil {
			metadataError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, e)
	}
}

func (a *metadataAPI) search(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		q := r.URL.Query()
		// lang is the language of the UI: the fallback for an entry that has no language of its own.
		ctx := metadata.WithLanguage(r.Context(), q.Get("lang"))
		found, err := a.svc.Search(ctx, t, q.Get("provider"), q.Get("q"))
		if err != nil {
			var se *metadata.SearchError
			if errors.As(err, &se) {
				slog.Warn("metadata: manual search failed", "provider", logsafe.String(se.Provider), "err", logsafe.String(se.Err.Error()))
			}
			metadataError(w, err)
			return
		}
		lang, _ := a.svc.SearchLanguage(ctx, t)
		writeJSON(w, http.StatusOK, map[string]any{"provider": q.Get("provider"), "language": lang, "items": a.withCoverProxy(t, found)})
	}
}

// candidate returns the full record of a search candidate (provider and id in the query): the full
// summary instead of the excerpt of the search list, and what else the provider knows.
func (a *metadataAPI) candidate(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		q := r.URL.Query()
		c, err := a.svc.CandidateDetails(metadata.WithLanguage(r.Context(), q.Get("lang")), t, q.Get("provider"), q.Get("id"))
		if err != nil {
			metadataError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=300")
		writeJSON(w, http.StatusOK, a.withCoverProxy(t, []metadata.Candidate{*c})[0])
	}
}

// proposalJSON is what a provider record offers for an entry, in the shapes of the entry's own values.
type proposalJSON struct {
	Provider     string         `json:"provider"`
	ProviderName string         `json:"provider_name"`
	ExternalID   string         `json:"external_id"`
	Values       map[string]any `json:"values"`
	SummaryKind  string         `json:"summary_kind"`
	CoverURL     string         `json:"cover_url"`
}

// proposal returns the values a provider record offers (provider and id in the query), for the compare
// sheet: the same keys and shapes as the values of the entry, only for fields with a value.
func (a *metadataAPI) proposal(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		q := r.URL.Query()
		p, err := a.svc.Proposal(metadata.WithLanguage(r.Context(), q.Get("lang")), t, q.Get("provider"), q.Get("id"))
		if err != nil {
			metadataError(w, err)
			return
		}
		out := proposalJSON{Provider: p.Provider, ProviderName: p.ProviderName, ExternalID: p.ExternalID,
			Values: map[string]any{}, SummaryKind: p.SummaryKind(), CoverURL: p.Fields.Cover}
		for _, f := range metadata.Pickable(typ) {
			if f == metadata.FieldCover {
				if p.Fields.Cover != "" {
					out.Values["cover"] = true
				}
			} else if v := metadata.FieldValue(&p.Fields, f); v != nil {
				out.Values[string(f)] = v
			}
		}
		w.Header().Set("Cache-Control", "private, max-age=300")
		writeJSON(w, http.StatusOK, out)
	}
}

// applyPicks takes fields from a provider record and keeps others, see metadata.Service.Apply; the
// answer is the entry like GET.
func (a *metadataAPI) applyPicks(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		var in metadata.ApplyRequest
		if !decode(w, r, &in) {
			return
		}
		if err := a.svc.Apply(metadata.WithLanguage(r.Context(), r.URL.Query().Get("lang")), t, in); err != nil {
			metadataError(w, err)
			return
		}
		e, err := a.entryView(r, t)
		if err != nil {
			metadataError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, e)
	}
}

// fieldSearch asks the providers for one field of the entry and groups equal values.
func (a *metadataAPI) fieldSearch(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		q := r.URL.Query()
		res, err := a.svc.SearchField(metadata.WithLanguage(r.Context(), q.Get("lang")), t, metadata.Field(q.Get("field")), q.Get("q"), q.Get("provider"))
		if err != nil {
			metadataError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, res)
	}
}

// putCover takes an image (multipart field "file", or the raw body with an image content type) or
// {"provider": "...", "url": "..."} naming the cover of a candidate.
func (a *metadataAPI) putCover(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		var err error
		switch mt {
		case "application/json":
			var in struct {
				Provider string `json:"provider"`
				URL      string `json:"url"`
				Sig      string `json:"sig"`
			}
			if !decode(w, r, &in) {
				return
			}
			if !a.coverSigValid(in.Sig, t, in.Provider, in.URL) {
				writeError(w, http.StatusForbidden, "invalid cover signature")
				return
			}
			err = a.svc.SetCoverURL(r.Context(), t, in.Provider, in.URL)
		default:
			var data []byte
			data, err = readUpload(w, r, mt)
			if err == nil {
				err = a.svc.SetCoverImage(r.Context(), t, data)
			}
		}
		if err != nil {
			metadataError(w, err)
			return
		}
		e, err := a.entryView(r, t)
		if err != nil {
			metadataError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, e)
	}
}

func readUpload(w http.ResponseWriter, r *http.Request, mt string) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, metadata.MaxCoverBytes+(1<<20))
	var src io.Reader = r.Body
	if mt == "multipart/form-data" {
		mr, err := r.MultipartReader()
		if err != nil {
			return nil, &metadata.InvalidError{Msg: "invalid upload", Field: "cover"}
		}
		src = nil
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			if part.FormName() == "file" {
				src = part
				break
			}
		}
		if src == nil {
			return nil, &metadata.InvalidError{Msg: `the upload needs a "file" part`, Field: "cover"}
		}
	}
	data, err := io.ReadAll(io.LimitReader(src, metadata.MaxCoverBytes+1))
	if err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			return nil, &metadata.InvalidError{Msg: "the image is too large", Field: "cover"}
		}
		return nil, &metadata.InvalidError{Msg: "invalid upload", Field: "cover"}
	}
	return data, nil
}

// writeInvalid answers 400 with the name of the wrong input, so the form can show the message there.
func writeInvalid(w http.ResponseWriter, inv *metadata.InvalidError) {
	body := map[string]string{"error": inv.Msg}
	if inv.Field != "" {
		body["field"] = inv.Field
	}
	b, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	w.Write(b)
}

// candidateJSON is a candidate with the address its cover can be shown from: the page's CSP only
// allows images from our own origin, and the browser should not contact the providers itself.
type candidateJSON struct {
	metadata.Candidate
	CoverProxy string `json:"cover_proxy,omitempty"`
	// CoverSig proves that cover_url was handed out by us for this target; PUT .../cover needs it.
	CoverSig string `json:"cover_sig,omitempty"`
}

const candidateCoverSigContext = "candidate-cover"

// coverSig binds a candidate's cover address to the entry it was offered for. The server only fetches
// addresses carrying this signature, so neither candidate-cover nor PUT cover is an open image fetcher.
func (a *metadataAPI) coverSig(t metadata.Target, c metadata.Candidate) string {
	return a.box.Sign(candidateCoverSigContext, string(t.Type), strconv.FormatInt(t.ID, 10), c.Provider, c.CoverURL)
}

func (a *metadataAPI) coverSigValid(sig string, t metadata.Target, provider, rawURL string) bool {
	return a.box.Verify(sig, candidateCoverSigContext, string(t.Type), strconv.FormatInt(t.ID, 10), provider, rawURL)
}

func (a *metadataAPI) coverProxy(t metadata.Target, c metadata.Candidate) string {
	if c.CoverURL == "" {
		return ""
	}
	kind := "series"
	if t.Type == metadata.TargetBook {
		kind = "books"
	}
	return fmt.Sprintf("/api/v1/%s/%d/metadata/candidate-cover?provider=%s&url=%s&sig=%s", kind, t.ID,
		url.QueryEscape(c.Provider), url.QueryEscape(c.CoverURL), url.QueryEscape(a.coverSig(t, c)))
}

func (a *metadataAPI) withCoverProxy(t metadata.Target, cs []metadata.Candidate) []candidateJSON {
	out := make([]candidateJSON, len(cs))
	for i, c := range cs {
		out[i] = candidateJSON{Candidate: c, CoverProxy: a.coverProxy(t, c)}
		if c.CoverURL != "" {
			out[i].CoverSig = a.coverSig(t, c)
		}
	}
	return out
}

// targetJob reports the state of the lookup job of one entry, so the edit sheet can show the
// progress of a chosen match.
func (a *metadataAPI) targetJob(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		j, err := a.svc.Queue.TargetJob(r.Context(), t)
		if err != nil {
			serverError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, j)
	}
}

// candidateCover shows the cover of a candidate with the image fetcher (cached, not throttled by the provider's page rate limit).
func (a *metadataAPI) candidateCover(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		q := r.URL.Query()
		if !a.coverSigValid(q.Get("sig"), t, q.Get("provider"), q.Get("url")) {
			writeError(w, http.StatusForbidden, "invalid cover signature")
			return
		}
		data, err := a.svc.FetchImage(r.Context(), t, q.Get("provider"), q.Get("url"))
		if err != nil {
			metadataError(w, err)
			return
		}
		writeCoverImage(w, r, data)
	}
}

// writeCoverImage sends a candidate cover with a day of private caching and an ETag, so a reopened
// dialog revalidates with a 304 at most.
func writeCoverImage(w http.ResponseWriter, r *http.Request, data []byte) {
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:12]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", metadata.ImageType(data))
	w.Write(data)
}
