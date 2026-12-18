package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDictionaryAPI(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password","role":"reader"}`, http.StatusCreated)
	reader := ts.login("reader", "reader password")
	anon := ts.client()
	abs, _ := filepath.Abs("../dictionary/testdata/de.jsonl")
	ts.dictURLs["de"] = "file://" + abs

	// Signed-in users only.
	anon.mustDo("GET", "/api/v1/dictionaries", "", http.StatusUnauthorized)
	anon.mustDo("GET", "/api/v1/dictionary/lookup?lang=de&word=ging", "", http.StatusUnauthorized)

	// Not installed: a distinct error code.
	rec := reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=de&word=ging", "", http.StatusNotFound)
	var e map[string]string
	json.Unmarshal(rec.Body.Bytes(), &e)
	if e["code"] != "not_installed" {
		t.Errorf("error %v", e)
	}
	reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=xx&word=a", "", http.StatusBadRequest)
	reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=de", "", http.StatusBadRequest)

	rec = reader.mustDo("GET", "/api/v1/dictionaries", "", http.StatusOK)
	var list struct {
		Dictionaries []struct{ Lang, State string }
	}
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Dictionaries) != 2 || list.Dictionaries[0].Lang != "de" || list.Dictionaries[0].State != "not_installed" {
		t.Errorf("list %s", rec.Body)
	}

	// The automatic update setting: everybody sees it, only admins change it.
	var set struct {
		AutoUpdate bool `json:"auto_update"`
	}
	json.Unmarshal(rec.Body.Bytes(), &set)
	if !set.AutoUpdate {
		t.Errorf("auto update should default to on: %s", rec.Body)
	}
	reader.mustDo("PUT", "/api/v1/dictionaries/settings", `{"auto_update":false}`, http.StatusForbidden)
	admin.mustDo("PUT", "/api/v1/dictionaries/settings", `{}`, http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/dictionaries/settings", `{"auto_update":false}`, http.StatusOK)
	rec = reader.mustDo("GET", "/api/v1/dictionaries", "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"auto_update":false`) {
		t.Errorf("setting not stored: %s", rec.Body)
	}

	// Only admins manage dictionaries.
	reader.mustDo("POST", "/api/v1/dictionaries/de/install", "", http.StatusForbidden)
	reader.mustDo("POST", "/api/v1/dictionaries/de/cancel", "", http.StatusForbidden)
	reader.mustDo("DELETE", "/api/v1/dictionaries/de", "", http.StatusForbidden)
	admin.mustDo("POST", "/api/v1/dictionaries/xx/install", "", http.StatusBadRequest)
	admin.mustDo("POST", "/api/v1/dictionaries/de/cancel", "", http.StatusConflict)

	admin.mustDo("POST", "/api/v1/dictionaries/de/install", "", http.StatusAccepted)
	for i := 0; ; i++ {
		rec = reader.mustDo("GET", "/api/v1/dictionaries", "", http.StatusOK)
		json.Unmarshal(rec.Body.Bytes(), &list)
		if list.Dictionaries[0].State == "installed" {
			break
		}
		if i > 500 {
			t.Fatalf("not installed: %s", rec.Body)
		}
		time.Sleep(10 * time.Millisecond)
	}

	rec = reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=de&word=%E2%80%9Eging%E2%80%9C&sentence=Er+ging.", "", http.StatusOK)
	var res struct {
		Found  bool
		Word   string
		FormOf *struct{ Lemma string } `json:"form_of"`
	}
	json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.Found || res.Word != "gehen" || res.FormOf == nil || res.FormOf.Lemma != "gehen" {
		t.Errorf("lookup %s", rec.Body)
	}
	rec = reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=de&word=Zzzzq", "", http.StatusOK)
	json.Unmarshal(rec.Body.Bytes(), &res)
	if res.Found {
		t.Errorf("unknown word: %s", rec.Body)
	}

	// Word hints.
	rec = reader.mustDo("POST", "/api/v1/dictionary/hints", `{"lang":"de","words":["Obdach","Hund","Dampfschiffe"],"level":4}`, http.StatusOK)
	var hr struct{ Hints map[string]string }
	json.Unmarshal(rec.Body.Bytes(), &hr)
	if len(hr.Hints) != 2 || hr.Hints["Obdach"] != "Unterkunft" || hr.Hints["Dampfschiffe"] == "" {
		t.Errorf("hints %s", rec.Body)
	}
	reader.mustDo("POST", "/api/v1/dictionary/hints", `{"lang":"de","words":["Obdach"],"level":0}`, http.StatusBadRequest)
	reader.mustDo("POST", "/api/v1/dictionary/hints", `{"lang":"de","words":["Obdach"],"level":6}`, http.StatusBadRequest)
	reader.mustDo("POST", "/api/v1/dictionary/hints", `{"lang":"xx","words":["a"],"level":2}`, http.StatusBadRequest)
	reader.mustDo("POST", "/api/v1/dictionary/hints", `nope`, http.StatusBadRequest)
	big := `{"lang":"de","level":2,"words":[` + strings.Repeat(`"a",`, 2000) + `"a"]}`
	reader.mustDo("POST", "/api/v1/dictionary/hints", big, http.StatusBadRequest)
	anon.mustDo("POST", "/api/v1/dictionary/hints", `{"lang":"de","words":["Obdach"],"level":2}`, http.StatusUnauthorized)

	// Hints for sentences: by position [sentence, token, hint]; punctuation is context only.
	rec = reader.mustDo("POST", "/api/v1/dictionary/hints", `{"lang":"de","level":2,"sentences":[["Das","Obdach","war","kalt","."],[],["„","Hund","“","Obdach","."]]}`, http.StatusOK)
	var pr struct{ Hints [][3]any }
	json.Unmarshal(rec.Body.Bytes(), &pr)
	if len(pr.Hints) != 2 || pr.Hints[0] != [3]any{0.0, 1.0, "Unterkunft"} || pr.Hints[1] != [3]any{2.0, 3.0, "Unterkunft"} {
		t.Errorf("positional hints %s", rec.Body)
	}
	rec = reader.mustDo("POST", "/api/v1/dictionary/hints", `{"lang":"de","level":2,"sentences":[]}`, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"hints":[]`) {
		t.Errorf("empty %s", rec.Body)
	}
	reader.mustDo("POST", "/api/v1/dictionary/hints", `{"lang":"de","level":9,"sentences":[["a"]]}`, http.StatusBadRequest)
	reader.mustDo("POST", "/api/v1/dictionary/hints", `{"lang":"xx","level":2,"sentences":[["a"]]}`, http.StatusBadRequest)
	manyTokens := `{"lang":"de","level":2,"sentences":[[` + strings.Repeat(`"a",`, 20000) + `"a"]]}`
	reader.mustDo("POST", "/api/v1/dictionary/hints", manyTokens, http.StatusBadRequest)
	anon.mustDo("POST", "/api/v1/dictionary/hints", `{"lang":"de","level":2,"sentences":[["Obdach"]]}`, http.StatusUnauthorized)

	// Look-up with the position of the word in its sentence.
	rec = reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=de&word=ging&sentence=Er+ging+heim.&offset=3", "", http.StatusOK)
	json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.Found || res.Word != "gehen" {
		t.Errorf("lookup with offset %s", rec.Body)
	}
	reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=de&word=ging&sentence=Er+ging.&offset=x", "", http.StatusBadRequest)
	reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=de&word=ging&sentence=Er+ging.&offset=-2", "", http.StatusBadRequest)

	// Translations: English words into German need only the German dictionary for the card.
	rec = reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=en&target=de&word=go", "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"translations":[{"pos":"verb","glosses":["gehen, fahren"`) || !strings.Contains(rec.Body.String(), "de.wiktionary.org") {
		t.Errorf("translation %s", rec.Body)
	}
	reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=de&target=en&word=gehen", "", http.StatusNotFound)
	reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=de&target=de&word=gehen", "", http.StatusBadRequest)

	admin.mustDo("DELETE", "/api/v1/dictionaries/de", "", http.StatusNoContent)
	reader.mustDo("GET", "/api/v1/dictionary/lookup?lang=de&word=ging", "", http.StatusNotFound)
	rec = reader.mustDo("POST", "/api/v1/dictionary/hints", `{"lang":"de","words":["Obdach"],"level":2}`, http.StatusNotFound)
	json.Unmarshal(rec.Body.Bytes(), &e)
	if e["code"] != "not_installed" {
		t.Errorf("error %v", e)
	}
}
