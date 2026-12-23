# Dictionary

The reader can explain words, like on a Kindle: pick a word in an EPUB and a card shows its meaning. The
dictionaries are **offline**: an admin installs one per language, and lookups never leave the server.
Look-up on demand is described first; [word hints](#word-hints) show short explanations above rare words without a tap,
and [translations](#translations) between English and German appear in the card. Hints are always in the language of the book.

## Gestures

| Where | Gesture |
|---|---|
| Desktop, paged or scrolled | double-click a word |
| Touch screen, pen | press and hold a word (about 450 ms; moving more than 8 px, or dragging to turn the page, cancels it) |

A single tap or click keeps its meaning (turn the page, show the bars, follow a link). With a mouse, a click on a
word in the page-turning zones waits about 0.3 s for a possible second click, so that a double-click does not
turn two pages.

The word is highlighted while its card is open. The card is a popover above or below the word (it flips to stay on
screen), and a bottom sheet on screens up to 600 px wide (drag it down to close). It closes on a tap outside, on
`Esc`, and when the page turns or the text reflows. It shows the headword, part of speech, a note if the word is an
inflected form ("Form of gehen") or a compound ("Donau + dampf + schiff"), the first three numbered meanings with
a "more" button, and the attribution.

The language is the book's (`dc:language`, `de-DE` becomes `de`), or the interface language if the book has none.
If the dictionary for it is not installed the card says so; admins get a link to the settings.

## Installing

Admin menu, **Dictionaries**: German and English can be installed, cancelled while running, reinstalled and removed.
The page shows download progress (bytes, when the server tells the size), imported entries, and afterwards entries,
size on disk, source and date. Installing downloads the [word hint annotations](#sources-and-licence) first (small, so
that an unreachable file fails early), then the dictionary itself, then the word frequency list, and builds the
[word hints](#word-hints). Only one installation runs per language, and a failed one (also a failed annotation or
frequency download) keeps the previous dictionary. A dictionary installed
before word hints existed keeps working for look-ups until it is [reinstalled](#reinstall), which happens
automatically after an update (see below). The same goes for [translations](#translations): installing German also
enables English to German, installing English German to English.

## Sources and licence

The dictionaries are built from [Wiktionary](https://www.wiktionary.org/) as extracted by
[Wiktextract](https://github.com/tatuylonen/wiktextract) and published by [kaikki.org](https://kaikki.org/):

| Language | Default source |
|---|---|
| German (`de`) | `https://kaikki.org/dewiktionary/raw-wiktextract-data.jsonl.gz` (German Wiktionary, about 300 MB) |
| English (`en`) | `https://kaikki.org/dictionary/raw-wiktextract-data.jsonl.gz` (English Wiktionary, all languages, about 2.9 GB; only `lang_code` `en` is kept for the dictionary, `de` for translations) |

The URLs are constants in `internal/dictionary/doc.go`. Override them with `TSUNDOKU_DICTIONARY_URL_DE` and
`TSUNDOKU_DICTIONARY_URL_EN` (an `http(s)://` URL or a `file://` path of a JSONL dump, gzipped or not), e.g. to use a
mirror or a local copy.

Wiktionary content is available under **CC BY-SA 4.0** (and GFDL). Every card links to the Wiktionary page of the
word, and the settings page repeats the notice: "Wiktionary (via kaikki.org / wiktextract), CC BY-SA 4.0".

How common a word is comes from [wordfreq](https://github.com/rspeer/wordfreq) by Robyn Speer (the `large` lists; data
licence **CC BY-SA 4.0**, built from Wikipedia, subtitles, news, books, web text, Reddit and others; see the project
for details). The settings page names it next to the source of each language:

| Language | Default frequency list |
|---|---|
| German | `https://raw.githubusercontent.com/rspeer/wordfreq/master/wordfreq/data/large_de.msgpack.gz` (3.6 MB) |
| English | `https://raw.githubusercontent.com/rspeer/wordfreq/master/wordfreq/data/large_en.msgpack.gz` (1.5 MB) |

Override them with `TSUNDOKU_WORDFREQ_URL_DE` and `TSUNDOKU_WORDFREQ_URL_EN` (`http(s)://` or `file://` path of a
gzipped wordfreq `.msgpack.gz` file). The list is a gzipped msgpack file in wordfreq's "cBpack" format: the n-th list
after the header holds the words of frequency -(n-1) centibels, which is Zipf value 9 - (n-1)/100 (Zipf is log10 of
the frequency per billion words: 3 is one word in a million, 5 one in 10,000). The server reads it with a small
decoder of its own.

The **word hint annotations** give single Wiktionary senses a difficulty level and a short hint
([tsundoku-dictionaries](https://github.com/tsundoku-shelf/tsundoku-dictionaries), licence **CC BY-SA 4.0**). They were
precomputed once with language models (Claude Haiku and Claude Sonnet) from Wiktionary glosses and are shipped as data; nothing is sent
anywhere at run time.

| Language | Default annotation file |
|---|---|
| German | `https://github.com/tsundoku-shelf/tsundoku-dictionaries/releases/download/v1/hints-de.jsonl.gz` |
| English | `https://github.com/tsundoku-shelf/tsundoku-dictionaries/releases/download/v1/hints-en.jsonl.gz` |

Override them with `TSUNDOKU_HINTS_URL_DE` and `TSUNDOKU_HINTS_URL_EN` (`http(s)://` or `file://` path, gzipped or
not). The format is JSONL with one line per sense:

```json
{"key":"943d921dbad052a5","word":"...","pos":"noun","level":1,"hint":"whisper"}
```

`level` is 1 to 5, or `null` for a sense that is never hinted. `key` is the first 16 hex digits of
`sha1(lang|word|pos|gloss)` with `word`, `pos` and `gloss` as stored in `entries` (the gloss shortened as stored, with
its whitespace collapsed). Unknown fields and lines without `key` (a header such as `{"format":1}`) are ignored, as are
unusable lines (another level, a hint of more than 60 bytes, a line of more than 64 KB). The installation fails if the
file cannot be downloaded, holds no annotation or is larger than 128 MB uncompressed. Its source is kept in `meta`
(`annotations_source`).

The part-of-speech tagger (see [Context](#context-part-of-speech-tagging-and-sense-ranking)) is trained from
[UD German-GSD](https://github.com/UniversalDependencies/UD_German-GSD) and
[UD English-EWT](https://github.com/UniversalDependencies/UD_English-EWT) of
[Universal Dependencies](https://universaldependencies.org/), both **CC BY-SA 4.0**. The small models derived from them are part
of the repository (`internal/dictionary/postag/models/`, with a `NOTICE.md`); the treebanks themselves are not.
UD German-HDT is deliberately not used (its text is for academic use only).

## Storage

One SQLite file per language: `<data dir>/dictionaries/<lang>.db`, next to a small `<lang>.json` with the status.
The main database is not touched.

- `entries(id, word, word_norm, pos, senses_json)`: headword as written (German nouns are capitalised), the
  normalised key, part of speech and up to 8 short meanings (the first three with an example, tags).
- `forms(form_norm, lemma_norm, tags)`: inflected form to lemma.
- `freq(word_norm, zipf)`: the Zipf value of every word of the wordfreq list (normalised the same way).
- `hints(word_norm, hint)`: the hint of a headword made by the rules, see below.
- `sense_hints(word_norm, ord, entry_id, sense, word, pos, level, hint)`: the annotated senses of a headword, the
  primary one of each entry first. `sense` is the index into `entries.senses_json`, `level` is `NULL` for "never".
- `parts(word_norm, part_norm, kind, grp)`: word formation of a headword from Wiktionary, see
  [Word formation](#word-formation). `kind` is `part` or `affix`, `grp` numbers the alternative analyses.
- `trans(src_lang, tgt_lang, word_norm, pos, glosses_json)`: words of the
  other language with their glosses in this one, see [Translations](#translations).
- `meta(key, value)`.

The importer streams the dump (gzip is detected), keeps records of the language, and skips redirects and records
without word, part of speech or meanings. Entries that only say "form of X" become `forms` rows, and so does every
`forms[].form` of a normal entry (German articles stripped, table markers and multi-word forms skipped); phrases are
not stored as headwords because only single words can be tapped. Obsolete and archaic meanings are dropped when others
exist. The file is built under a temporary name and renamed when complete, indexes are created after loading. Expect
a few minutes for German and considerably longer for English.

## Lookup

A word is normalised (Unicode NFC, quotes and punctuation around it removed, soft hyphens removed, lowercase), then
looked up as headword, then through `forms`. If that fails, English tries suffix rules (`walked`, `cities`,
`stopping`), and German splits compounds: the longest known tail is shown (`Donaudampfschiff` shows `Dampfschiff`
with the parts `donau`, `dampf`, `schiff`; Fugen letters such as `-s-` and `-en-` are handled).

## Word hints

Like Kindle's Word Wise: with **Word hints** on, rare words in the text get a short explanation in small type above
them. Everything is offline and there is no user-supplied dictionary; the only use of a language model was making the
[annotations](#sources-and-licence) beforehand. In a book's reader settings (EPUB and
the other reflowable formats), next to hyphenation:

- **Word hints** (off by default): on or off.
- **Hint level** 1 to 5 (default 2, "Few" to "Many"): how many words get one.

Both are settings like the others and can be set for all books, a series or one book. The switch is disabled with
a note while the dictionary of the book's language is not installed (or was installed before hints existed).
The language is the book's, as for look-ups.

Hints come from two sources. [Annotated senses](#annotations) carry their own level: **1** is the hardest, **5** the
easiest thing still worth explaining, and the reader's level shows every sense whose level is at most that number.
Everything without annotation follows the rules, where the level is a frequency limit:

| Level | Words rarer than (Zipf) | Roughly |
|---|---|---|
| 1 | 2.3 | only genuinely hard words (about one in 2 million or rarer) |
| 2 | 3.0 | rare words (one in a million or rarer) |
| 3 | 3.4 | fairly rare words |
| 4 | 3.7 | many words |
| 5 | 4.0 | most uncommon words (one in 100,000 or rarer) |

The numbers are `HintLevels` in `internal/dictionary/hints.go`. Words that are not in the frequency list at all
(Zipf below 1) are hinted only if they have a hint and at least four letters.

### Annotations

For every entry (names are skipped) the importer looks at the senses that were annotated: the first four in stored
order whose gloss is not empty, does not start like a grammar or variant note ("plural of", "Abkürzung", ...), does not
contain "Abkürzung" or "abbreviation" (English also "spelling of", "form of", "misspelling"), does not end in ":" and
holds no grammar term. Of these, senses tagged vulgar, slur, derogatory, offensive, ethnic-slur or misspelling are never
used, and obsolete, archaic, dialectal, regional, dated or nonstandard ones come after the plain ones. The first that
remains is the **primary sense**. If it has no annotation, the entry counts as not annotated and the rules apply;
otherwise it and the other annotated ones are stored. A hint that is just the word itself becomes "never".

While reading, the reading of a word is chosen [as below](#frequencies-and-ambiguous-words) (part of speech, then the
most common one). In a dictionary with annotations every headword of the dictionary is a reading, also one without any
hint, so that a common word is not explained as a rare word it happens to be a form of.

**How hard a word is** is decided over all annotated senses it could have (every entry and part of speech of the word and
of the lemmas it is a form of; for a lower-case English word without the capitalised headwords): a word is only as hard as
its easiest sense. If any of them is "never", there is no hint at all. Otherwise the highest of their levels counts, and
the hint is shown if it is at most the reader's level.

If the winning reading has annotated senses (of an entry with the tagged part of speech; if the word has no entry of that
part of speech, of any), they replace the rules: the hint is that of the primary sense of the first such entry. Neither
the level's frequency limit, the effective difficulty nor the minimum length of unknown words applies. There is no hint:

- if the word or the winning lemma has a Zipf value of **4.6** or more (`maxAnnotatedZipf`);
- if the word has a Zipf value of 3.0 or more and also an entry as a function word (preposition, postposition,
  contraction, conjunction, pronoun, determiner, article, numeral or interjection);
- if another reading within 0.5 Zipf has a different (primary) hint;
- English: if the word starts with a capital and also has a name entry ("Sally" is not a willow), or is tagged as a
  proper noun (PROPN), so that names in novels are not explained. A lower-case word never means a capitalised headword
  ("fritz" is not "Fritz");
- German: if the word is tagged PROPN and also has a name entry; otherwise it counts as a noun.

**Context:** if the entry has other annotated senses with a different hint, the content words of the sentence (at most
50 tokens on each side) are compared with the gloss and example of each, as in
[sense ranking](#ranking-the-senses-simplified-lesk). Another sense replaces the primary one only if at least two words
of the sentence occur in it, and more than in the primary one. This only chooses the text of the hint, not whether there
is one. The words-only request has no sentence and uses the primary sense.

While installing, the level of an English annotation is raised for common words (`calibratedLevel` in `annotations.go`):
Zipf 4.0 or more gives at least level 4, 3.5 at least 3, 3.0 at least 2. The English Wiktionary splits words into far
more senses than the German one and the model gave level 1 to 43 % of them (German 12 %), also for words every reader
has seen. German levels are kept.

### Effective difficulty

Rarity alone is not difficulty: "raincoat", "Spiralarm" or "unerforscht" are rare but made of easy words. A word
below the level's threshold is therefore compared with an **effective frequency** instead
(`internal/dictionary/effective.go`): the highest of its own Zipf value and

1. **Word formation from Wiktionary** (reliable, see [Word formation](#word-formation)): if a word has an analysis
   whose parts (affixes do not count, they need no frequency) all have a family frequency of at least **3.3**, the word
   is as easy as the least common part minus **0.3**. The **family frequency** of a part is the highest Zipf value of the
   part, its lemmas and all inflected forms of them, and, once more, of the family of its base if it is itself derived
   from a single word: "erforschen" counts with "erforscht" and "forschen" (3.9), "nageln" with "Nagel". Examples:
   unerforscht = erforschen + un- gives 3.9 - 0.3 = 3.6; Spiralarm = Spirale (3.3) + Arm gives 3.0; genagelt is a
   form of nageln, which is derived from Nagel (4.2), gives 3.9.
2. **Guessed morphology** (the fallback for words without formation data, such as "Spiralarm" or "nageln", which have
   no etymology in the German Wiktionary, and the only source in dictionaries installed before parts existed). A
   *strict* guess uses the rules below. A *relaxed* guess uses the same splits, but parts of at least three letters whose
   family frequency is at least 3.3, minus 0.3 (the German first part may lose its final -e: Spiral|arm from Spirale;
   German verbs on -eln/-ern also count as derived from the noun without the -n: nageln from Nagel). The higher result
   wins. The strict rules:
   - a **transparent compound**: the lowest Zipf value of its parts minus 0.5. The word splits into parts of at least
     three letters that are dictionary headwords (or forms) with Zipf of at least 4.0 ("rain|coat", "book|shelf"; German
     also with a Fugen letter, "Regen|mantel", "Arbeit|s|zimmer", up to three parts);
   - a **transparent derivation**: the Zipf value of the stem minus 0.5, if the stem is a headword with Zipf of at
     least 4.0. English prefixes un-, re- and suffixes -ness, -less, -ful, -able, -ish, -ly, -er; German un- and -ung,
     -heit, -keit, -lich, -los, -bar, -chen, -lein, -er, -erin. The stem may be spelled differently ("happi" is "happy",
     "runn" is "run", "Häus" is "Haus", "Rett" is "retten"); affixes can be stacked ("unhappiness").

Words whose every sense is tagged idiomatic or figurative are not treated as easy. A compound with its own
unrelated meaning cannot be told apart otherwise, so it is treated as easy too. Inflected forms use the frequency and
the effective frequency of their lemma (the participle "genagelt" is easy through nageln and Nagel). The frequency
list and the headwords are read on every request, so the guessed part also applies to dictionaries installed earlier
(no reinstall needed); the Wiktionary part needs a reinstall. No learner word list is used, as the common ones
(Oxford 3000, English Vocabulary Profile, Goethe, Kelly) are not freely licensed; a free CEFR list could be plugged in
later as another source of easy words.

The thresholds were tightened with this model: level 1 from 2.5 to 2.3 and levels 3 and 4 from 3.5 and 3.75 to 3.4 and 3.7
(table above), and the effect on a real book is below, because a rare word is not necessarily a hard one and level 1 should show only genuinely hard words.

### Word formation

While installing, the importer stores how a headword is formed (`parts`), from the etymology data the dump already has:

- **English** (`etymology_templates`): the templates `compound`/`com`, `affix`/`af`, `prefix`, `suffix`, `confix`,
  `surf` and `blend`; the arguments 2, 3, ... are the parts. Affixes (`un-`, `-ness`, the first part of `prefix`, the last
  of `suffix`, both ends of `confix`) are stored with the hyphens removed and `kind = affix`. Analyses with parts of
  another language (`fr:word`) are dropped.
- **German** (`etymology_text` or `etymology_texts`, the "Herkunft" paragraph; both field names are read), by patterns of
  the stable phrasing:
  - Compounds, if `Kompositum`, `Determinativkompositum`, `Zusammensetzung`, `zusammengesetzt`, `gebildet` or
    `Wortverbindung` stands at the start: the words after it are the parts; articles, word classes ("den Substantiven",
    "dem Stamm des Verbs") and parentheticals are skipped, `Fugenelement X` is skipped, and the text is cut at "mit", "durch",
    ";" and so on. "Determinativkompositum aus den Substantiven Spirale und Arm", "Determinativkompositum (Zusammensetzung)
    von Substantiv Straße, Fugenelement -n und Substantiv Bahn", "gebildet aus der Partikel ab als Verbzusatz und dem Verb
    brechen" (ab is an affix);
  - Derivations, if `Ableitung`, `Derivation`, `Konversion`, `Substantivierung` or `Adjektivierung` stands at the start: the
    last word before "mit" (or the end of the clause) is the base, hyphenated words after it are affixes: "Derivation
    (Ableitung) des Adjektivs erforscht mit dem Derivatem (Präfix) un-", "Ableitung zu brechen mit dem Derivatem zer-",
    "Ableitung vom Verb besitzen".
  - Sentences that mention another language (`^(→ la)` markers, "lateinisch", ...) give no analysis: loanwords have no
    German parts. Of the 132,500 German entries with an etymology in the dump 97,000 yield an analysis; "Partizip"
    pages have no etymology and are forms (below).
- Entries that only describe an inflected form ("Partizip Präsens des Verbs balancieren", "Genitiv Singular von Haus"),
  also when the dump has no `form_of` for them, are stored as forms of their lemma and never as entries, so that they
  never get a hint of their own: the lemma's hint and difficulty are used. A hint that contains a grammar term
  (Hilfsverb, Partizip, Präsens, Plural, Genitiv, auxiliary, participle, ...) is rejected, when building and when reading.

Forms (genagelt to nageln) come from the `forms` table as before. A full German install of the real dump takes about 2
minutes and the file is 470 MB (`parts` holds about 200,000 rows).

Sample ("Per Anhalter durch die Galaxis", German, real dump and wordfreq list): at level 1 nothing is hinted ("unerforschten",
"Spiralarms", "genagelt", "Lichtstrahl", "balancierend" are all easy), at level 2 only "drollig", at level 3 also "Einöden".

### Where the rule hints come from

These rules are the fallback for words and senses without annotation. While installing, each headword (proper names are skipped; of several entries of a word the first that is no name
counts) gets at most one hint of up to 44 bytes and seven words:

1. a synonym (`synonyms` of the senses or of the entry) of one or two words that is clearly more common: its Zipf
   value is at least the word's plus 1 and at least 3. The most common such synonym wins.
2. otherwise the first plain meaning (not an inflected form, not obsolete, archaic, dialectal or vulgar; meanings such
   as "plural of ..." or "abbreviation of ..." are not used), shortened to **a complete phrase or nothing** (never a
   fragment such as "An unspecified" from "An unspecified, absurdly large number (of)."), by `hintFromGloss`
   (`internal/dictionary/hintgloss.go`):
   1. Clean: parentheticals and `[1]` markers are removed anywhere, the gloss is cut at the first `;` or `:`, trailing
      punctuation and a leading article followed by more words (a, an, the, ein, eine, der, die, das, ...) are dropped.
   2. A relative clause is never cut off: "jemand/Person, der/die X" becomes "wer X", "etwas, das X" becomes "was X"
      ("wer jemanden oder etwas rettet"); other glosses with ", der/die/das/wo/who/which/that ..." are used whole if they
      fit, otherwise dropped.
   3. If the whole cleaned text fits and is a complete phrase, it is the hint ("unspecified, absurdly large number",
      "having great weight, size or importance", "tired, exhausted").
   4. Otherwise commas separate a list of alternatives: the leading items that are each a complete phrase and fit are
      used ("tired, exhausted, worn out, spent, ..." becomes "tired, exhausted").
   5. Otherwise the gloss is compressed: the longest complete phrase that fits, from the start, or (nouns) after
      dropping leading adjectives/adverbs, and not ending before an "and"/"or" ("large, heavy, slow-moving animal" from
      "A large, heavy, slow-moving animal of the family ..."; "to delay or linger" is kept with "to").
   6. Otherwise no hint.

   Two rules for German noun glosses (the head noun ends a German noun phrase): a phrase never starts with a
   preposition unless a modifier directly precedes its head noun ("von einer Lichtquelle ausgehender Strahl" is kept
   whole, a bare "in Afrika und Südwestasien" is not), and a long gloss is compressed from the end: the longest complete
   suffix starting at a comma-separated item ("in Afrika und Südwestasien lebendes, hundeähnliches Raubtier" becomes
   "hundeähnliches Raubtier"). In every language a phrase never starts with a preposition ("of a kind" is no hint).

   "Complete" is decided with the part-of-speech tagger (de or en, the language of the dictionary; the gloss is tagged
   as a phrase): the phrase has a head word that suits the entry's part of speech (noun: NOUN/PROPN; verb: VERB/AUX;
   adjective: ADJ, VERB or NOUN, as in "having great weight"; adverb similarly; unknown: any content word), does not
   start with a conjunction and does not end with a determiner, preposition, conjunction, pronoun, auxiliary or
   particle, nor, for a noun, with an adjective or adverb. Without a tagger only a gloss that fits whole is used.
3. otherwise no hint.

A hint that consists only of pronouns, indefinite words and articles ("jemand", "etwas", "someone", "a person",
"eine Person") is rejected, both when building and when reading.

For an inflected form the hint of its lemma is used (`zauderte` shows the hint of `zaudern`).

### Frequencies and ambiguous words

wordfreq preprocesses its words with Python's `str.casefold()` (after NFC), so its list holds `weiss`, `gross` and
`strasse` where our keys keep `ß`. Frequencies are therefore looked up under both the word's key and its casefolded
form (`cases.Fold`, which also maps `ß` to `ss`), the higher value counts. The list itself is stored as wordfreq
has it (this is also what makes installs from before this fix work).

A surface form can have several readings: it is a headword itself and/or a form of one or more lemmas (`weiß` is the
adjective "white" and the first person of `wissen`). The tagger ([below](#context-part-of-speech-tagging-and-sense-ranking))
says which part of speech the word has in its sentence, and the readings are chosen like this:

1. The candidates are the headword entries of the word and the entries of the lemmas it is a form of (`forms`).
   Their parts of speech come from `entries.pos`; the `forms` table needs no extra column, because the lemma's
   entries say what the lemma is.
2. If the part of speech of some candidates matches the tag (see the mapping below), only those stay. If none matches (or
   there is no tagger for the language, or the old words-only request is used) all stay: the behaviour without context.
3. Among the remaining readings, the frequency rules apply: the word is as common as its most common reading (the word's
   own frequency for the headword, the lemma's for a lemma), and a word is only hinted if that is rarer than the level's
   threshold. Only the hint of the most common reading is shown, and if it has none there is none. If another reading with a
   different hint is within 0.5 Zipf of the most common one, there is no hint either: a missing hint is better than a wrong one.

Tags map to the parts of speech of the dumps (English wiktextract names and the German ones the German Wiktionary may use):

| UPOS | Entry `pos` |
|---|---|
| VERB, AUX | verb |
| ADJ | adj, adjective, adjektiv |
| NOUN | noun, substantiv |
| PROPN | name, proper noun, eigenname, noun |
| PRON | pron, pronoun, pronomen |
| DET | det, determiner, article, artikel, pron |
| ADV | adv, adverb |
| ADP | prep, preposition, präposition, postp, contraction |
| CCONJ, SCONJ | conj, conjunction, konjunktion |
| NUM | num, numeral, numerale |
| PART | particle, partikel |
| INTJ | intj, interjection, interjektion |

(`context.go`, `uposToPos`.) "Oh, ich weiß, was man ...": `weiß` is VERB, so only `wissen` counts and the colour is never
shown; "Die Wand ist weiß": ADJ, the colour.

### Reinstall

The hints are built while installing, so the annotations, the better glosses (relative clauses, no pronoun-only hints, complete phrases instead of fragments) need a
reinstall. The frequency lookup and the choice between readings happen when reading, so they also fix a dictionary
installed before. Such a dictionary stores `hints = 1` in `meta`; the current version is 5 (`hintsVersion`; 5 = annotations per sense; 3 = hints are complete phrases or nothing; 4 = word formation `parts`, grammar-form entries are forms, German noun phrases end in their head noun).
`GET /dictionaries` reports it as `hints_outdated: true`. The hints keep working meanwhile (a useless stored "jemand" is simply not shown). The context features (tagging, ranking of
readings and senses) need no new data in the dictionary file: no schema change, no reinstall, and they work for dictionaries
installed before.

#### Automatic updates

A dictionary that needs a reinstall (`updateReason` in `service.go`: no hints, `hints` older than `hintsVersion`, or no
translations) is reinstalled in the background, so a new version that builds the data differently needs no manual step.
A future format change only has to bump `hintsVersion` or extend `updateReason`; `GET /dictionaries` then reports
`update_needed: true` for the language.

- `StartAutoUpdate` runs a check about 10 seconds after the start and then every 24 hours. For each language that needs
  an update and has no running installation it starts a normal installation (marked `automatic`) and waits for it before
  the next language, so only one download and import runs at a time.
- The old dictionary stays usable: the new file is built as `<lang>.db.tmp` and renamed over the old one at the end, and
  the meta file keeps the entries, forms and date of the old file meanwhile. While it runs, the status has `state:
  installing` and `usable: true`, with `hints`, `hints_outdated`, `translations`, `size_bytes` and `installed_at` taken
  from the old file. The reader uses `usable` (falling back to `state == installed`) to decide whether hints and
  translations work.
- A failed automatic update is logged (warning) and not retried before the next check (24 hours) or the next start. One
  that an admin cancelled is not started again until the next start or until the setting is switched off and on.
- The setting is stored in `<data>/dictionaries/settings.json` as `{"auto_update": true}`; a missing file means on.
  Admins change it with the switch "Update automatically" on the Dictionaries page. Switching it on checks right away.
  With it off, the page shows a hint that the dictionary needs a manual reinstall.

### How they are shown

When a section is loaded the reader collects its text a few milliseconds at a time, so that a long chapter does not block
the page (not inside links, code, `pre` or ruby). The text nodes of one block (paragraph, list item, ...) are joined, so a
sentence can run across italics or spans, and cut into sentences and tokens with `Intl.Segmenter`; every token remembers
its DOM range. The sentences are sent in requests of about 3000 tokens (`POST /dictionary/hints`, see [API](#api)), and the
hints of each answer are drawn as it arrives. Answers are remembered per language, level and sentence text while the reader
is open.

They are drawn into the overlay that also carries search highlights and the word highlight of the dictionary card, not
into the book's text. That is deliberate: reading positions (CFIs), search and the double-click or long-press look-up
refer to the book's own document, and wrapping words in `<ruby>` elements would change the element and text offsets
they are computed from. With the overlay a saved position lands on the same page with hints on or off, and tapping a
hinted word looks up the word, not the hint. The hints are muted ink of the current paper, never selectable, and
lines are a little further apart (0.35 more line height) while hints are on, so that they fit between the lines. A hint
that would run into the one next to it on the same line is left out instead of moving the text.
The hint above the first line of a page would be cut off by the page's edge, so while hints are on every page (and, when
scrolling, every section) gets some space above its text, about 0.65 times the font size: the `top-inset` attribute of
our patch of the paginator. The page number does not move.

The hints need no script or style from the page that a strict Content Security Policy would block.

## Context: part-of-speech tagging and sense ranking

### The tagger

`internal/dictionary/postag` is an averaged perceptron tagger in Go, in the style of Honnibal's / NLTK's `PerceptronTagger`:
tokens are tagged greedily from left to right with features of the word (lowercase form, suffixes of 1 to 4 letters,
prefixes, shape: capitalised, upper case, digits...), the previous and next words and their suffixes, and the two previous
tags. Words that are (nearly) always tagged the same in the training data are looked up directly; punctuation is
always `PUNCT`. The tags are Universal Dependencies UPOS tags. Everything runs offline in the server.

Training data: UD German-GSD and UD English-EWT (UPOS column; CC BY-SA 4.0, see [Sources and licence](#sources-and-licence)).
A multiword token ("zum = zu dem", "don't = do n't") is used as one token with the tag of its first part (ADP, AUX),
because text segmenters deliver such words whole. Empty nodes are skipped. The models are trained on train + dev,
evaluated on the untouched test sets, with `go run ./cmd/train-postag` (downloads the treebanks to a temporary directory,
writes `internal/dictionary/postag/models/{de,en}.bin.gz`; the treebanks are not committed). Models: gzip, weights
quantised to 16 bits, features seen fewer than twice and near-zero weights dropped; 1.3 MB each, embedded with `go:embed`
and loaded lazily on first use.

| Model | Test set | UPOS accuracy | Without punctuation | Speed |
|---|---|---|---|---|
| German | GSD test, 16,225 tokens | 94.8 % | 93.9 % | about 240,000 tokens/s |
| English | EWT test, 24,740 tokens | 94.8 % | 94.1 % | about 290,000 tokens/s |

(The numbers are for tokens as UD gives them, with multiword tokens merged; they are printed by the training command.)

### Choosing the reading in look-ups

`GET /dictionary/lookup` takes the `sentence` and the `offset` of the word in it (characters, i.e. Unicode code points;
without it the first occurrence of the word counts). The server cuts the sentence into tokens (like `Intl.Segmenter`),
tags it, and takes the tag of the word. The readings (the word's own entries and the entries of the lemmas it is a form of,
at most four entries in all) whose part of speech fits the tag come first, the others follow with `other: true` (the card
shows them dimmed, with their headword: "Adjective · weiß"). If the first reading is a lemma's, the result has `form_of`
("Form of wissen"). If no reading fits, or the word is not found as such (compounds, English suffix rules), nothing changes.

### Ranking the senses (simplified Lesk)

With a sentence, the senses of each entry are ordered by how many of the sentence's content words also occur in the sense's
gloss and example. Content words are nouns, verbs, adjectives and names (by tag), without the small German and English
stopword lists (`lesk.go`), at least three letters, and without the word looked up. Sentence words and sense words are
compared by their lemmas (through `forms`: "brachte" and "bringen" match). A sense moves up only if it has more overlapping
words than the ones before it; equal scores keep the dictionary's order, and so do entries among those with the same
standing. The best sense simply comes first, with no extra marking. "Er brachte das Geld zur Bank." puts "Geldinstitut" before
"Sitzgelegenheit", "Wir saßen im Park auf der Bank." keeps the order. [Annotated hints](#annotations) use the same
overlap to choose a sense; the rule hints keep their precomputed text.

## Translations

Besides explaining a word in its own language, the dictionary card can translate it: "the translation of a word of the book's
language L into language T" for the pairs English to German and German to English (any two different installed
languages). There is no extra data provider: the Wiktionary of T describes words of every language in T.

- The German dump (installing `de`) contains entries with `lang_code` `en` whose glosses are German ("go": "gehen,
  fahren"). The importer keeps them in `trans` with `src_lang = en`, `tgt_lang = de`. English verbs listed as "to go" are
  stored as `go`; inflected forms, names and phrases are skipped. At most 5 glosses of 80 bytes per entry.
- The English dump (installing `en`) contains entries with `lang_code` `de` whose glosses are English: German to English.
- Secondary source: the `translations[]` of the entries of the dictionary's own language with a `code` or `lang_code` of
  the other language ("city" in the English dump lists "Stadt" for `de`). They are stored in the same table of that
  dictionary (at most 6 words, joined into one gloss) and are used when the dictionary of T has nothing.

So the importer's `lang_code` pre-filter accepts several codes (its own and the other supported ones). 
A lookup with a target first finds the lemma of an inflected form in the dictionary of L, if that is installed ("went"
becomes "go"; English also tries the suffix rules without it), then looks up the lemma and the word itself in `trans`.
The card needs only the dictionary of T for that; the explanation comes from L's dictionary when it is installed.

In the reader the target is the interface language, only when it differs from the book's language (and both are
supported). The card then shows the explanation (book language) first and below it a "Translation · language" section,
before the attribution, which has its own line for the Wiktionary the translation comes from. If the dictionary of the
book's language is missing, just the translation is shown. Word hints above the text are never translated: they are
always in the language of the book.

## API

All paths below `/api/v1`, session cookie as everywhere.

| Request | Who | Meaning |
|---|---|---|
| `GET /dictionary/lookup?lang=de&word=ging[&target=en][&sentence=...][&offset=n]` | signed in | result with `found`, `word`, `entries[]` (`word`, `pos`, `senses[]`, `url`, `other`), `form_of`, `compound`, `attribution`; `found: false` and empty `entries` for an unknown word. Error code `not_installed` (404) if the language is not installed, `unsupported_language` (400). With `target` the result also has `target`, `translations[]` (`pos`, `glosses[]`) and `translation_attribution`; then a missing dictionary of `lang` is not an error (`found: false`, translations only), but a missing one of the target is: `target_not_installed` (404), `translations_unavailable` (409, installed before translations), `same_language` (400). `sentence` (at most 2000 bytes) and `offset` (position of the word in it in code points, 0 to 2000, 400 otherwise) order readings and senses, see [Context](#context-part-of-speech-tagging-and-sense-ranking). |
| `POST /dictionary/hints` with `{"lang": "de", "level": 2, "sentences": [["Oh", ",", "ich", "weiß", ...], ...]}` | signed in | `{"hints": [[0, 3, "Kenntnis von etwas haben"], ...]}`: `[sentence index, token index, hint]` for the tokens that have a hint at the level (1 to 5), see [word hints](#word-hints). A sentence is the list of its tokens in order: **all** non-space segments, punctuation included (the tagger needs it); the server only explains tokens with letters (at least three), the others are context. At most 20,000 tokens per request (the client sends about 3000), body at most 1 MiB; 400 for a bad level, language or too many tokens. Error code `not_installed` (404) like look-ups, and `hints_unavailable` (409) for a dictionary installed before hints existed. The older bag of words `{"lang": "de", "level": 2, "words": ["Obdach", "Hund"]}` (at most 2000 words) is still accepted, has no context, and answers `{"hints": {"Obdach": "Unterkunft"}}`. |
| `GET /dictionaries` | signed in | `{"dictionaries": [...], "auto_update": bool}`. Status per language: `state` (`not_installed`, `installing`, `installed`, `failed`), `step` while installing (`dictionary`, `frequencies`, `hints`), `automatic` (the running installation is an automatic update), progress, entries, size, source, `freq_source`, `hints` (whether word hints work), `hints_outdated` (built by an older version), `translations` (whether translations work), `update_needed` (installed, but needs a reinstall), `usable` (lookups work: installed, or installing over an old file that keeps serving), date, error |
| `PUT /dictionaries/settings` | admin | `{"auto_update": bool}`: whether dictionaries that need it are reinstalled automatically (default on); answers `{"auto_update": bool}` |
| `POST /dictionaries/{lang}/install` | admin | starts the installation in the background (409 if one is running) |
| `POST /dictionaries/{lang}/cancel` | admin | cancels a running installation |
| `DELETE /dictionaries/{lang}` | admin | removes the dictionary |
