# Dictionary

The reader can explain words, like on a Kindle: pick a word in an EPUB and a card shows its meaning. The
dictionaries are **offline**: an admin installs one per language, and lookups never leave the server.
Stage 1 is look-up on demand; showing explanations for difficult words without a tap comes later.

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
size on disk, source and date. Only one installation runs per language, and a failed one keeps the previous
dictionary.

## Sources and licence

The dictionaries are built from [Wiktionary](https://www.wiktionary.org/) as extracted by
[Wiktextract](https://github.com/tatuylonen/wiktextract) and published by [kaikki.org](https://kaikki.org/):

| Language | Default source |
|---|---|
| German (`de`) | `https://kaikki.org/dewiktionary/raw-wiktextract-data.jsonl.gz` (German Wiktionary, about 300 MB) |
| English (`en`) | `https://kaikki.org/dictionary/raw-wiktextract-data.jsonl.gz` (English Wiktionary, all languages, about 2.9 GB; only `lang_code` `en` is kept) |

The URLs are constants in `internal/dictionary/doc.go`. Override them with `TSUNDOKU_DICTIONARY_URL_DE` and
`TSUNDOKU_DICTIONARY_URL_EN` (an `http(s)://` URL or a `file://` path of a JSONL dump, gzipped or not), e.g. to use a
mirror or a local copy.

Wiktionary content is available under **CC BY-SA 4.0** (and GFDL). Every card links to the Wiktionary page of the
word, and the settings page repeats the notice: "Wiktionary (via kaikki.org / wiktextract), CC BY-SA 4.0".

## Storage

One SQLite file per language: `<data dir>/dictionaries/<lang>.db`, next to a small `<lang>.json` with the status.
The main database is not touched.

- `entries(id, word, word_norm, pos, senses_json)`: headword as written (German nouns are capitalised), the
  normalised key, part of speech and up to 8 short meanings (the first three with an example, tags).
- `forms(form_norm, lemma_norm, tags)`: inflected form to lemma.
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

## API

All paths below `/api/v1`, session cookie as everywhere.

| Request | Who | Meaning |
|---|---|---|
| `GET /dictionary/lookup?lang=de&word=ging[&sentence=...]` | signed in | result with `found`, `word`, `entries[]` (`word`, `pos`, `senses[]`, `url`), `form_of`, `compound`, `attribution`; `found: false` and empty `entries` for an unknown word. Error code `not_installed` (404) if the language is not installed, `unsupported_language` (400). The sentence is accepted for later use and ignored today. |
| `GET /dictionaries` | signed in | status per language: `state` (`not_installed`, `installing`, `installed`, `failed`), progress, entries, size, source, date, error |
| `POST /dictionaries/{lang}/install` | admin | starts the installation in the background (409 if one is running) |
| `POST /dictionaries/{lang}/cancel` | admin | cancels a running installation |
| `DELETE /dictionaries/{lang}` | admin | removes the dictionary |
