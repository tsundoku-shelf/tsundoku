// Package narration reads whole books aloud ahead of time with the voice service: one audio file per
// book in <data>/narrations, made sentence by sentence in the background and kept until it is deleted.
// The text is never logged and never part of an error, and the database keeps it only until its
// sentence is made.
package narration

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/speech"
)

// Errors of the service; the HTTP layer maps them to status codes.
var (
	ErrNotFound     = errors.New("no narration")
	ErrActive       = errors.New("this book is already being narrated")
	ErrOff          = errors.New("no voice service is configured")
	ErrUnknownVoice = errors.New("unknown voice")
)

// Status of a narration.
const (
	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusStopped = "stopped"
	StatusDone    = "done"
	StatusFailed  = "failed"
)

// Why a narration failed.
const (
	errDisk    = "disk"
	errService = "service"
	errVoice   = "voice"
	errFailed  = "failed"
)

const (
	// Estimates before anything is made.
	bytesPerSecond = 10000
	charsPerSecond = 15
	// etaSamples is how many sentences are measured before the remaining time is guessed.
	etaSamples = 5
)

// Service keeps the narrations. Create it as a struct literal, call Start once, and Wait after
// cancelling the context. Speech nil: existing narrations are served and deleted, none are made.
type Service struct {
	DB      *sql.DB
	DataDir string
	Speech  *speech.Service
	Log     *slog.Logger
	// Waits of the worker; 0 means the default, set before Start.
	RestMax      time.Duration // longest rest after a sentence (5 s)
	RetryMin     time.Duration // first wait for a service that does not answer (5 s)
	RetryMax     time.Duration // longest wait for it (5 min)
	RefusedDelay time.Duration // before a refused sentence is tried again (2 s)
	SweepEvery   time.Duration // how often files without a narration are removed (1 h)

	initOnce sync.Once
	wake     chan struct{}
	wg       sync.WaitGroup

	// mu orders everything that changes a narration or its file. Serving does not take it.
	mu sync.Mutex

	// state guards what only this process knows.
	state          sync.Mutex
	current        int64 // narration the worker is on, 0 for none
	cancel         context.CancelFunc
	serviceWaiting bool
	samples        int
	sampleTime     time.Duration
	sampleChars    int
}

