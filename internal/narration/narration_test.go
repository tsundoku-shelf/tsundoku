package narration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/speech"
)

// voice is a fake voice service. The audio of a sentence is "[voice lang text]". A text starting with
// "hold" hangs until release, "refuse" is refused, "gone" says the voice is unknown, and "busy" is
// answered with 503 once.
type voice struct {
	mu        sync.Mutex
	model     string
	generated []string
	busy      bool
	release   chan struct{}
	holding   chan string // receives the text of a sentence that hangs
	cancelled chan string // and of one whose client left
}

func (v *voice) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/voices" {
		v.mu.Lock()
		defer v.mu.Unlock()
		_, _ = io.WriteString(w, `{"engine":"fake","model":"`+v.model+`","voices":[
			{"id":"anna","name":"Anna","langs":["de"]},{"id":"ben","name":"Ben","langs":["en","de"]}]}`)
		return
	}
	var body map[string]string
	_ = json.NewDecoder(r.Body).Decode(&body)
	text := body["input"]
	v.mu.Lock()
	release, busy := v.release, v.busy
	if text == "busy" {
		v.busy = false
	}
	v.mu.Unlock()
	switch {
	case strings.HasPrefix(text, "hold"):
		select {
		case <-release:
		default:
			v.holding <- text
			select {
			case <-release:
			case <-r.Context().Done():
				v.cancelled <- text
				return
			}
		}
	case strings.HasPrefix(text, "refuse"):
		w.WriteHeader(http.StatusBadRequest)
		return
	case text == "gone":
		w.WriteHeader(http.StatusNotFound)
		return
	case text == "busy" && busy:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	v.mu.Lock()
	v.generated = append(v.generated, text)
	v.mu.Unlock()
	w.Header().Set("Content-Type", "audio/mpeg")
	_, _ = io.WriteString(w, audioOf(body["voice"], body["language"], text))
}

func audioOf(voice, lang, text string) string { return "[" + voice + " " + lang + " " + text + "]" }

func (v *voice) made() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.generated)
}

type fixture struct {
	t    *testing.T
	v    *voice
	url  string
	s    *Service
	stop func()
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	v := &voice{model: "1", release: make(chan struct{}), holding: make(chan string, 100), cancelled: make(chan string, 100)}
	srv := httptest.NewServer(v)
	t.Cleanup(srv.Close)
	data := t.TempDir()
	conn, err := db.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	f := &fixture{t: t, v: v, url: srv.URL}
	f.s = &Service{DB: conn, DataDir: data}
	f.exec(`INSERT INTO libraries (name, root_path, kind) VALUES ('novels', '/lib', 'book')`)
	f.exec(`INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES
		(1, 1, '/lib/a.epub', 'epub', 'A', 1), (2, 1, '/lib/b.epub', 'epub', 'B', 1)`)
	t.Cleanup(func() { f.halt() })
	return f
}

func (f *fixture) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.s.DB.Exec(q, args...); err != nil {
		f.t.Fatal(err)
	}
}

