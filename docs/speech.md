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
`/data/voices/`, and passed as the reference for every sentence.

Audio is mono MP3 with 80 kbit/s (Pocket, 24 kHz) or 96 kbit/s (VoxCPM2, 48 kHz).

## Settings of the voice service

| Variable | Default | Meaning |
|---|---|---|
| `VOICE_ENGINE` | `pocket` (`voxcpm2` in the CUDA image) | see above |
| `VOICE_API_KEY` | none | if set, `/v1/*` needs `Authorization: Bearer <key>` |
| `VOICE_POCKET_SIZE` | `small` | `large` uses the `_24l` models: better, slower |
| `VOICE_PRELOAD` | none | languages (`de,en`) whose Pocket model is loaded at start |
| `VOICE_QUEUE` | `8` | requests that may wait; more are answered with 503 |
| `VOICE_DATA_DIR` | `/data` | models (`hf/`) and narrator clips (`voices/`) |
| `VOICE_PORT` | `8000` | |

## API of the voice service

- `GET /health`: `{"status": "ok" | "loading", "engine", "model"}`, without a token.
- `GET /v1/voices?lang=de`: `{"engine", "model", "voices": [{"id", "name", "langs"}]}`, the default voice first.
- `POST /v1/audio/speech`, compatible with OpenAI's: `{"voice", "input", "response_format": "mp3", "language"?,
  "model"?}`, answers `audio/mpeg`. `input` is at most 1000 characters. `model` is ignored.

One sentence is generated at a time, in the order of arrival. A request whose client disconnects while it waits is not
generated; Pocket also stops a sentence it has begun. VoxCPM2 finishes a sentence it has begun. Errors are
`{"error": {"message"}}`: 400, 401, 404 (unknown voice), 413 (too long), 500, 503 with `Retry-After`.

## API of Tsundoku

Both need a signed-in user.

- `GET /api/v1/speech`: `{"configured", "available", "engine", "voices"}`; `?lang=de` for one language. `configured`
  is false without `TSUNDOKU_VOICE_URL`, `available` is false while the service does not answer.
- `POST /api/v1/books/{id}/speech` with `{"text", "voice", "lang"}`: the MP3 (`Cache-Control: private`). The book must
  be visible to the user. `text` is at most 300 characters and a user has at most 6 requests at a time (429). 503:
  no service configured (`speech_off`) or busy (`Retry-After`), 502: the service failed.

The cache is `<data>/cache/speech`, one file per sentence, named by the SHA-256 of engine, model, voice, language and
text. Above `TSUNDOKU_VOICE_CACHE_MB` (default 2048) the least recently used files are removed. Identical requests at
the same time are generated once.

## Narrations: whole books ahead of time

```
browser: splits the book into sentences  --  POST /books/{id}/narration  -->  internal/narration, in the background
                                                                              <data>/narrations/<id>.mp3 + database
```

The browser makes the list of sentences, because the reader does the same when it speaks: only then do the texts match
(`web/src/reader/book/speech/bookText.ts` and `sentences.ts` are used by both). Each text is generated once, however often it
occurs. A sentence is addressed by its key: the first 32 hex digits of the SHA-256 of its two-letter language, a line feed
and the text. The text itself is deleted from the database as soon as its audio is there.

The audio is one file per book to which every sentence is appended; its place is written to the database afterwards. After a
crash the file is cut to the last recorded place. One book is generated at a time, one sentence at a time. A request of a
listener cancels the background sentence, and the job waits until there was none for 45 seconds. After each sentence it
rests for a quarter of the time that took, at most 5 seconds. While the service does not answer it tries again, at
least every 5 minutes. A sentence the service refuses three times is skipped, 20 in a row end the job.

`POST /books/{id}/speech` looks into the narration of the book before it asks the service.

| Request | Who | |
|---|---|---|
| `GET /api/v1/books/{id}/narration` | everyone who sees the book | `{"narration": null \| {...}, "can_manage"}`: `status` (`queued`, `running`, `stopped`, `done`, `failed`), `voice`, `voice_name`, `langs`, `total`, `done`, `bytes`, `estimated_bytes`, `eta_seconds`, `waiting` (`listener`, `service`), `error` (`disk`, `service`, `voice`, `failed`), `version`, `updated_at` |
| `POST /api/v1/books/{id}/narration` | librarians | `{"voice", "lang", "sentences": [{"lang", "text"}]}`: starts, or continues with the same voice; another voice replaces the narration. 409 while one is running |
| `POST /api/v1/books/{id}/narration/stop` | librarians | keeps what was made |
| `DELETE /api/v1/books/{id}/narration` | librarians | |
| `GET /api/v1/books/{id}/narration/index` | everyone who sees the book | the place of each sentence in the file: `{"version", "voice", "voice_name", "langs", "bytes", "sentences": [[key, offset, length]]}`, only when done |
| `GET /api/v1/books/{id}/narration/audio` | everyone who sees the book | the MP3 with `Range`; the `ETag` is the version |

How a device saves the audio is described under [offline reading](offline.md#what-is-stored).

## In the reader

`web/src/reader/book/speech/server.ts` plays the server's audio with one audio element that is unlocked by the first
click, and fetches the next three sentences ahead, one after the other. The speed is the element's `playbackRate`, so
nothing is generated again for it. There are no word boundaries: the spoken place is estimated from the time, in
proportion to the characters, which is enough to turn the page within a sentence. A jump, a page turn, another voice
and stopping abort what is being fetched. See also the [frontend notes](reader.md#frontend-notes-read-aloud).

## Developing

```sh
cd voice
pip install -r requirements-dev.txt && python -m pytest -q
VOICE_ENGINE=fake VOICE_DATA_DIR=/tmp/voice python -m tsundoku_voice
```

then start Tsundoku with `TSUNDOKU_VOICE_URL=http://localhost:8000`.
