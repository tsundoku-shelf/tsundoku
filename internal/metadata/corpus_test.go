package metadata_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// maxAutoErrorRate is the share of automatic matches that may be wrong in the corpus.
const maxAutoErrorRate = 0.02

// corpusMetrics are what a replay of the corpus measures.
type corpusMetrics struct {
	Cases        int // labelled cases (confirmed or rejected)
	Unlabelled   int // automatic matches nobody checked: not measured
	Auto         int // labelled cases the matcher applied automatically
	AutoWrong    int // ... of which wrong
	Ranked       int // confirmed cases whose right candidate is among the candidates
	Rank1, Top5  int
	ExpectFailed int
}

func (m corpusMetrics) autoErrorRate() float64 { return ratio(m.AutoWrong, m.Auto) }

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

func loadCorpus(t *testing.T) []metadata.CorpusCase {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", "match-corpus", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []metadata.CorpusCase
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var c metadata.Corpus
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		cases = append(cases, c.Cases...)
	}
	return cases
}

// replay decides every case with the current matcher and compares it with the label.
func replay(t *testing.T, cases []metadata.CorpusCase, th metadata.Thresholds) corpusMetrics {
	t.Helper()
	var m corpusMetrics
	for _, c := range cases {
		d := metadata.Decide(c.Query, c.Candidates, th)
		if c.Expect != "" && d.Status != c.Expect {
			m.ExpectFailed++
			t.Errorf("%s: %s, expected %s", c.Name, d.Status, c.Expect)
		}
		if c.Label.Status == metadata.MatchAuto {
			m.Unlabelled++
			continue
		}
		m.Cases++
		right := c.Label.Status == metadata.MatchConfirmed
		if d.Status == metadata.MatchAuto {
			m.Auto++
			if !right || d.Best.ExternalID != c.Label.ExternalID {
				m.AutoWrong++
				t.Errorf("%s: wrong automatic match %q (score %.2f)", c.Name, d.Best.ExternalID, d.Best.Score)
			}
		}
		if !right {
			continue
		}
		present := false
		for _, cand := range c.Candidates {
			present = present || cand.ExternalID == c.Label.ExternalID
		}
		if !present {
			continue // the provider did not have it: not the matcher's fault
		}
		m.Ranked++
		for i, cand := range d.Candidates {
			if cand.ExternalID != c.Label.ExternalID {
				continue
			}
			if i == 0 {
				m.Rank1++
			}
			if i < 5 {
				m.Top5++
			}
		}
	}
	return m
}

func TestMatchCorpus(t *testing.T) {
	cases := loadCorpus(t)
	if len(cases) == 0 {
		t.Skip("no corpus in testdata/match-corpus")
	}
	m := replay(t, cases, metadata.DefaultThresholds)
	t.Logf("cases %d (+%d automatic, unchecked): auto-apply %d of %d = %.1f %%, auto-apply error rate %.1f %% (%d wrong), "+
		"correct at rank 1 %d of %d = %.1f %%, in the top 5 %d of %d = %.1f %%",
		m.Cases, m.Unlabelled, m.Auto, m.Cases, 100*ratio(m.Auto, m.Cases), 100*m.autoErrorRate(), m.AutoWrong,
		m.Rank1, m.Ranked, 100*ratio(m.Rank1, m.Ranked), m.Top5, m.Ranked, 100*ratio(m.Top5, m.Ranked))
	if m.autoErrorRate() > maxAutoErrorRate {
		t.Errorf("auto-apply error rate %.1f %% is above %.0f %%", 100*m.autoErrorRate(), 100*maxAutoErrorRate)
	}
}
