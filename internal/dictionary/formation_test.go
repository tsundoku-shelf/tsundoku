package dictionary

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// formationStore imports a fixture dump and adds frequencies and a hint for every headword.
func formationStore(t *testing.T, lang string, zipf map[string]float64) *Store {
	t.Helper()
	f, err := os.Open("testdata/formation_" + lang + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dest := filepath.Join(t.TempDir(), lang+".db")
	if _, err := Import(context.Background(), f, lang, dest, "t", nil); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dest)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE freq (word_norm TEXT PRIMARY KEY, zipf REAL NOT NULL) WITHOUT ROWID`,
		`CREATE TABLE hints (word_norm TEXT PRIMARY KEY, hint TEXT NOT NULL) WITHOUT ROWID`,
		`INSERT INTO hints SELECT DISTINCT word_norm, 'a hint' FROM entries`,
		`INSERT OR REPLACE INTO meta (key, value) VALUES ('hints', '4')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for w, z := range zipf {
		if _, err := db.Exec(`INSERT INTO freq VALUES (?, ?)`, w, z); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := OpenStore(lang, dest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestGermanFormationPatterns(t *testing.T) {
	for _, c := range []struct {
		text    string
		parts   []string
		affixes []string
	}{
		{"Determinativkompositum aus den Substantiven Spirale und Arm", []string{"Spirale", "Arm"}, nil},
		{"Determinativkompositum aus dem Adjektiv klein und dem Substantiv Haus mit dem Fugenelement -s", []string{"klein", "Haus"}, nil},
		{"Kompositum aus Regen und Mantel", []string{"Regen", "Mantel"}, nil},
		{"zusammengesetzt aus Haus und Tür", []string{"Haus", "Tür"}, nil},
		{"Ableitung zum Verb erforschen mit dem Derivatem un-", []string{"erforschen"}, []string{"un"}},
		{"Ableitung (Derivation) zum Substantiv Nagel", []string{"Nagel"}, nil},
		{"Ableitung vom Adjektiv freundlich mit dem Suffix -keit", []string{"freundlich"}, []string{"keit"}},
		{"Ableitung zum Stamm des Verbs retten mit dem Derivatem -er", []string{"retten"}, []string{"er"}},
		{"Ableitung zu brechen mit dem Derivatem (Ableitungsmorphem) zer-", []string{"brechen"}, []string{"zer"}},
		{"Derivation (Ableitung) des Adjektivs erforscht mit dem Derivatem (Präfix) un-", []string{"erforscht"}, []string{"un"}},
		{"Determinativkompositum (Zusammensetzung) von Substantiv Straße, Fugenelement -n und Substantiv Bahn", []string{"Straße", "Bahn"}, nil},
		{"Determinativkompositum, zusammengesetzt aus dem Stamm des Verbs klären und dem Nomen Schlamm", []string{"klären", "Schlamm"}, nil},
		{"gebildet aus der Partikel ab als Verbzusatz und dem Verb brechen", []string{"brechen"}, []string{"ab"}},
		{"Kompositum aus der lateinischen Präposition super ^(→ la) sowie dem Substantiv Phylum", nil, nil},
		{"Konversion des Verbs laufen", []string{"laufen"}, nil},
		{"mittelhochdeutsch drollich", nil, nil},
	} {
		var parts, affixes []string
		for _, f := range germanFormations(c.text) {
			parts = append(parts, f.parts...)
			affixes = append(affixes, f.affixes...)
		}
		if !reflect.DeepEqual(parts, c.parts) || !reflect.DeepEqual(affixes, c.affixes) {
			t.Errorf("%q: parts %v affixes %v, want %v %v", c.text, parts, affixes, c.parts, c.affixes)
		}
	}
}

func TestEnglishFormationTemplates(t *testing.T) {
	mk := func(name string, args ...string) recTemplate {
		m := map[string]json.RawMessage{"1": raw("en")}
		for i, a := range args {
			m[string(rune('2'+i))] = raw(a)
		}
		return recTemplate{Name: name, Args: m}
	}
	for _, c := range []struct {
		tpl     recTemplate
		parts   []string
		affixes []string
	}{
		{mk("compound", "rain", "coat"), []string{"rain", "coat"}, nil},
		{mk("prefix", "un", "happy"), []string{"happy"}, []string{"un"}},
		{mk("suffix", "happy", "ness"), []string{"happy"}, []string{"ness"}},
		{mk("af", "un-", "happy", "-ness"), []string{"happy"}, []string{"un", "ness"}},
		{mk("confix", "en", "light", "en"), []string{"light"}, []string{"en", "en"}},
		{mk("surf", "book", "shelf"), []string{"book", "shelf"}, nil},
		{mk("affix", "fr:foo", "bar"), nil, nil},
	} {
		var parts, affixes []string
		for _, f := range englishFormations([]recTemplate{c.tpl}, "en") {
			parts = append(parts, f.parts...)
			affixes = append(affixes, f.affixes...)
		}
		if !reflect.DeepEqual(parts, c.parts) || !reflect.DeepEqual(affixes, c.affixes) {
			t.Errorf("%s: parts %v affixes %v, want %v %v", c.tpl.Name, parts, affixes, c.parts, c.affixes)
		}
	}
}

func TestImportStoresParts(t *testing.T) {
	s := formationStore(t, "de", nil)
	got := s.formations(context.Background(), "unerforscht")
	if len(got) != 1 || !reflect.DeepEqual(got[0].parts, []string{"erforschen"}) || !reflect.DeepEqual(got[0].affixes, []string{"un"}) {
		t.Errorf("parts of unerforscht: %+v", got)
	}
	// An entry that only describes a grammatical form becomes a form of its lemma, with no entry of its own.
	if s.has(context.Background(), "balancierend") == false {
		t.Error("balancierend unknown")
	}
	es, _ := s.entries(context.Background(), "balancierend")
	if len(es) != 0 {
		t.Errorf("participle kept as entry: %+v", es)
	}
	ls, _ := s.lemmas(context.Background(), "balancierend")
	if len(ls) != 1 || ls[0].lemma != "balancieren" {
		t.Errorf("lemmas of balancierend: %+v", ls)
	}
}

var deZipf = map[string]float64{
	"drollig": 2.6, "odem": 1.9, "kleinod": 2.2, "unerforscht": 1.8, "unerforschten": 1.7, "erforschen": 3.4, "forschen": 3.9,
	"spirale": 3.3, "arm": 4.6, "spiralarm": 1.2, "spiralarms": 1.0, "nageln": 2.8, "nagel": 4.2, "genagelt": 2.3,
	"lichtstrahl": 2.4, "licht": 4.8, "strahl": 3.9, "hyäne": 2.4, "balancieren": 3.4, "balancierend": 2.5,
	"spiralnebel": 1.5, "nebel": 4.4, "hämmern": 2.7, "hammer": 4.1, "regenmantel": 2.8, "regen": 4.6, "mantel": 4.2, "freundlichkeit": 2.9, "freundlich": 4.6, "klein": 5.4,
}

func TestEffectiveDifficultyFromWordFormation(t *testing.T) {
	de := formationStore(t, "de", deZipf)
	en := formationStore(t, "en", map[string]float64{
		"raincoat": 2.9, "rain": 4.5, "coat": 4.4, "unhappiness": 2.2, "unhappy": 3.6, "happy": 5.0, "bajillion": 1.5,
		"bookshelf": 2.7, "book": 5.5, "shelf": 3.5,
	})
	ctx := context.Background()
	for _, c := range []struct {
		s     *Store
		word  string
		level int
		want  bool
	}{
		// easy for a reader at every level
		{de, "unerforschten", 1, false}, {de, "unerforschten", 2, false},
		{de, "Spiralarms", 1, false}, {de, "Spiralarms", 2, false},
		{de, "genagelt", 1, false}, {de, "genagelt", 2, false},
		{de, "Spiralnebel", 2, false}, {de, "hämmern", 2, false}, // guessed: Spiral(e)+Nebel, Hammer+n
		{de, "Lichtstrahl", 1, false}, {de, "Lichtstrahl", 2, false},
		{de, "Regenmantel", 2, false}, {de, "Freundlichkeit", 2, false},
		{en, "raincoat", 1, false}, {en, "raincoat", 2, false},
		{en, "unhappiness", 1, false}, {en, "unhappiness", 2, false},
		{en, "bookshelf", 2, false}, // shelf 3.5 is common enough for word formation data
		// opaque and rare
		{de, "drollig", 2, true}, {de, "drollig", 1, false}, // 2.6 is not rare enough for level 1
		{de, "Odem", 1, true}, {de, "Odem", 2, true},
		{de, "Kleinod", 1, true}, {de, "Kleinod", 2, true}, // "ōt" is no known part
		{en, "bajillion", 1, true}, {en, "bajillion", 2, true},
		// not a lemma's hint, the lemma's difficulty counts
		{de, "balancierend", 2, false},
	} {
		h, err := c.s.Hints(ctx, []string{c.word}, c.level)
		if err != nil {
			t.Fatal(err)
		}
		if _, got := h[c.word]; got != c.want {
			t.Errorf("%s level %d: hinted %v, want %v (easy %.2f)", c.word, c.level, got, c.want, c.s.easyZipf(ctx, Normalize(c.word)))
		}
	}
	// The parts also work without the guessed splits: lower threshold than the guesses (3.3 vs 4.0).
	if z := de.easyZipf(ctx, "spiralarm"); z < 2.99 || z > 3.01 {
		t.Errorf("spiralarm effective zipf %v, want 3.0", z)
	}
	// The family of erforschen reaches forschen: unerforscht = 3.9 - 0.3.
	if z := de.easyZipf(ctx, "unerforscht"); z < 3.59 || z > 3.61 {
		t.Errorf("unerforscht effective zipf %v, want 3.6", z)
	}
	// genagelt -> nageln <- Nagel through the lemma.
	if z := de.easyZipf(ctx, "nageln"); z < 3.89 || z > 3.91 {
		t.Errorf("nageln effective zipf %v, want 3.9", z)
	}
}

func raw(s string) json.RawMessage { b, _ := json.Marshal(s); return b }

// TestRealGermanFormations reads a real dewiktionary dump (TSUNDOKU_TEST_DE_DUMP, gzipped JSONL) and
// reports how many entries get an analysis. Skipped without it.
func TestRealGermanFormations(t *testing.T) {
	path := os.Getenv("TSUNDOKU_TEST_DE_DUMP")
	if path == "" {
		t.Skip("no dump")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(gz)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	n, got := 0, 0
	shown := 0
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.Contains(line, []byte(`"lang_code": "de"`)) || !bytes.Contains(line, []byte("etymology_texts")) {
			continue
		}
		var rc rec
		if json.Unmarshal(line, &rc) != nil || rc.LangCode != "de" {
			continue
		}
		n++
		fs := formationsOf(&rc, "de")
		if len(fs) > 0 {
			got++
			if shown < 60 && n%350 == 0 {
				shown++
				t.Logf("%s | %.110s => %+v", rc.Word, strings.Join(rc.EtymologyTexts, " "), fs)
			}
		}
	}
	t.Logf("%d entries with etymology, %d with word formation", n, got)
}

func TestGrammarGlossIsNoHintSource(t *testing.T) {
	rc := &rec{Senses: []struct {
		Glosses  []string `json:"glosses"`
		Tags     []string `json:"tags"`
		Examples []struct {
			Text string `json:"text"`
		} `json:"examples"`
		FormOf []struct {
			Word string `json:"word"`
		} `json:"form_of"`
		Synonyms []struct {
			Word string `json:"word"`
		} `json:"synonyms"`
		Translations []recTranslation `json:"translations"`
	}{{Glosses: []string{"Hilfsverb haben:"}}, {Glosses: []string{"etwas im Gleichgewicht halten"}}}}
	if g, _ := hintSource(rc); g != "etwas im Gleichgewicht halten" {
		t.Errorf("gloss %q", g)
	}
}