// run starts a new service on the same data, as a restart of the server does.
func (f *fixture) run() {
	f.t.Helper()
	f.halt()
	sp := speech.New(f.url, "", f.s.DataDir, 1<<20)
	sp.Quiet = 100 * time.Millisecond
	f.s = &Service{DB: f.s.DB, DataDir: f.s.DataDir, Speech: sp, RestMax: time.Nanosecond,
		RetryMin: 5 * time.Millisecond, RetryMax: 20 * time.Millisecond, RefusedDelay: time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	if err := f.s.Start(ctx); err != nil {
		f.t.Fatal(err)
	}
	s := f.s
	f.stop = func() { cancel(); s.Wait() }
}

func (f *fixture) halt() {
	if f.stop != nil {
		f.stop()
		f.stop = nil
	}
}

func (f *fixture) create(book int64, voice string, texts ...string) {
	f.t.Helper()
	var sn []Sentence
	for _, t := range texts {
		sn = append(sn, Sentence{Lang: "de-DE", Text: t})
	}
	if err := f.s.Create(context.Background(), book, voice, "de", sn); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) get(book int64) *Narration {
	f.t.Helper()
	n, err := f.s.Get(context.Background(), book)
	if err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *fixture) wait(book int64, ok func(*Narration) bool) *Narration {
	f.t.Helper()
	var n *Narration
	for range 1000 {
		if n = f.get(book); n != nil && ok(n) {
			return n
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.t.Fatalf("timed out: %+v", n)
	return nil
}

func (f *fixture) status(book int64, status string) *Narration {
	f.t.Helper()
	return f.wait(book, func(n *Narration) bool { return n.Status == status })
}

func receive(t *testing.T, ch chan string) string {
	t.Helper()
	select {
	case s := <-ch:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("nothing happened")
		return ""
	}
}

// audio is the whole file of a finished narration, checked against its index.
func (f *fixture) audio(book int64) (string, *Index) {
	f.t.Helper()
	ctx := context.Background()
	a, err := f.s.Audio(ctx, book)
	if err != nil {
		f.t.Fatal(err)
	}
	defer a.Close()
	data, err := io.ReadAll(a)
	if err != nil {
		f.t.Fatal(err)
	}
	idx, err := f.s.Index(ctx, book)
	if err != nil {
		f.t.Fatal(err)
	}
	var end int64
	for _, s := range idx.Sentences {
		if s[1].(int64) != end {
			f.t.Errorf("index has a gap: %v", idx.Sentences)
		}
		end += s[2].(int64)
	}
	if end != int64(len(data)) || end != idx.Bytes || idx.Version != a.Version {
		f.t.Errorf("index %+v does not match %d bytes of version %s", idx, len(data), a.Version)
	}
	return string(data), idx
}

func (f *fixture) files() int {
	entries, _ := os.ReadDir(f.s.dir())
	return len(entries)
}

func (f *fixture) texts() (n int) {
	f.t.Helper()
	if err := f.s.DB.QueryRow(`SELECT COUNT(*) FROM narration_sentences WHERE text <> ''`).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func TestKey(t *testing.T) {
	const want = "5445b161dd35cf21841e651770d3fdd5" // also in the tests of the web app
	if got := Key("de-AT", "Grüße aus Wien."); got != want {
		t.Errorf("key %s", got)
	}
	if got := Key("DE", "\ufeff Grüße aus Wien.\n"); got != want {
		t.Errorf("trimmed key %s", got)
	}
}

func TestNarrate(t *testing.T) {
	f := newFixture(t)
	f.run()
	err := f.s.Create(context.Background(), 1, "anna", "de-AT", []Sentence{
		{"de-DE", "Eins."}, {"de-AT", " Eins. "}, {"en", "Two."}, {"fr", "Trois."},
	})
	if err != nil {
		t.Fatal(err)
	}
	n := f.status(1, StatusDone)
	if n.Total != 3 || n.Done != 3 || n.VoiceName != "Anna" || !slices.Equal(n.Langs, []string{"de", "en", "fr"}) ||
		n.EstimatedBytes != n.Bytes || n.ETASeconds != nil || n.Waiting != "" {
		t.Errorf("narration: %+v", n)
	}
	audio, idx := f.audio(1)
	// Another voice for a language Anna does not speak; her own in the book's language if nobody does.
	if want := audioOf("anna", "de", "Eins.") + audioOf("ben", "en", "Two.") + audioOf("anna", "de", "Trois."); audio != want {
		t.Errorf("audio: %s", audio)
	}
	if idx.Sentences[2][0] != Key("fr", "Trois.") {
		t.Errorf("index: %v", idx.Sentences)
	}
	if f.texts() != 0 {
		t.Error("text is left in the database")
	}
	ctx := context.Background()
	if got := f.s.Spoken(ctx, 1, Key("de", "Eins."), "anna", "fake", "1"); string(got) != audioOf("anna", "de", "Eins.") {
		t.Errorf("spoken: %q", got)
	}
	if f.s.Spoken(ctx, 1, Key("de", "Eins."), "anna", "fake", "2") != nil || f.s.Spoken(ctx, 1, Key("de", "Eins."), "ben", "", "") != nil {
		t.Error("answered for another model or voice")
	}
}

func TestCreateRefused(t *testing.T) {
	f := newFixture(t)
	ctx, sn := context.Background(), []Sentence{{"de", "hold"}}
	if err := f.s.Create(ctx, 1, "anna", "de", sn); !errors.Is(err, ErrOff) {
		t.Errorf("without a service: %v", err)
	}
	f.run()
	if err := f.s.Create(ctx, 1, "nobody", "de", sn); !errors.Is(err, ErrUnknownVoice) {
		t.Errorf("unknown voice: %v", err)
	}
	f.create(1, "anna", "hold")
	if err := f.s.Create(ctx, 1, "anna", "de", sn); !errors.Is(err, ErrActive) {
		t.Errorf("twice: %v", err)
	}
	if _, err := f.s.Index(ctx, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("index of an unfinished one: %v", err)
	}
}

func TestStopResumeReplaceDelete(t *testing.T) {
	f := newFixture(t)
	f.run()
	ctx := context.Background()
	f.create(1, "anna", "Eins.", "hold", "Drei.")
	f.create(2, "anna", "Vier.")
	receive(t, f.v.holding)
	if n := f.get(2); n.Status != StatusQueued {
		t.Errorf("second book: %+v", n)
	}
	for range 2 {
		if err := f.s.Stop(ctx, 1); err != nil {
			t.Fatal(err)
		}
	}
	receive(t, f.v.cancelled)
	f.status(2, StatusDone) // the next one is taken
	n := f.status(1, StatusStopped)
	if n.Done != 1 || n.Total != 3 || n.Bytes != int64(len(audioOf("anna", "de", "Eins."))) {
		t.Errorf("stopped: %+v", n)
	}
	// What was made can be listened to while reading.
	if f.s.Spoken(ctx, 1, Key("de", "Eins."), "anna", "fake", "1") == nil {
		t.Error("the finished sentence is not used")
	}

	close(f.v.release)
	f.create(1, "anna", "Eins.", "hold", "Neu.")
	if n := f.status(1, StatusDone); n.Total != 3 || n.Done != 3 {
		t.Errorf("resumed: %+v", n)
	}
	if got := f.v.made(); !slices.Equal(got, []string{"Eins.", "Vier.", "hold", "Neu."}) {
		t.Errorf("generated: %v", got)
	}
	audio, _ := f.audio(1)
	if want := audioOf("anna", "de", "Eins.") + audioOf("anna", "de", "hold") + audioOf("anna", "de", "Neu."); audio != want {
		t.Errorf("audio: %s", audio)
	}

	f.create(1, "ben", "Eins.")
	f.status(1, StatusDone)
	if audio, idx := f.audio(1); audio != audioOf("ben", "de", "Eins.") || idx.Voice != "ben" || f.files() != 2 {
		t.Errorf("replaced: %s, %d files", audio, f.files())
	}
	for range 2 {
		if err := f.s.Delete(ctx, 1); err != nil {
			t.Fatal(err)
		}
	}
	if f.get(1) != nil || f.files() != 1 {
		t.Errorf("deleted: %+v, %d files", f.get(1), f.files())
	}
	f.exec(`DELETE FROM books WHERE id = 2`)
	f.s.Sweep(ctx)
	if f.files() != 0 {
		t.Error("audio of a deleted book is left")
	}
}

func TestDeleteWhileGenerating(t *testing.T) {
	f := newFixture(t)
	f.run()
	f.create(1, "anna", "Eins.", "hold")
	receive(t, f.v.holding)
	if err := f.s.Delete(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	receive(t, f.v.cancelled)
	if f.files() != 0 {
		t.Error("audio is left")
	}
}

func TestRestart(t *testing.T) {
	f := newFixture(t)
	f.run()
	f.create(1, "anna", "Eins.", "hold", "Drei.")
	receive(t, f.v.holding)
	f.halt()
	if n := f.get(1); n.Status != StatusRunning || n.Done != 1 {
		t.Fatalf("after shutdown: %+v", n)
	}
	path := f.s.path(1)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.WriteString("half a sentence")
	_ = file.Close()

	// Without a voice service it waits, and the tail is cut off.
	off := &Service{DB: f.s.DB, DataDir: f.s.DataDir}
	ctx, cancel := context.WithCancel(context.Background())
	if err := off.Start(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	off.Wait()
	st, err := os.Stat(path)
	if n := f.get(1); err != nil || n.Status != StatusQueued || st.Size() != n.Bytes {
		t.Fatalf("recovered: %+v, %v", n, err)
	}

	close(f.v.release)
	f.run()
	f.status(1, StatusDone)
	if audio, _ := f.audio(1); audio != audioOf("anna", "de", "Eins.")+audioOf("anna", "de", "hold")+audioOf("anna", "de", "Drei.") {
		t.Errorf("audio: %s", audio)
	}

	// A file that lost a finished sentence cannot be made whole without the text.
	f.halt()
	if err := os.Truncate(path, int64(len(audioOf("anna", "de", "Eins."))+3)); err != nil {
		t.Fatal(err)
	}
	f.run()
	if n := f.status(1, StatusFailed); n.Error != errFailed || n.Done != 1 || n.Total != 1 {
		t.Fatalf("damaged: %+v", n)
	}
	st, _ = os.Stat(path)
	if st.Size() != f.get(1).Bytes {
		t.Errorf("size %d", st.Size())
	}
	// With the text again it is completed.
	f.create(1, "anna", "Eins.", "hold", "Drei.")
	f.status(1, StatusDone)
	if audio, idx := f.audio(1); len(idx.Sentences) != 3 || !strings.HasSuffix(audio, "Drei.]") {
		t.Errorf("repaired: %s", audio)
	}
}

func TestListenerFirst(t *testing.T) {
	f := newFixture(t)
	f.run()
	f.create(1, "anna", "hold", "Zwei.")
	receive(t, f.v.holding)
	ctx := context.Background()
	info, err := f.s.Speech.Voices(ctx, "de")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Speech.Speak(ctx, info, "anna", "de", "Live."); err != nil {
		t.Fatal(err)
	}
	receive(t, f.v.cancelled)
	if n := f.get(1); n.Status != StatusRunning || n.Waiting != "listener" {
		t.Errorf("while listening: %+v", n)
	}
	if _, _, err := f.s.Speech.SpeakBackground(ctx, info, "anna", "de", "Nein."); !errors.Is(err, speech.ErrPreempted) {
		t.Errorf("background while listening: %v", err)
	}
	// Done again once it is quiet.
	receive(t, f.v.holding)
	close(f.v.release)
	f.status(1, StatusDone)
	if got := f.v.made(); !slices.Equal(got, []string{"Live.", "hold", "Zwei."}) {
		t.Errorf("generated: %v", got)
	}
}

func TestRefusedAndFailures(t *testing.T) {
	f := newFixture(t)
	f.run()
	f.create(1, "anna", "Eins.", "refuse", "Drei.")
	n := f.status(1, StatusDone)
	if _, idx := f.audio(1); len(idx.Sentences) != 2 || n.Done != 3 || n.Total != 3 || f.texts() != 0 {
		t.Errorf("skipped: %+v %v", n, idx.Sentences)
	}

	var many []string
	for i := range maxSkipped + 5 {
		many = append(many, "refuse "+strconv.Itoa(i))
	}
	f.create(1, "ben", many...)
	if n := f.status(1, StatusFailed); n.Error != errService || n.Done != maxSkipped {
		t.Errorf("all refused: %+v", n)
	}
	f.create(2, "anna", "gone")
	if n := f.status(2, StatusFailed); n.Error != errVoice {
		t.Errorf("unknown voice: %+v", n)
	}
}

func TestBusyAndModelChange(t *testing.T) {
	f := newFixture(t)
	f.v.busy = true
	f.run()
	f.create(1, "anna", "busy", "hold")
	receive(t, f.v.holding) // past the busy one
	f.v.mu.Lock()
	f.v.model = "2"
	f.v.mu.Unlock()
	f.run() // forgets the list of voices
	if n := f.status(1, StatusFailed); n.Error != errVoice || n.Done != 1 {
		t.Errorf("model changed: %+v", n)
	}
}

func TestServiceDown(t *testing.T) {
	f := newFixture(t)
	f.run()
	f.create(1, "anna", "hold")
	receive(t, f.v.holding)
	f.url = "http://127.0.0.1:1" // nothing listens
	f.run()
	f.wait(1, func(n *Narration) bool { return n.Status == StatusRunning && n.Waiting == "service" })
}

func TestDiskFull(t *testing.T) {
	if got := failureCode(&os.PathError{Op: "write", Err: syscall.ENOSPC}); got != errDisk {
		t.Errorf("ENOSPC: %s", got)
	}
}
