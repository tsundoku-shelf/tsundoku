package dictionary

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

// TestRealInstall installs a real dump and reports the hints of a sample text at levels 1 to 5. It is
// skipped without TSUNDOKU_REAL_DUMP, TSUNDOKU_REAL_FREQ and TSUNDOKU_REAL_HINTS (the annotation file),
// each a file:// URL or a path. TSUNDOKU_REAL_LANG is the language (default "de"), TSUNDOKU_REAL_DIR
// keeps the installed database between runs. The text is TSUNDOKU_REAL_TEXT or the plain-text file
// TSUNDOKU_REAL_TEXT_FILE; with TSUNDOKU_REAL_OUT the distinct hints of every level are written to
// level-N.tsv there (word, hint, Zipf, count, source).
func TestRealInstall(t *testing.T) {
	source := func(name string) string {
		v := os.Getenv(name)
		if v == "" || strings.Contains(v, "://") {
			return v
		}
		abs, err := filepath.Abs(v)
		if err != nil {
			t.Fatal(err)
		}
		return "file://" + abs
	}
	dump, freq, ann := source("TSUNDOKU_REAL_DUMP"), source("TSUNDOKU_REAL_FREQ"), source("TSUNDOKU_REAL_HINTS")
	if dump == "" || freq == "" || ann == "" {
		t.Skip("no real data")
	}
	lang := os.Getenv("TSUNDOKU_REAL_LANG")
	if lang == "" {
		lang = "de"
	}
	dir := os.Getenv("TSUNDOKU_REAL_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	svc := New(t.Context(), dir, map[string]string{lang: dump})
	svc.SetFrequencyURLs(map[string]string{lang: freq})
	svc.SetAnnotationURLs(map[string]string{lang: ann})
	t.Cleanup(svc.Close)
	start := time.Now()
	if st, _ := svc.Status(lang); st.State != StateInstalled {
		if err := svc.Install(lang); err != nil {
			t.Fatal(err)
		}
	}
	var st Status
	for {
		st, _ = svc.Status(lang)
		if st.State == StateInstalled {
			break
		}
		if st.State == StateFailed {
			t.Fatalf("failed: %s", st.Error)
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("install took %v; %d entries, db %d bytes", time.Since(start).Round(time.Second), st.Entries, st.SizeBytes)

	text := os.Getenv("TSUNDOKU_REAL_TEXT")
	if file := os.Getenv("TSUNDOKU_REAL_TEXT_FILE"); file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text = string(b)
	}
	// Requests of about 3000 tokens, as the reader sends them.
	var requests [][][]string
	var req [][]string
	var sent []string
	size, words := 0, 0
	endSentence := func() {
		if len(sent) == 0 {
			return
		}
		if size+len(sent) > 3000 && len(req) > 0 {
			requests, req, size = append(requests, req), nil, 0
		}
		req, size, sent = append(req, sent), size+len(sent), nil
	}
	fields := strings.Fields(text)
	for _, f := range fields {
		for _, tk := range tokenizeSentence(f) {
			sent = append(sent, tk.Text)
			if strings.ContainsFunc(tk.Text, unicode.IsLetter) {
				words++
			}
		}
		if strings.ContainsAny(f[len(f)-1:], ".!?") || len(sent) >= 1000 {
			endSentence()
		}
	}
	endSentence()
	if len(req) > 0 {
		requests = append(requests, req)
	}

	s, err := svc.store(lang)
	if err != nil {
		t.Fatal(err)
	}
	// A hint counts as annotated if the word or a lemma of it has an annotation with this text.
	sources := map[[2]string]string{}
	sourceOf := func(n, hint string) string {
		k := [2]string{n, hint}
		if v, ok := sources[k]; ok {
			return v
		}
		v := "rules"
		for _, w := range s.lemmaKeys(t.Context(), n, map[string][]string{}) {
			var one int
			if s.db.QueryRow(`SELECT 1 FROM sense_hints WHERE word_norm = ? AND hint = ? LIMIT 1`, w, hint).Scan(&one) == nil {
				v = "annotation"
			}
		}
		sources[k] = v
		return v
	}
	for level := 1; level <= len(HintLevels); level++ {
		type key struct{ word, hint string }
		count := map[key]int{}
		var all []struct{ n, hint string }
		begin := time.Now()
		for _, r := range requests {
			hs, err := svc.HintsInContext(t.Context(), lang, r, level)
			if err != nil {
				t.Fatal(err)
			}
			for _, h := range hs {
				all = append(all, struct{ n, hint string }{Normalize(r[h.Sentence][h.Token]), h.Hint})
			}
		}
		took := time.Since(begin)
		distinct := map[string]bool{}
		bySource := map[string]int{}
		for _, h := range all {
			count[key{h.n, h.hint}]++
			distinct[h.n] = true
			bySource[sourceOf(h.n, h.hint)]++
		}
		t.Logf("level %d: %d hints, %.1f per 1000 words (%d words), %d distinct words, %d from annotations, %d from rules, %v",
			level, len(all), 1000*float64(len(all))/float64(max(words, 1)), words, len(distinct), bySource["annotation"], bySource["rules"], took.Round(time.Millisecond))
		out := os.Getenv("TSUNDOKU_REAL_OUT")
		if out == "" {
			continue
		}
		var lines []string
		for k, c := range count {
			z, _ := s.zipfOfWord(t.Context(), k.word)
			lines = append(lines, fmt.Sprintf("%s\t%s\t%.2f\t%d\t%s", k.word, k.hint, z, c, sourceOf(k.word, k.hint)))
		}
		slices.Sort(lines)
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, fmt.Sprintf("level-%d.tsv", level)), []byte(strings.Join(append(lines, ""), "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
