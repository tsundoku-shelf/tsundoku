package dictionary

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/logsafe"
)

// State of a language's dictionary.
const (
	StateNotInstalled = "not_installed"
	StateInstalling   = "installing"
	StateInstalled    = "installed"
	StateFailed       = "failed"
)

// Status is what the settings page shows for one language.
type Status struct {
	Lang        string     `json:"lang"`
	Name        string     `json:"name"`
	State       string     `json:"state"`
	BytesRead   int64      `json:"bytes_read,omitempty"`
	BytesTotal  int64      `json:"bytes_total,omitempty"` // 0 if the server did not say
	Entries     int64      `json:"entries"`
	Forms       int64      `json:"forms"`
	SizeBytes   int64      `json:"size_bytes,omitempty"`
	Source      string     `json:"source"`
	InstalledAt *time.Time `json:"installed_at,omitempty"`
	Error       string     `json:"error,omitempty"`
	License     string     `json:"license"`
	// Step is what an installation is doing: "dictionary", "frequencies" (download of the word
	// frequency list) or "hints" (building them).
	Step string `json:"step,omitempty"`
	// Hints is true if the installed dictionary can serve word hints; false for one installed before
	// they existed (reinstall it).
	Hints bool `json:"hints"`
	// HintsOutdated is true if the hints were built by an older version; they work, but a reinstall
	// makes them better (see hintsVersion).
	HintsOutdated bool `json:"hints_outdated,omitempty"`
	// Translations is true if the installed dictionary can translate words of the other language
	// (reinstall one installed before that existed).
	Translations bool `json:"translations"`
	// FreqSource is where the frequency list comes from.
	FreqSource string `json:"freq_source,omitempty"`
}

// persisted is what is kept in <lang>.json next to the dictionary file.
type persisted struct {
	State       string     `json:"state"`
	Source      string     `json:"source"`
	Entries     int64      `json:"entries"`
	Forms       int64      `json:"forms"`
	InstalledAt *time.Time `json:"installed_at,omitempty"`
	Error       string     `json:"error,omitempty"`
}

type job struct {
	cancel  context.CancelFunc
	source  string
	read    atomic.Int64
	total   atomic.Int64
	entries atomic.Int64
	forms   atomic.Int64
	step    atomic.Value // string
	prev    persisted    // what was recorded before, restored if a reinstall fails
}

// Service installs, serves and removes the dictionaries in <data dir>/dictionaries.
type Service struct {
	dir    string
	urls   map[string]string
	freq   map[string]string
	client *http.Client
	ctx    context.Context
	now    func() time.Time

	mu     sync.Mutex
	jobs   map[string]*job
	stores map[string]*Store
	wg     sync.WaitGroup
}

// New returns a service. urls overrides the source of languages by code; ctx stops running installs.
func New(ctx context.Context, dataDir string, urls map[string]string) *Service {
	return &Service{
		dir: filepath.Join(dataDir, "dictionaries"), urls: urls, ctx: ctx, now: time.Now,
		client: &http.Client{}, jobs: map[string]*job{}, stores: map[string]*Store{},
	}
}

// SetFrequencyURLs overrides the source of the word frequency lists by language code. Call it before
// the first installation.
func (s *Service) SetFrequencyURLs(urls map[string]string) { s.freq = urls }

// FrequencySource is the URL the word frequency list of a language is downloaded from.
func (s *Service) FrequencySource(lang string) string {
	if u := strings.TrimSpace(s.freq[lang]); u != "" {
		return u
	}
	for _, l := range Languages {
		if l.Code == lang {
			return l.Freq
		}
	}
	return ""
}

// Wait blocks until running installs have stopped (after the context is cancelled).
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) dbPath(lang string) string   { return s.langFile(lang, ".db") }
func (s *Service) metaPath(lang string) string { return s.langFile(lang, ".json") }

