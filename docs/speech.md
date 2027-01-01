# Read aloud: the voice service

Books (EPUB, MOBI, AZW3) are read aloud by one of two kinds of voice. The browser's own voices need nothing on
the server. The optional voice service in [`voice/`](../voice) adds more natural voices; setting it up is described in
the [admin guide](admin/read-aloud.md).

```
browser  --  POST /api/v1/books/{id}/speech  -->  Tsundoku  --  POST /v1/audio/speech  -->  voice service
                                                  (cache)
```

The browser never talks to the voice service. Tsundoku checks who may read the book, caches the audio and passes the
text on. The text of a book goes to this container only and is not written to any log.

## Engines

| `VOICE_ENGINE` | Image | Model | Voices |
|---|---|---|---|
| `pocket` | `tsundoku-voice` | [Pocket TTS](https://github.com/kyutai-labs/pocket-tts) by Kyutai, on the CPU | the catalogue voices of German, English, French, Spanish, Italian, Portuguese and Dutch |
| `voxcpm2` | `tsundoku-voice:…-cuda` | [VoxCPM2](https://github.com/OpenBMB/VoxCPM) by OpenBMB, on an NVIDIA GPU | two narrators, a man and a woman, in 30 languages |
| `fake` | any | a short tone, for tests | |

The models are downloaded from Hugging Face to `/data` at first start, at fixed revisions. Pocket TTS uses the
weights without voice cloning. Pocket keeps at most two language models in memory and loads a language with its first
sentence (`VOICE_PRELOAD` loads it at start).

VoxCPM2 makes a voice from a description in words, and it sounds different in every call. So each narrator is made
once: a reference clip is generated from the description with a fixed seed, kept with its transcript in
`/data/voices/`, and passed as the reference for every clip.

Audio is mono MP3 with 80 kbit/s (Pocket, 24 kHz) or 96 kbit/s (VoxCPM2, 48 kHz). The irregular silence around a clip
is replaced by about 40 ms before it and a pause by how its text ends: 0.8 s after a sentence, 0.6 s after an
ellipsis, 0.5 s after a semicolon, 0.45 s after a dash, 0.4 s after a colon, 0.3 s after a comma, 0.9 s without
punctuation (a heading). This goes for every engine.

Pocket reads digits, ALL CAPS, Roman numerals and some abbreviations badly, so these are written out first
(`spell.py`; de, en, fr, es, it, pt, nl). It splits long text into parts that are spoken independently; the limit is
raised to 110 tokens. The model name ends in a recipe number (`-r5`), raised when the same text sounds different, so
that cached audio is not used any more. With `VOICE_ACTING=off` it also ends in `-plain`.

### Following the text (Pocket, `VOICE_ACTING`)

On by default. Everything below needs to know when each word is spoken.

**Times of words** come from Pocket itself (`align.py`). One attention head of the model follows the text while it
speaks, within about 0.1 s where a word ends: layer 14, head 10 in the large models, layer 3, head 10 in the small
German and layer 2, head 0 in the small English one. Its scores over the text tokens are recorded for every 80 ms frame
(only while a clip is generated), and the most likely path through the tokens that never goes back gives the words their
times, in a few milliseconds. The other small models have no such head. There, and whenever the words of the prompt are
not those of the text or the path is unlikely, speech recognition finds the times.

**Speech recognition** ([faster-whisper](https://github.com/SYSTRAN/faster-whisper), int8, on the CPU) checks careful
clips with the model `small` (beam 3, about 480 MB to download). Other clips need it only without times from Pocket;
they use `base` (beam 1, about 145 MB), which is several times faster: about 1 s instead of 3.5 s for a clip of a few
sentences on 4 cores. `small` is loaded at start; `base` too if the small models are used and a language to preload has
no head (or none is named), else when first needed. Both take about 0.8 GB of memory together.

- **Tags of direct speech** (German and English, `acting.py`): a quote with a speech tag right after it, or before it
  ending in a colon, is whispered ("flüsterte er", "she whispered"), soft ("sagte sie leise", "he said softly") or
  louder and brighter ("rief sie", "he shouted"). Only that part is changed, keeping its length, with the
  [WORLD vocoder](https://github.com/JeremyCCHsu/Python-Wrapper-for-World-Vocoder) (`effects.py`). Without times from
  Pocket a quote of which too little is recognised stays as it is, as does everything when the passage holds only one of
  the two quotation marks.
- **Garbled clips** are generated again when the request says `careful`: up to three times in total, until all words are
  recognised or the same ones are wrong again. The best one is kept. A capitalised word that is wrong twice in one clip,
  usually a name, is remembered in memory until the restart and no longer counts in later clips.
- **Statements end low** (all Pocket languages). Pocket often lets the last word of a statement rise like a question.
  In a sentence that ends in a period, and in a heading, the pitch of that word is made to fall with the vocoder, unless
  it already does. The same happens, less far, to the word before a comma, semicolon or dash, and before "und", "or" and
  the like without a comma. The last words of questions, exclamations and trailing off, and whispered or shouted quotes,
  stay as they are. A word without a time stays too. Without any times, sentence ends and commas are found by the
  pauses, and words before a conjunction without a comma stay.
- **Tempo** and **pauses** follow fixed rules (below).

A careful request always runs the recogniser; any other only without times from Pocket, if its text has such a tag or a
break. A request that is not careful gets one generation and no retry. If a model cannot be loaded or fails, the clip is
delivered without what needed it, and only the kind of error is logged.

### Tempo

Pocket sometimes rushes. German audiobook readers (30 of LibriVox) speak about 5 syllables per second of sound, pauses
not counted; Pocket's narrators reach 6, single phrases 8. So a phrase, the words between two of the breaks below, that
is faster than 4.9 syllables per second is slowed down (`tempo.py`): of what it is faster, 30 % stay, and it gets at
most 1.4 times longer. In such a phrase the last word before a break of 0.5 s or more lasts 1.1 times longer still (at
most 1.45 together), as readers slow down there. Slower phrases stay as they are. A phrase of fewer than 4 syllables
(vowel groups) counts with its neighbour. The clip is stretched in one pass by overlapping short pieces of it (WSOLA),
which keeps the pitch.

This needs the times of words and happens in German and English only; other languages have other rates. The English
value is the German one and was not measured. The numbers are constants at the top of `tempo.py`.

### Pauses

Pocket pauses as it likes, and hardly at all at dashes and semicolons. So the silence at each break is set to a fixed
length, like an audiobook reader's (`pauses.py`): the same text gets the same pauses.

| Break | Silence |
|---|---|
| end of a sentence (`.` `!` `?` before a capital, a number or a quotation mark; not "Dr." or "3,5") | 0.8 s |
| ellipsis | 0.6 s |
| semicolon | 0.5 s |
| dash (" – ", " - " between words, "word—word") | 0.45 s |
| an aside of at most three words between two dashes, on each side | 0.3 s |
| colon | 0.4 s |
| quote and its speech tag | 0.28 s |
| comma with at least 20 letters since the last pause, 15 until the next of the breaks above, and at least three words after it up to the next comma or such break | 0.3 s |
| "und", "oder", "aber", "sondern", "denn" (and the like in the other languages) without a comma, with at least 45 letters since the last pause and 20 until the next break above | 0.2 s |
| any other comma | at most 0.15 s |
| anywhere else | at most 0.3 s |

The numbers are constants at the top of `pauses.py`. The spot is the longest silence (below 3 % of the loudest 10 ms, at
least 0.12 s; a shorter one may be a "t" inside a word) near the end of the word before. Without one it is the quietest
10 ms from 0.04 s before to 0.08 s after that end, the nearer the better: farther off lies inside or after a short next
word. Where that is louder than 35 % of the speech (60 % at the breaks above the commas), the voice ran on and the clip
stays as it is. Without any times, only the breaks above the commas are set, at the silences that are about where the
letters say.

## Settings of the voice service

| Variable | Default | Meaning |
|---|---|---|
| `VOICE_ENGINE` | `pocket` (`voxcpm2` in the CUDA image) | see above |
| `VOICE_API_KEY` | none | if set, `/v1/*` needs `Authorization: Bearer <key>` |
| `VOICE_POCKET_SIZE` | `small` | `large` uses the `_24l` models: better, slower |
| `VOICE_ACTING` | `on` | `off`: Pocket does not follow the text: no speech recognition, styles, retries, lowered sentence and clause ends, calmer tempo or pauses by rules |
| `VOICE_PRELOAD` | none | languages (`de,en`) whose Pocket model is loaded at start |
| `VOICE_QUEUE` | `8` | requests that may wait; more are answered with 503 |
| `VOICE_DATA_DIR` | `/data` | models (`hf/`) and narrator clips (`voices/`) |
| `VOICE_PORT` | `8000` | |

## API of the voice service

- `GET /health`: `{"status": "ok" | "loading", "engine", "model"}`, without a token.
- `GET /v1/voices?lang=de`: `{"engine", "model", "voices": [{"id", "name", "langs"}]}`, the default voice first.
- `POST /v1/audio/speech`, compatible with OpenAI's: `{"voice", "input", "response_format": "mp3", "language"?,
  "model"?, "careful"?}`, answers `audio/mpeg`. `input` is at most 1000 characters. `model` is ignored. `careful`
  (`true` or `false`, default `false`) is for audio nobody waits for: Pocket checks it and generates it again if needed.
  VoxCPM2 ignores it.

One clip is generated at a time, in the order of arrival. A request whose client disconnects while it waits is not
generated; Pocket also stops a clip it has begun. VoxCPM2 finishes a clip it has begun. Errors are
`{"error": {"message"}}`: 400, 401, 404 (unknown voice), 413 (too long), 500, 503 with `Retry-After`.

## API of Tsundoku

Both need a signed-in user.

- `GET /api/v1/speech`: `{"configured", "available", "engine", "voices"}`; `?lang=de` for one language. `configured`
  is false without `TSUNDOKU_VOICE_URL`, `available` is false while the service does not answer.
- `POST /api/v1/books/{id}/speech` with `{"text", "voice", "lang"}`: the MP3 (`Cache-Control: private`). The book must
  be visible to the user. `text` is at most 300 characters and a user has at most 6 requests at a time (429). 503:
  no service configured (`speech_off`) or busy (`Retry-After`), 502: the service failed.

The cache is `<data>/cache/speech`, one file per passage (see [In the reader](#in-the-reader)), named by the SHA-256 of engine, model, voice, language and
text. Above `TSUNDOKU_VOICE_CACHE_MB` (default 2048) the least recently used files are removed. Identical requests at
the same time are generated once.

## Narrations: whole books ahead of time

```
browser: splits the book into passages   --  POST /books/{id}/narration  -->  internal/narration, in the background
                                                                              <data>/narrations/<id>.mp3 + database
```

The browser makes the list of passages, because the reader does the same when it speaks: only then do the texts match
(`web/src/reader/book/speech/bookText.ts` and `sentences.ts` are used by both). Each text is generated once, however often it
occurs. A passage is addressed by its key: the first 32 hex digits of the SHA-256 of its two-letter language, a line feed
and the text. The text itself is deleted from the database as soon as its audio is there.

The audio is one file per book to which every passage is appended; its place is written to the database afterwards. After a
crash the file is cut to the last recorded place. One book is generated at a time, one passage at a time. A request of a
listener cancels the background passage, and the job waits until there was none for 45 seconds. After each passage it
rests for a quarter of the time that took, at most 5 seconds. While the service does not answer it tries again, at
least every 5 minutes. A passage the service refuses three times is skipped, 20 in a row end the job. Narrations ask for
`careful` clips and do not take any from the cache of live reading, which are not checked.

`POST /books/{id}/speech` looks into the narration of the book before it asks the service.

| Request | Who | |
|---|---|---|
| `GET /api/v1/books/{id}/narration` | everyone who sees the book | `{"narration": null \| {...}, "can_manage"}`: `status` (`queued`, `running`, `stopped`, `done`, `failed`), `voice`, `voice_name`, `langs`, `total`, `done`, `bytes`, `estimated_bytes`, `eta_seconds`, `waiting` (`listener`, `service`), `error` (`disk`, `service`, `voice`, `failed`), `version`, `updated_at` |
| `POST /api/v1/books/{id}/narration` | librarians | `{"voice", "lang", "sentences": [{"lang", "text"}]}` (the passages): starts, or continues with the same voice; another voice replaces the narration. 409 while one is running |
| `POST /api/v1/books/{id}/narration/stop` | librarians | keeps what was made |
| `DELETE /api/v1/books/{id}/narration` | librarians | |
| `GET /api/v1/books/{id}/narration/index` | everyone who sees the book | the place of each passage in the file: `{"version", "voice", "voice_name", "langs", "bytes", "sentences": [[key, offset, length]]}`, only when done |
| `GET /api/v1/books/{id}/narration/audio` | everyone who sees the book | the MP3 with `Range`; the `ETag` is the version |

A narration made before passages holds single sentences, under an older model name. A saved copy still plays offline,
sentence by sentence. With a connection the text is generated anew until the book is narrated again (delete it, then
start again).

How a device saves the audio is described under [offline reading](offline.md#what-is-stored).

## In the reader

The server's voices do not speak single sentences but passages: several sentences of one block, about 180 characters,
one long sentence up to 300 (`passageSizes` in `sentences.ts`). This keeps the melody of a reader. Highlighting and
skipping stay per sentence: `boundaries.ts` finds where each begins by matching the pauses in the decoded audio with the
sentence lengths.

`web/src/reader/book/speech/server.ts` plays the server's audio with one audio element that is unlocked by the first
click, runs on from sentence to sentence, and fetches the next two passages ahead, one after the other. If a passage is
not available, the sentence alone is asked for. The speed is the element's `playbackRate`, so nothing is generated again
for it. There are no word boundaries: the spoken place is estimated from the time, in proportion to the characters,
which is enough to turn the page within a sentence. A jump to another passage and stopping abort what is being fetched.
See also the [frontend notes](reader.md#frontend-notes-read-aloud).

## Developing

```sh
cd voice
pip install -r requirements-dev.txt && python -m pytest -q
VOICE_ENGINE=fake VOICE_DATA_DIR=/tmp/voice python -m tsundoku_voice
```

then start Tsundoku with `TSUNDOKU_VOICE_URL=http://localhost:8000`.
