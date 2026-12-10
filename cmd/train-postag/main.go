// Command train-postag trains the part-of-speech models of internal/dictionary/postag from the
// Universal Dependencies treebanks UD German-GSD and UD English-EWT (CC BY-SA 4.0) and writes
// internal/dictionary/postag/models/<lang>.bin.gz. Run it from the repository root:
//
//	go run ./cmd/train-postag            # both languages
//	go run ./cmd/train-postag -lang de
//
// The treebanks are downloaded into a cache directory (-cache, default <tmp>/tsundoku-ud) and are
// not part of the repository. UD German-HDT is deliberately not used (its text is for academic
// use only).
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/dictionary/postag"
)

var tuning postag.TrainOptions

var corpora = map[string]struct{ repo, prefix string }{
	"de": {"UD_German-GSD", "de_gsd-ud"},
	"en": {"UD_English-EWT", "en_ewt-ud"},
}

func main() {
	lang := flag.String("lang", "", "de or en (default: both)")
	cache := flag.String("cache", filepath.Join(os.TempDir(), "tsundoku-ud"), "directory for the downloaded treebanks")
	out := flag.String("out", "internal/dictionary/postag/models", "directory of the models")
	iters := flag.Int("iterations", 12, "training iterations")
	minCount := flag.Int("mincount", 0, "drop features seen fewer times (default 2)")
	prune := flag.Float64("prune", 0, "drop averaged weights below prune/10 (default 0.5)")
	flag.Parse()
	tuning = postag.TrainOptions{MinCount: *minCount, Prune: *prune}
	langs := []string{"de", "en"}
	if *lang != "" {
		langs = []string{*lang}
	}
	for _, l := range langs {
		if err := run(l, *cache, *out, *iters); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	}
}

func fetch(lang, cache, split string) (string, error) {
	c, ok := corpora[lang]
	if !ok {
		return "", fmt.Errorf("unknown language %q", lang)
	}
	name := c.prefix + "-" + split + ".conllu"
	path := filepath.Join(cache, lang, name)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	url := "https://raw.githubusercontent.com/UniversalDependencies/" + c.repo + "/master/" + name
	fmt.Println("downloading", url)
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("%s: %s", url, resp.Status)
	}
	f, err := os.Create(path + ".part")
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return path, os.Rename(path+".part", path)
}

func read(lang, cache, split string) ([]postag.Sentence, error) {
	p, err := fetch(lang, cache, split)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return postag.ReadConllu(f)
}

func run(lang, cache, outDir string, iters int) error {
	train, err := read(lang, cache, "train")
	if err != nil {
		return err
	}
	dev, err := read(lang, cache, "dev")
	if err != nil {
		return err
	}
	test, err := read(lang, cache, "test")
	if err != nil {
		return err
	}
	logf := func(f string, a ...any) { fmt.Printf("["+lang+"] "+f+"\n", a...) }
	start := time.Now()
	opt := tuning
	opt.Iterations, opt.Log = iters, logf

	// The model is trained on train and dev together; the test set is never used for training.
	// The accuracy of a model trained on train alone is printed for the dev set as a sanity check.
	m := postag.Train(train, opt)
	a := m.Evaluate(dev)
	logf("dev (trained on train only): %.2f%% all tokens, %.2f%% without punctuation", a.All(), a.Words())
	m = postag.Train(append(train, dev...), opt)
	a = m.Evaluate(test)
	logf("test: %.2f%% all tokens, %.2f%% without punctuation (%d tokens), trained in %s", a.All(), a.Words(), a.Tokens, time.Since(start).Round(time.Second))

	var toks int
	for _, s := range test {
		toks += len(s.Words)
	}
	t0 := time.Now()
	for i := 0; i < 5; i++ {
		for _, s := range test {
			m.Tag(s.Words)
		}
	}
	logf("speed: %.0f tokens/s", float64(5*toks)/time.Since(t0).Seconds())

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(outDir, lang+".bin.gz")
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := m.Write(f); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	st, _ := os.Stat(path)
	logf("wrote %s (%.1f MB)", path, float64(st.Size())/1e6)
	return nil
}
