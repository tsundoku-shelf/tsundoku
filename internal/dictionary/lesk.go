package dictionary

import (
	"context"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/dictionary/postag"
)

// Sense ranking (a simplified Lesk algorithm): the senses of an entry are ordered by how many of the
// content words of the sentence (lemmatised through the forms table where possible, without stopwords)
// also occur in the sense's gloss and example. A sense moves up only if it has more overlapping words
// than the ones before it; equal scores keep the order of the dictionary.

// stopwords are words that say nothing about the sense: articles, pronouns, prepositions,
// conjunctions and auxiliaries of the two languages.
var stopwords = map[string]map[string]bool{
	"de": words("der die das des dem den ein eine einer eines einem einen und oder aber doch denn weil dass daß ob wenn als wie wo " +
		"ich du er sie es wir ihr mich dich ihn uns euch ihnen ihm ihre ihrem ihren ihrer ihres sein seine seinem seinen seiner seines " +
		"mein meine meinem meinen meiner meines dein deine man sich nicht kein keine keinen keinem keiner noch schon auch nur sehr " +
		"ist sind war waren wird werden wurde wurden hat haben hatte hatten bin bist sei wäre würde kann können konnte muss müssen " +
		"soll sollen will wollen darf dürfen mag mögen von vom zu zum zur mit bei nach aus auf an am im in ins für über unter um durch " +
		"gegen ohne bis vor hinter neben zwischen seit während wegen dieser diese dieses diesem diesen jener welche welcher welches " +
		"was wer wem wen hier dort da dann so mal ganz mehr viel viele etwas jemand jemandem jemanden nichts alles alle jeder jede jedes " +
		"also oder sowie eines einige einiger"),
	"en": words("the a an and or but if then than that this these those of in on at to for from with by about as into over after " +
		"before between under again further once is are was were be been being am do does did doing have has had having will would " +
		"shall should can could may might must i you he she it we they me him her us them my your his its our their mine yours " +
		"not no nor so too very just also only own same such what which who whom whose when where why how all any both each few " +
		"more most other some there here out up down off above below while because until against during through one"),
}

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// contentUPOS are the tags of words that carry meaning.
var contentUPOS = map[string]bool{postag.NOUN: true, postag.VERB: true, postag.ADJ: true, postag.PROPN: true}

// lemmaKeys returns the key of a word and the keys of its lemmas.
func (s *Store) lemmaKeys(ctx context.Context, n string, cache map[string][]string) []string {
	if k, ok := cache[n]; ok {
		return k
	}
	keys := []string{n}
	if ls, err := s.lemmas(ctx, n); err == nil {
		for _, l := range ls {
			keys = append(keys, l.lemma)
		}
	}
	cache[n] = keys
	return keys
}

// contentWords normalises the words of a text and drops short ones, numbers and stopwords.
func (s *Store) contentWords(text string) []string {
	var out []string
	stop := stopwords[s.lang]
	for _, tk := range tokenizeSentence(text) {
		n := Normalize(tk.Text)
		if utf8.RuneCountInString(n) < 3 || !hasLetter(n) || stop[n] {
			continue
		}
		out = append(out, n)
	}
	return out
}

// sentenceKeys returns the keys of a word of a sentence, or nil if it is no content word. tag is its
// part of speech ("" if there is no tagger).
func (s *Store) sentenceKeys(ctx context.Context, text, tag string, cache map[string][]string) []string {
	n := Normalize(text)
	if utf8.RuneCountInString(n) < 3 || !hasLetter(n) || stopwords[s.lang][n] || tag != "" && !contentUPOS[tag] {
		return nil
	}
	return s.lemmaKeys(ctx, n, cache)
}

// senseKeys returns the keys of the content words of a sense's gloss and example.
func (s *Store) senseKeys(ctx context.Context, gloss, example string, cache map[string][]string) map[string]bool {
	have := map[string]bool{}
	for _, w := range s.contentWords(gloss + " " + example) {
		for _, k := range s.lemmaKeys(ctx, w, cache) {
			have[k] = true
		}
	}
	return have
}

// overlap counts the words of the sentence (each given by its keys) that occur in a sense.
func overlap(sent [][]string, sense map[string]bool) int {
	n := 0
	for _, keys := range sent {
		if anyIn(keys, sense) {
			n++
		}
	}
	return n
}

// rankSenses reorders the senses of each entry, and the entries within each group of equal standing
// (the entries up to split are the matching ones, the rest the others), by overlap with the sentence.
// target is the key of the word that was looked up; it never counts as overlap.
func (s *Store) rankSenses(ctx context.Context, entries []Entry, split int, ts *taggedSentence, target string) {
	if ts == nil {
		return
	}
	total := 0
	for _, e := range entries {
		total += len(e.Senses)
	}
	if total < 2 {
		return
	}
	cache := map[string][]string{}
	skip := map[string]bool{target: true}
	for _, k := range s.lemmaKeys(ctx, target, cache) {
		skip[k] = true
	}
	for _, e := range entries {
		skip[Normalize(e.Word)] = true
	}
	// The content words of the sentence, as sets of keys (word and lemmas).
	var sent [][]string
	for i, tk := range ts.toks {
		tag := ""
		if ts.tags != nil {
			tag = ts.tags[i]
		}
		keys := s.sentenceKeys(ctx, tk.Text, tag, cache)
		if keys == nil || anyIn(keys, skip) {
			continue
		}
		sent = append(sent, keys)
	}
	if len(sent) == 0 {
		return
	}
	score := func(sn Sense) int { return overlap(sent, s.senseKeys(ctx, sn.Gloss, sn.Example, cache)) }
	best := make([]int, len(entries))
	for i := range entries {
		sc := make([]int, len(entries[i].Senses))
		for j, sn := range entries[i].Senses {
			sc[j] = score(sn)
			best[i] = max(best[i], sc[j])
		}
		idx := make([]int, len(sc))
		for j := range idx {
			idx[j] = j
		}
		sort.SliceStable(idx, func(a, b int) bool { return sc[idx[a]] > sc[idx[b]] })
		sorted := make([]Sense, len(idx))
		for j, k := range idx {
			sorted[j] = entries[i].Senses[k]
		}
		entries[i].Senses = sorted
	}
	// Entries: only inside their group, so that the tagger's choice is not overruled.
	for _, grp := range [][2]int{{0, split}, {split, len(entries)}} {
		part := entries[grp[0]:grp[1]]
		bs := best[grp[0]:grp[1]]
		idx := make([]int, len(part))
		for j := range idx {
			idx[j] = j
		}
		sort.SliceStable(idx, func(a, b int) bool { return bs[idx[a]] > bs[idx[b]] })
		sorted := make([]Entry, len(part))
		for j, k := range idx {
			sorted[j] = part[k]
		}
		copy(part, sorted)
	}
}

func anyIn(keys []string, set map[string]bool) bool {
	for _, k := range keys {
		if set[k] {
			return true
		}
	}
	return false
}