// langFile names a file of a language inside the data directory. Language codes are plain names;
// anything with a path separator or ".." never leaves the directory (callers check Supported first,
// this is the second line of defence).
func (s *Service) langFile(lang, ext string) string {
	if lang == "" || strings.ContainsAny(lang, `/\`) || strings.Contains(lang, "..") {
		return filepath.Join(s.dir, "invalid-language"+ext)
	}
	p := filepath.Join(s.dir, lang+ext)
	if !strings.HasPrefix(filepath.Clean(p), filepath.Clean(s.dir)+string(os.PathSeparator)) {
		return filepath.Join(s.dir, "invalid-language"+ext)
	}
	return p
}

// Source is the URL a language is installed from.
func (s *Service) Source(lang string) string {
	if u := strings.TrimSpace(s.urls[lang]); u != "" {
		return u
	}
	for _, l := range Languages {
		if l.Code == lang {
			return l.URL
		}
	}
	return ""
}

func (s *Service) readMeta(lang string) persisted {
	var p persisted
	if b, err := os.ReadFile(s.metaPath(lang)); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return p
}

func (s *Service) writeMeta(lang string, p persisted) {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return
	}
	b, _ := json.Marshal(p)
	tmp := s.metaPath(lang) + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, s.metaPath(lang))
	}
}

// Status describes one language.
func (s *Service) Status(lang string) (Status, error) {
	var name string
	for _, l := range Languages {
		if l.Code == lang {
			name = l.Name
		}
	}
	if name == "" {
		return Status{}, ErrUnsupported
	}
	st := Status{Lang: lang, Name: name, State: StateNotInstalled, Source: s.Source(lang), License: licenseName, FreqSource: s.FrequencySource(lang)}
	s.mu.Lock()
	j := s.jobs[lang]
	s.mu.Unlock()
	if j != nil {
		st.State = StateInstalling
		st.Source = j.source
		st.BytesRead, st.BytesTotal = j.read.Load(), j.total.Load()
		st.Entries, st.Forms = j.entries.Load(), j.forms.Load()
		st.Step, _ = j.step.Load().(string)
		return st, nil
	}
	p := s.readMeta(lang)
	fi, err := os.Stat(s.dbPath(lang))
	switch {
	case err == nil && p.State != StateFailed:
		st.State = StateInstalled
		st.SizeBytes = fi.Size()
		st.Hints = s.hasHints(lang)
		if store, err := s.store(lang); err == nil {
			st.HintsOutdated = store.HintsOutdated()
		}
		st.Translations = s.hasTranslations(lang)
		st.Entries, st.Forms, st.InstalledAt = p.Entries, p.Forms, p.InstalledAt
		if p.Source != "" {
			st.Source = p.Source
		}
	case p.State == StateFailed:
		st.State, st.Error = StateFailed, p.Error
	case p.State == StateInstalling: // the server stopped during an installation
		st.State, st.Error = StateFailed, "interrupted"
	}
	return st, nil
}

// List describes all languages.
func (s *Service) List() []Status {
	out := make([]Status, 0, len(Languages))
	for _, l := range Languages {
		st, _ := s.Status(l.Code)
		out = append(out, st)
	}
	return out
}

// Install starts the installation in the background. Only one runs per language.
func (s *Service) Install(lang string) error {
	if !Supported(lang) {
		return ErrUnsupported
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jobs[lang] != nil {
		return ErrBusy
	}
	ctx, cancel := context.WithCancel(s.ctx)
	j := &job{cancel: cancel, source: s.Source(lang), prev: s.readMeta(lang)}
	s.jobs[lang] = j
	s.writeMeta(lang, persisted{State: StateInstalling, Source: j.source})
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		err := s.run(ctx, lang, j)
		s.mu.Lock()
		delete(s.jobs, lang)
		s.mu.Unlock()
		_ = err
	}()
	return nil
}

// hasHints reports whether the installed dictionary has the tables for word hints.
func (s *Service) hasHints(lang string) bool {
	st, err := s.store(lang)
	return err == nil && st.HasHints()
}

func (s *Service) hasTranslations(lang string) bool {
	st, err := s.store(lang)
	return err == nil && st.HasTranslations()
}

func (s *Service) run(ctx context.Context, lang string, j *job) error {
	st, err := s.install(ctx, lang, j)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, context.Canceled) {
			msg = "cancelled"
			if s.ctx.Err() != nil {
				msg = "interrupted"
			}
		}
		slog.Warn("dictionary install failed", "lang", logsafe.String(lang), "err", logsafe.String(err.Error()))
		if _, serr := os.Stat(s.dbPath(lang)); serr == nil && j.prev.State == StateInstalled {
			s.writeMeta(lang, j.prev) // the old dictionary is still there and works
		} else {
			s.writeMeta(lang, persisted{State: StateFailed, Source: j.source, Error: msg})
		}
		return err
	}
	now := s.now().UTC()
	s.dropStore(lang)
	s.writeMeta(lang, persisted{State: StateInstalled, Source: j.source, Entries: st.Entries, Forms: st.Forms, InstalledAt: &now})
	slog.Info("dictionary installed", "lang", logsafe.String(lang), "entries", st.Entries, "forms", st.Forms)
	return nil
}

type countingReader struct {
	r io.Reader
	n *atomic.Int64
}

func (c countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// open starts reading a source (http(s) URL or file:// path); j.read and j.total follow the download.
func (s *Service) open(ctx context.Context, source string, j *job) (io.ReadCloser, error) {
	j.read.Store(0)
	j.total.Store(0)
	if path, ok := strings.CutPrefix(source, "file://"); ok {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		if fi, err := f.Stat(); err == nil {
			j.total.Store(fi.Size())
		}
		return f, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Tsundoku dictionary installer")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("download failed: %s", resp.Status)
	}
	if resp.ContentLength > 0 {
		j.total.Store(resp.ContentLength)
	}
	return resp.Body, nil
}

func (s *Service) install(ctx context.Context, lang string, j *job) (Stats, error) {
	j.step.Store("dictionary")
	body, err := s.open(ctx, j.source, j)
	if err != nil {
		return Stats{}, err
	}
	defer body.Close()
	return importDump(ctx, countingReader{body, &j.read}, lang, s.dbPath(lang), j.source, func(p Progress) {
		j.entries.Store(p.Entries)
		j.forms.Store(p.Forms)
	}, func(db *sql.DB) error {
		// Second step: the word frequency list, then the hints made from it.
		j.step.Store("frequencies")
		fsrc := s.FrequencySource(lang)
		fb, err := s.open(ctx, fsrc, j)
		if err != nil {
			return fmt.Errorf("frequency list: %w", err)
		}
		defer fb.Close()
		zipf := map[string]float32{}
		if err := ReadCBPack(countingReader{fb, &j.read}, func(w string, z float64) {
			if n := Normalize(w); n != "" && !strings.ContainsAny(n, " \t") {
				if old, ok := zipf[n]; !ok || float32(z) > old {
					zipf[n] = float32(z)
				}
			}
		}); err != nil {
			return err
		}
		if len(zipf) == 0 {
			return errors.New("frequency list: no words")
		}
		j.step.Store("hints")
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := buildFreq(ctx, tx, zipf); err != nil {
			return err
		}
		if _, err := buildHints(ctx, tx, lang, zipf); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('freq_source', ?)`, fsrc); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// Cancel stops a running installation.
func (s *Service) Cancel(lang string) error {
	if !Supported(lang) {
		return ErrUnsupported
	}
	s.mu.Lock()
	j := s.jobs[lang]
	s.mu.Unlock()
	if j == nil {
		return ErrNotRunning
	}
	j.cancel()
	return nil
}

// Delete removes an installed dictionary (and a recorded failure).
func (s *Service) Delete(lang string) error {
	if !Supported(lang) {
		return ErrUnsupported
	}
	s.mu.Lock()
	busy := s.jobs[lang] != nil
	s.mu.Unlock()
	if busy {
		return ErrBusy
	}
	s.dropStore(lang)
	for _, p := range []string{s.dbPath(lang), s.metaPath(lang)} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *Service) dropStore(lang string) {
	s.mu.Lock()
	st := s.stores[lang]
	delete(s.stores, lang)
	s.mu.Unlock()
	if st != nil {
		st.Close()
	}
}

// Close closes the open dictionary files.
func (s *Service) Close() {
	s.mu.Lock()
	stores := s.stores
	s.stores = map[string]*Store{}
	s.mu.Unlock()
	for _, st := range stores {
		st.Close()
	}
}

func (s *Service) store(lang string) (*Store, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.stores[lang]; st != nil {
		return st, nil
	}
	if _, err := os.Stat(s.dbPath(lang)); err != nil {
		return nil, ErrNotInstalled
	}
	st, err := OpenStore(lang, s.dbPath(lang))
	if err != nil {
		return nil, err
	}
	s.stores[lang] = st
	return st, nil
}

// Lookup finds a word in the dictionary of a language.
func (s *Service) Lookup(ctx context.Context, lang, word, sentence string) (*Result, error) {
	return s.LookupAt(ctx, lang, word, sentence, -1)
}

// LookupAt is Lookup with the position of the word in its sentence in characters (-1 if unknown).
func (s *Service) LookupAt(ctx context.Context, lang, word, sentence string, offset int) (*Result, error) {
	if !Supported(lang) {
		return nil, ErrUnsupported
	}
	st, err := s.store(lang)
	if err != nil {
		return nil, err
	}
	return st.LookupAt(ctx, word, sentence, offset)
}

// Hints returns short explanations for the rare words among words (see Store.Hints). ErrNoHints means
// the dictionary has to be reinstalled to get them.
func (s *Service) Hints(ctx context.Context, lang string, words []string, level int) (map[string]string, error) {
	if !Supported(lang) {
		return nil, ErrUnsupported
	}
	st, err := s.store(lang)
	if err != nil {
		return nil, err
	}
	return st.Hints(ctx, words, level)
}

// HintsInContext returns the hints for the tokens of sentences (see Store.HintsInContext).
func (s *Service) HintsInContext(ctx context.Context, lang string, sentences [][]string, level int) ([]PositionedHint, error) {
	if !Supported(lang) {
		return nil, ErrUnsupported
	}
	st, err := s.store(lang)
	if err != nil {
		return nil, err
	}
	return st.HintsInContext(ctx, sentences, level)
}

// LookupTarget is Lookup plus the translation of the word into the language target (the book's
// language is lang). Only the dictionary of the target is needed for the translation: if the one of
// lang is not installed the result is not found, but may have translations. An empty target is a
// plain Lookup. ErrTargetNotInstalled and ErrNoTranslations say what is missing.
func (s *Service) LookupTarget(ctx context.Context, lang, target, word, sentence string) (*Result, error) {
	return s.LookupTargetAt(ctx, lang, target, word, sentence, -1)
}

// LookupTargetAt is LookupTarget with the position of the word in its sentence (see Store.LookupAt).
func (s *Service) LookupTargetAt(ctx context.Context, lang, target, word, sentence string, offset int) (*Result, error) {
	if target == "" {
		return s.LookupAt(ctx, lang, word, sentence, offset)
	}
	if !Supported(lang) || !Supported(target) {
		return nil, ErrUnsupported
	}
	if lang == target {
		return nil, ErrSameLanguage
	}
	tst, err := s.store(target)
	if err != nil {
		if errors.Is(err, ErrNotInstalled) {
			return nil, ErrTargetNotInstalled
		}
		return nil, err
	}
	if !tst.HasTranslations() {
		return nil, ErrNoTranslations
	}
	lst, err := s.store(lang)
	if err != nil && !errors.Is(err, ErrNotInstalled) {
		return nil, err
	}
	var res *Result
	if lst != nil {
		if res, err = lst.LookupAt(ctx, word, sentence, offset); err != nil {
			return nil, err
		}
	} else {
		display := queryDisplay(word)
		res = &Result{Lang: lang, Query: display, Entries: []Entry{}}
	}
	norm := Normalize(word)
	if norm == "" {
		return res, nil
	}
	// The lemma first (the translations are of headwords), then the word itself.
	var cands []string
	if res.Found && res.FormOf != nil {
		if l := Normalize(res.FormOf.Lemma); l != "" {
			cands = append(cands, l)
		}
	}
	cands = append(cands, norm)
	if lang == "en" && !res.Found {
		cands = append(cands, englishStems(norm)...)
	}
	for _, c := range cands {
		from := target
		groups, err := tst.Translations(ctx, lang, target, c)
		if err != nil {
			return nil, err
		}
		if len(groups) == 0 && lst != nil {
			// The dictionary of the word's own language lists translations in its entries.
			if groups, err = lst.Translations(ctx, lang, target, c); err != nil {
				return nil, err
			}
			from = lang
		}
		if len(groups) > 0 {
			shown := res.Query
			if res.Found {
				shown = res.Word
			}
			a := attribution(from, shown)
			res.Target, res.Translations, res.TranslationAttribution = target, groups, &a
			break
		}
	}
	if res.Target == "" {
		res.Target = target
	}
	return res, nil
}
