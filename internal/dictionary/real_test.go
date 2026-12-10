package dictionary

import (
	"os"
	"testing"
	"time"
)

// TestRealInstall installs a real German dump (TSUNDOKU_TEST_DE_DUMP=file://... or a path, with
// TSUNDOKU_TEST_DE_FREQ=file://...) and prints the hints of a sample text at levels 1 to 3. Skipped
// without them.
func TestRealInstall(t *testing.T) {
	dump, freq := os.Getenv("TSUNDOKU_REAL_DUMP"), os.Getenv("TSUNDOKU_REAL_FREQ")
	if dump == "" || freq == "" {
		t.Skip("no real data")
	}
	dir := os.Getenv("TSUNDOKU_REAL_DIR") // keeps the installed database between runs
	if dir == "" {
		dir = t.TempDir()
	}
	svc := New(t.Context(), dir, map[string]string{"de": dump})
	svc.SetFrequencyURLs(map[string]string{"de": freq})
	t.Cleanup(svc.Close)
	start := time.Now()
	if stt, _ := svc.Status("de"); stt.State != StateInstalled {
		if err := svc.Install("de"); err != nil {
			t.Fatal(err)
		}
	}
	var st Status
	for {
		st, _ = svc.Status("de")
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
	toks := tokenizeSentence(text)
	var sent []string
	for _, tk := range toks {
		sent = append(sent, tk.Text)
	}
	for level := 1; level <= 3; level++ {
		hs, err := svc.HintsInContext(t.Context(), "de", [][]string{sent}, level)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hs {
			t.Logf("level %d: %s -> %s", level, sent[h.Token], h.Hint)
		}
	}
}