func (s *Service) init() {
	s.initOnce.Do(func() { s.wake = make(chan struct{}, 1) })
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func (s *Service) kick() {
	s.init()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Configured reports whether narrations can be made.
func (s *Service) Configured() bool { return s.Speech != nil }

func (s *Service) dir() string { return filepath.Join(s.DataDir, "narrations") }

func (s *Service) path(id int64) string {
	return filepath.Join(s.dir(), strconv.FormatInt(id, 10)+".mp3")
}

// Narration is the state of the narration of a book.
type Narration struct {
	Status         string   `json:"status"`
	Voice          string   `json:"voice"`
	VoiceName      string   `json:"voice_name"`
	Langs          []string `json:"langs"`
	Total          int      `json:"total"`
	Done           int      `json:"done"`
	Bytes          int64    `json:"bytes"`
	EstimatedBytes int64    `json:"estimated_bytes"`
	ETASeconds     *int64   `json:"eta_seconds"`
	Waiting        string   `json:"waiting"` // "", "listener" or "service"
	Error          string   `json:"error"`
	UpdatedAt      string   `json:"updated_at"`
	Version        string   `json:"version"` // of the index and audio once done, else ""
}

type row struct {
	id                                      int64
	status, errCode, voice, voiceName       string
	engine, model, langs, updatedAt         string
	total, done, totalChars, doneChars, rev int
	bytes                                   int64
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// load reads the narration of a book; ErrNotFound if there is none.
func load(ctx context.Context, q queryer, bookID int64) (row, error) {
	var r row
	err := q.QueryRowContext(ctx, `SELECT id, status, error, voice, voice_name, engine, model, langs, updated_at,
		total, done, total_chars, done_chars, revision, bytes FROM narrations WHERE book_id = ?`, bookID).Scan(
		&r.id, &r.status, &r.errCode, &r.voice, &r.voiceName, &r.engine, &r.model, &r.langs, &r.updatedAt,
		&r.total, &r.done, &r.totalChars, &r.doneChars, &r.rev, &r.bytes)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// Get returns the narration of a book, nil if there is none.
func (s *Service) Get(ctx context.Context, bookID int64) (*Narration, error) {
	r, err := load(ctx, s.DB, bookID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	n := &Narration{Status: r.status, Voice: r.voice, VoiceName: r.voiceName, Langs: strings.Fields(r.langs),
		Total: r.total, Done: r.done, Bytes: r.bytes, Error: r.errCode, UpdatedAt: r.updatedAt}
	if t, err := time.Parse(time.DateTime, r.updatedAt); err == nil {
		n.UpdatedAt = t.Format(time.RFC3339)
	}
	switch {
	case r.status == StatusDone:
		n.EstimatedBytes, n.Version = r.bytes, r.version()
	case r.doneChars > 0:
		n.EstimatedBytes = int64(float64(r.bytes) / float64(r.doneChars) * float64(r.totalChars))
	default:
		n.EstimatedBytes = int64(r.totalChars) * bytesPerSecond / charsPerSecond
	}

	listening := s.Speech != nil && s.Speech.Listening()
	s.state.Lock()
	defer s.state.Unlock()
	if r.status == StatusRunning && s.current == r.id {
		switch {
		case s.serviceWaiting:
			n.Waiting = "service"
		case listening:
			n.Waiting = "listener"
		}
	}
	if (r.status == StatusQueued || r.status == StatusRunning) && s.samples >= etaSamples && s.sampleChars > 0 {
		eta := int64((s.sampleTime.Seconds() / float64(s.sampleChars)) * float64(r.totalChars-r.doneChars))
		n.ETASeconds = &eta
	}
	return n, nil
}

// Sentence is a piece of the book as the reader speaks it.
type Sentence struct {
	Lang string `json:"lang"`
	Text string `json:"text"`
}

type planned struct {
	key, lang, voice, text string
	chars                  int
}

// Create queues the narration of a book with the voice. lang is the language of the book. The narration
// there is goes on if voice, engine and model are the same, and is replaced otherwise.
func (s *Service) Create(ctx context.Context, bookID int64, voice, lang string, sentences []Sentence) error {
	if s.Speech == nil {
		return ErrOff
	}
	if r, err := load(ctx, s.DB, bookID); err == nil && (r.status == StatusQueued || r.status == StatusRunning) {
		return ErrActive
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	info, err := s.Speech.Voices(ctx, "")
	if err != nil && len(info.Voices) == 0 {
		return err
	}
	i := slices.IndexFunc(info.Voices, func(v speech.Voice) bool { return v.ID == voice })
	if i < 0 {
		return ErrUnknownVoice
	}
	chosen := info.Voices[i]
	bookLang := PrimaryLang(lang)

	plan := make([]planned, 0, len(sentences))
	seen := make(map[string]bool, len(sentences))
	langs := map[string]bool{}
	for _, sn := range sentences {
		p := planned{lang: PrimaryLang(sn.Lang), voice: voice, text: Trim(sn.Text)}
		p.key = Key(p.lang, p.text)
		if p.text == "" || seen[p.key] {
			continue
		}
		seen[p.key] = true
		langs[p.lang] = true
		p.chars = utf8.RuneCountInString(p.text)
		if !slices.Contains(chosen.Langs, p.lang) {
			other := slices.IndexFunc(info.Voices, func(v speech.Voice) bool { return slices.Contains(v.Langs, p.lang) })
			if other >= 0 {
				p.voice = info.Voices[other].ID
			} else {
				p.lang = bookLang
			}
		}
		plan = append(plan, p)
	}
	var languages []string
	for l := range langs {
		languages = append(languages, l)
	}
	slices.Sort(languages)

	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := load(ctx, s.DB, bookID)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		return err
	case old.status == StatusQueued || old.status == StatusRunning:
		return ErrActive
	}
	resume := old.id != 0 && old.voice == voice && old.engine == info.Engine && old.model == info.Model
	if resume {
		// What the file has lost is made again.
		if _, err := s.reconcile(ctx, old.id); err != nil {
			return err
		}
	}
	err = db.InTx(ctx, s.DB, func(tx *sql.Tx) error {
		return insert(ctx, tx, bookID, old.id, resume, chosen, info, languages, plan)
	})
	if err != nil {
		return err
	}
	if old.id != 0 && !resume {
		s.remove(old.id)
	}
	s.Speech.Resume()
	s.kick()
	return nil
}

// insert writes the narration and the sentences that are still to be made.
func insert(ctx context.Context, tx *sql.Tx, bookID, id int64, resume bool, voice speech.Voice, info speech.Info,
	langs []string, plan []planned) error {
	have := map[string]bool{}
	pos, done, doneChars := 0, 0, 0
	if resume {
		if _, err := tx.ExecContext(ctx, `DELETE FROM narration_sentences WHERE narration_id = ? AND state <> 'done'`, id); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT key, lang, pos, chars FROM narration_sentences WHERE narration_id = ?`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		kept := map[string]bool{}
		for rows.Next() {
			var key, lang string
			var p, chars int
			if err := rows.Scan(&key, &lang, &p, &chars); err != nil {
				return err
			}
			have[key], kept[lang] = true, true
			pos, done, doneChars = max(pos, p+1), done+1, doneChars+chars
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for l := range kept {
			if !slices.Contains(langs, l) {
				langs = append(slices.Clip(langs), l)
			}
		}
		slices.Sort(langs)
	} else {
		if _, err := tx.ExecContext(ctx, `DELETE FROM narrations WHERE book_id = ?`, bookID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO narrations (book_id, status, queued, voice, voice_name, engine, model, langs)
			VALUES (?, 'queued', 0, ?, ?, ?, ?, '')`, bookID, voice.ID, voice.Name, info.Engine, info.Model)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
	}
	add, err := tx.PrepareContext(ctx, `INSERT INTO narration_sentences (narration_id, pos, key, lang, voice, text, chars)
		VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer add.Close()
	total, totalChars := done, doneChars
	for _, p := range plan {
		if have[p.key] {
			continue
		}
		if _, err := add.ExecContext(ctx, id, pos, p.key, p.lang, p.voice, p.text, p.chars); err != nil {
			return err
		}
		pos, total, totalChars = pos+1, total+1, totalChars+p.chars
	}
	_, err = tx.ExecContext(ctx, `UPDATE narrations SET status = 'queued', error = '', voice_name = ?, langs = ?,
		queued = (SELECT COALESCE(MAX(queued), 0) + 1 FROM narrations),
		total = ?, done = ?, total_chars = ?, done_chars = ?, revision = revision + 1, updated_at = datetime('now')
		WHERE id = ?`, voice.Name, strings.Join(langs, " "), total, done, totalChars, doneChars, id)
	return err
}

// interrupt cancels the worker if it is on narration id.
func (s *Service) interrupt(id int64) {
	s.state.Lock()
	defer s.state.Unlock()
	if s.current == id && s.cancel != nil {
		s.cancel()
	}
}

// Stop ends making the narration of a book and keeps what there is. Without one, or a finished one,
// nothing happens.
func (s *Service) Stop(ctx context.Context, bookID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := load(ctx, s.DB, bookID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := db.Exec(ctx, s.DB, `UPDATE narrations SET status = 'stopped', updated_at = datetime('now')
		WHERE id = ? AND status IN ('queued', 'running')`, r.id); err != nil {
		return err
	}
	s.interrupt(r.id)
	return s.forgetText(ctx, r.id)
}

// forgetText empties the sentences of a narration that has ended early: no copy of the book stays, and
// going on brings the text again. s.mu is held.
func (s *Service) forgetText(ctx context.Context, id int64) error {
	return db.Exec(ctx, s.DB, `UPDATE narration_sentences SET text = '' WHERE narration_id = ? AND state = 'pending'
		AND (SELECT status FROM narrations WHERE id = narration_id) IN ('stopped', 'failed')`, id)
}

// Delete removes the narration of a book.
func (s *Service) Delete(ctx context.Context, bookID int64) error {
	s.mu.Lock()
	r, err := load(ctx, s.DB, bookID)
	if err == nil {
		if err = db.Exec(ctx, s.DB, `DELETE FROM narrations WHERE id = ?`, r.id); err == nil {
			s.interrupt(r.id)
			s.remove(r.id)
		}
	}
	s.mu.Unlock()
	if errors.Is(err, ErrNotFound) {
		err = nil
	}
	if err == nil {
		s.Sweep(ctx)
	}
	return err
}

func (s *Service) remove(id int64) {
	if err := os.Remove(s.path(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log().Warn("narration: removing audio failed", "narration", id, "err", err)
	}
}

// Index says where in the audio each sentence is.
type Index struct {
	Version   string   `json:"version"`
	Voice     string   `json:"voice"`
	VoiceName string   `json:"voice_name"`
	Langs     []string `json:"langs"`
	Bytes     int64    `json:"bytes"`
	Sentences [][3]any `json:"sentences"` // key, offset, length
}

func (r row) version() string { return strconv.FormatInt(r.id, 10) + "-" + strconv.Itoa(r.rev) }

// Index of the finished narration of a book; ErrNotFound if there is none.
func (s *Service) Index(ctx context.Context, bookID int64) (*Index, error) {
	r, err := load(ctx, s.DB, bookID)
	if err != nil {
		return nil, err
	}
	if r.status != StatusDone {
		return nil, ErrNotFound
	}
	out := &Index{Version: r.version(), Voice: r.voice, VoiceName: r.voiceName, Langs: strings.Fields(r.langs),
		Bytes: r.bytes, Sentences: [][3]any{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT key, audio_offset, audio_length FROM narration_sentences
		WHERE narration_id = ? AND state = 'done' ORDER BY audio_offset`, r.id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var offset, length int64
		if err := rows.Scan(&key, &offset, &length); err != nil {
			return nil, err
		}
		out.Sentences = append(out.Sentences, [3]any{key, offset, length})
	}
	return out, rows.Err()
}

// Audio is the file of a finished narration.
type Audio struct {
	*io.SectionReader
	io.Closer
	Version string
}

// Audio opens the audio of the finished narration of a book; ErrNotFound if there is none.
func (s *Service) Audio(ctx context.Context, bookID int64) (*Audio, error) {
	r, err := load(ctx, s.DB, bookID)
	if err != nil {
		return nil, err
	}
	if r.status != StatusDone {
		return nil, ErrNotFound
	}
	f, err := os.Open(s.path(r.id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &Audio{SectionReader: io.NewSectionReader(f, 0, r.bytes), Closer: f, Version: r.version()}, nil
}

// Spoken returns the audio of a sentence from the narration of a book, finished or not, if it was made
// with this voice, engine and model; nil otherwise. With engine "" any engine and model will do.
func (s *Service) Spoken(ctx context.Context, bookID int64, key, voice, engine, model string) []byte {
	var id, offset, length int64
	err := s.DB.QueryRowContext(ctx, `SELECT n.id, t.audio_offset, t.audio_length
		FROM narrations n JOIN narration_sentences t ON t.narration_id = n.id
		WHERE n.book_id = ? AND t.key = ? AND t.voice = ? AND t.state = 'done' AND (? = '' OR (n.engine = ? AND n.model = ?))`,
		bookID, key, voice, engine, engine, model).Scan(&id, &offset, &length)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
			s.log().Warn("narration: looking up a sentence failed", "book", bookID, "err", err)
		}
		return nil
	}
	f, err := os.Open(s.path(id))
	if err != nil {
		return nil
	}
	defer f.Close()
	audio := make([]byte, length)
	if _, err := f.ReadAt(audio, offset); err != nil {
		return nil
	}
	return audio
}
