package postag

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"
)

// Sentence is a training or test sentence: tokens and their gold UPOS tags.
type Sentence struct {
	Words []string
	Tags  []string
}

// ReadConllu reads sentences of a CoNLL-U file (UPOS is column 4). Empty nodes ("1.1") are skipped. A
// multiword token ("1-2 zum = zu dem", "3-4 don't") becomes ONE token with its surface form and the
// tag of its first part (zum: ADP, don't: AUX), because text segmenters deliver such words whole.
func ReadConllu(r io.Reader) ([]Sentence, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var out []Sentence
	var cur Sentence
	mwtEnd := 0 // id of the last part of the open multiword token
	flush := func() {
		if len(cur.Words) > 0 {
			out = append(out, cur)
		}
		cur = Sentence{}
		mwtEnd = 0
	}
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			flush()
			continue
		}
		if line[0] == '#' {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 4 {
			continue
		}
		id := f[0]
		if strings.Contains(id, ".") {
			continue
		}
		if i := strings.Index(id, "-"); i > 0 {
			end, err := strconv.Atoi(id[i+1:])
			if err != nil {
				return nil, fmt.Errorf("conllu: bad id %q", id)
			}
			mwtEnd = end
			cur.Words = append(cur.Words, f[1])
			cur.Tags = append(cur.Tags, "") // filled with the tag of the first part
			continue
		}
		n, err := strconv.Atoi(id)
		if err != nil {
			return nil, fmt.Errorf("conllu: bad id %q", id)
		}
		if mwtEnd > 0 {
			if cur.Tags[len(cur.Tags)-1] == "" {
				cur.Tags[len(cur.Tags)-1] = f[3]
			}
			if n >= mwtEnd {
				mwtEnd = 0
			}
			continue
		}
		cur.Words = append(cur.Words, f[1])
		cur.Tags = append(cur.Tags, f[3])
	}
	flush()
	return out, sc.Err()
}

// TrainOptions tune Train. The zero value uses the defaults.
type TrainOptions struct {
	Iterations int     // passes over the data (default 12)
	MinCount   int     // features seen fewer times in the training data are dropped (default 2)
	Prune      float64 // averaged weights with a smaller absolute value are dropped (default 0.5)
	Seed       int64
	Log        func(format string, args ...any)
}

type param struct {
	w   []float32
	tot []float64
	ts  []int32
}

// Train fits a tagger on the sentences.
func Train(data []Sentence, opt TrainOptions) *Tagger {
	if opt.Iterations == 0 {
		opt.Iterations = 12
	}
	if opt.MinCount == 0 {
		opt.MinCount = 2
	}
	if opt.Prune == 0 {
		opt.Prune = 0.5
	}
	logf := opt.Log
	if logf == nil {
		logf = func(string, ...any) {}
	}

	// Tag set.
	tagSet := map[string]bool{}
	for _, s := range data {
		for _, t := range s.Tags {
			tagSet[t] = true
		}
	}
	var tags []string
	for t := range tagSet {
		tags = append(tags, t)
	}
	sort.Strings(tags)
	idx := map[string]uint8{}
	for i, t := range tags {
		idx[t] = uint8(i)
	}
	t := &Tagger{tags: tags, tagdict: map[string]uint8{}}
	n := len(tags)

	// Words that are (nearly) always tagged the same need no model.
	counts := map[string]map[uint8]int{}
	for _, s := range data {
		for i, w := range s.Words {
			if isPunct(w) {
				continue
			}
			nw := normWord(w)
			m := counts[nw]
			if m == nil {
				m = map[uint8]int{}
				counts[nw] = m
			}
			m[idx[s.Tags[i]]]++
		}
	}
	for w, m := range counts {
		total, best, bestN := 0, uint8(0), 0
		for tg, c := range m {
			total += c
			if c > bestN || (c == bestN && tg < best) {
				best, bestN = tg, c
			}
		}
		if total >= 30 && float64(bestN)/float64(total) >= 0.99 && w != "!NUM" {
			t.tagdict[w] = best
		}
	}

	// Count features along the gold tags; rare ones are not learned at all.
	featCount := map[string]int{}
	var feats []string
	for _, s := range data {
		ctx := newContext(s.Words)
		var p1, p2 uint8 = startTag, startTag
		for i := range s.Words {
			g := idx[s.Tags[i]]
			if !isPunct(s.Words[i]) {
				if _, ok := t.tagdict[ctx.norm[i]]; !ok {
					feats = ctx.features(feats[:0], i, p1, p2, t.tagName)
					for _, f := range feats {
						featCount[f]++
					}
				}
			}
			p2, p1 = p1, g
		}
	}
	keep := func(f string) bool { return featCount[f] >= opt.MinCount }
	logf("%d sentences, %d tags, %d features (%d kept), %d tagdict words", len(data), n, len(featCount), countKept(featCount, opt.MinCount), len(t.tagdict))

	params := map[string]*param{}
	var step int32
	update := func(f string, class uint8, delta float32) {
		p := params[f]
		if p == nil {
			p = &param{w: make([]float32, n), tot: make([]float64, n), ts: make([]int32, n)}
			params[f] = p
		}
		c := int(class)
		p.tot[c] += float64(step-p.ts[c]) * float64(p.w[c])
		p.ts[c] = step
		p.w[c] += delta
	}
	rng := rand.New(rand.NewSource(opt.Seed + 1))
	order := rng.Perm(len(data))
	scores := make([]float32, n)
	for it := 0; it < opt.Iterations; it++ {
		rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		right, total := 0, 0
		for _, si := range order {
			s := data[si]
			ctx := newContext(s.Words)
			var p1, p2 uint8 = startTag, startTag
			for i := range s.Words {
				truth := idx[s.Tags[i]]
				guess := truth
				if isPunct(s.Words[i]) {
					guess = idx[PUNCT]
					if _, ok := idx[PUNCT]; !ok {
						guess = truth
					}
				} else if d, ok := t.tagdict[ctx.norm[i]]; ok {
					guess = d
				} else {
					feats = ctx.features(feats[:0], i, p1, p2, t.tagName)
					kept := feats[:0]
					for _, f := range feats {
						if keep(f) {
							kept = append(kept, f)
						}
					}
					feats = kept
					for c := range scores {
						scores[c] = 0
					}
					for _, f := range feats {
						if p := params[f]; p != nil {
							for c, v := range p.w {
								scores[c] += v
							}
						}
					}
					best := 0
					for c := 1; c < n; c++ {
						if scores[c] > scores[best] {
							best = c
						}
					}
					guess = uint8(best)
					step++
					if guess != truth {
						for _, f := range feats {
							update(f, truth, 1)
							update(f, guess, -1)
						}
					}
				}
				total++
				if guess == truth {
					right++
				}
				p2, p1 = p1, guess
			}
		}
		logf("iteration %d: %.2f%% on the training data (%d features)", it+1, 100*float64(right)/float64(total), len(params))
	}

	// Average, prune, quantise.
	maxAbs := 0.0
	avg := make(map[string][]float64, len(params))
	for f, p := range params {
		a := make([]float64, n)
		nonzero := false
		for c := 0; c < n; c++ {
			tot := p.tot[c] + float64(step-p.ts[c])*float64(p.w[c])
			v := tot / float64(step)
			if math.Abs(v) < opt.Prune/10 { // weights are averaged over all steps, so they are small
				v = 0
			}
			a[c] = v
			if v != 0 {
				nonzero = true
				maxAbs = math.Max(maxAbs, math.Abs(v))
			}
		}
		if nonzero {
			avg[f] = a
		}
	}
	t.scale = float32(maxAbs / 32767)
	t.weights = make(map[string][]int16, len(avg))
	for f, a := range avg {
		q := make([]int16, n)
		nz := false
		for c, v := range a {
			q[c] = int16(math.Round(v / float64(t.scale)))
			nz = nz || q[c] != 0
		}
		if nz {
			t.weights[f] = q
		}
	}
	logf("%d features after pruning", len(t.weights))
	return t
}

func countKept(m map[string]int, min int) int {
	n := 0
	for _, c := range m {
		if c >= min {
			n++
		}
	}
	return n
}

// Accuracy is the share of correctly tagged tokens, over all tokens and without punctuation.
type Accuracy struct {
	Tokens, Correct       int
	NoPunct, NoPunctRight int
}

func (a Accuracy) All() float64   { return 100 * float64(a.Correct) / float64(max(a.Tokens, 1)) }
func (a Accuracy) Words() float64 { return 100 * float64(a.NoPunctRight) / float64(max(a.NoPunct, 1)) }

// Evaluate tags the sentences and compares with the gold tags. Words in ties of gold "SYM"/"X" count as is.
func (t *Tagger) Evaluate(data []Sentence) Accuracy {
	var a Accuracy
	for _, s := range data {
		got := t.Tag(s.Words)
		for i, g := range got {
			a.Tokens++
			ok := g == s.Tags[i]
			if ok {
				a.Correct++
			}
			if s.Tags[i] != PUNCT {
				a.NoPunct++
				if ok {
					a.NoPunctRight++
				}
			}
		}
	}
	return a
}
