# Automatic metadata

Tsundoku can fill in summaries, genres, authors, covers and more from online **metadata providers**.
This page describes the machinery all providers share. Providers themselves (Open Library, Deutsche
Nationalbibliothek, Google Books, Hardcover, ISBNdb, AniList, MangaDex, MangaUpdates, ComicVine, Metron)
are all there, see the tables below. Metadata is only written to the **database**. Writing it back into OPF, ComicInfo.xml and `series.nfo` is a separate step.

Everything that needs the network runs in background jobs. Requests to the HTTP API never wait for a
provider, so the web UI stays fast however large the library is.

## Providers

A provider has an ID (`anilist`, `openlibrary`, ...), the media types it serves (book, manga, comic),
whether it needs credentials (an API key), and capabilities: series search, book/volume search, lookup
by ISBN, per-volume covers. Admins configure each provider:

- **enabled**: providers that need no key start enabled (Open Library, Deutsche Nationalbibliothek);
  the others stay off, including Google Books (see below). A provider that needs credentials cannot be enabled before they
  are set. Once an admin has switched a provider, that choice sticks.
- **credentials**: stored encrypted with the key in the data folder (`secret.key`, see
  `internal/secrets`), bound to the provider. The API never returns them, only `credentials_set`.
  Most providers take one API key. A provider can declare several fields (`credential_fields`): Metron
  needs a user name and a password, the admin page shows both inputs, and the credentials are stored
  as the JSON object `{"username": "...", "password": "..."}`.
- **settings**: rate limit and cache overrides (below) and options of the provider.
- **priority per media type**: the order in which providers are consulted. Providers not listed come
  last, in registration order.

### Book providers

| Provider | ID | Key | Series | Terms |
|---|---|---|---|---|
| Open Library | `openlibrary` | none | series statement of an edition | data CC0; asks for a User-Agent (sent) and about 1 request/s |
| Deutsche Nationalbibliothek | `dnb` | none | 490 (series name) and 830/490 with volume, see below | catalogue data CC0; no covers |
| Google Books | `googlebooks` | optional, strongly recommended; off by default | no | Google APIs / Google Books API terms apply |
| Hardcover | `hardcover` | token, free | search, series, volumes with ISBN | token from hardcover.app/account/api, 60 requests/min, valid a year |
| ISBNdb | `isbndb` | paid key | no | commercial; basic plan 1 request/s; cover links are temporary |

### Manga providers

| Provider | ID | Key | Series | Terms |
|---|---|---|---|---|
| AniList | `anilist` | none | search, titles in several scripts, summary, status, genres, tags (no spoilers), staff, cover; no volumes | non-commercial use under AniList's terms; 90 requests/min nominal, currently 30, so 0.5 requests/s |
| MangaDex | `mangadex` | none | search, localized summary, tags, status, content rating, links; **a cover for every volume** | free API; descriptive User-Agent (sent), credit MangaDex, no advertising around the content; about 5 requests/s allowed, 2 used |
| MangaUpdates | `mangaupdates` | none | search, titles, summary, genres, voted categories, authors and artists, publishers, year, status text ("12 Volumes (Complete)") | public API; about 1 request/s |

Manga are handled as **volumes**, not chapters. AniList and MangaUpdates only describe the series
(`total_volumes` comes from AniList's volume count and from MangaUpdates' status text); MangaDex adds
the volume covers. MangaDex's description is taken in the language set in the provider's `language`
setting (the library language is not known when a series is fetched), then German, then English; the
volume cover in that language, then German, English, the original language (Japanese), then any.
MangaDex also tells the AniList and MyAnimeList IDs of a series, which are stored as provider IDs.
Age ratings use the ComicInfo words ("Teen", "Mature 17+", "Adults Only 18+"); a "safe" content rating
leaves the field empty.

Notes from live checks (2026-12-02): AniList answers `"volumes": null` for series that are still
releasing; that sets no `total_volumes` (not 0). Staff roles are "Story", "Art" and "Story & Art"
(both writer and artist); roles with "assistant" ("Art (assistant)") are not credited. MangaDex and
MangaUpdates are protected against browsers, and servers may meet the same: an HTML page ("Browser
verification") or a redirect to mangadex.org from MangaDex, and HTTP 403 from MangaUpdates. These are
**temporary** errors with a clear message (the job is retried later; nothing is cached), never
parse failures or "credentials rejected".

### Comic providers

| Provider | ID | Key | Series | Terms |
|---|---|---|---|---|
| ComicVine | `comicvine` | free API key from comicvine.gamespot.com/api | volume (= series) search, issues with number, title, date and cover, issue details with credits | non-commercial use only, attribute ComicVine; 200 requests per resource and hour |
| Metron | `metron` | free account (user name and password) | series search, issues with number, date and cover, issue details with credits, ISBN, UPC, page count and age rating | data CC-BY-SA, credit Metron and share alike; 30 requests/min and 10,000/day, so 0.4 requests/s |

ComicVine's *volume* is a Tsundoku series and its *issue* a book. Both providers are off until
credentials are stored. ComicVine answers HTTP 420 when the hourly quota is used up: the client treats
it like 429, pauses the provider for 10 minutes and puts the job back into the queue. Metron's and
ComicVine's IDs of a series are linked (Metron knows the ComicVine ID).

**Numbers.** Volumes and issues of a series are matched to books by plain number equality. The
scanner turns `v01`, `Vol. 1` and `#001` into 1, and providers' `"1"`, `"01"`, `"001"` and `"1.5"` go
through `metadata.ParseNumber` into 1 and 1.5, so they meet. Numbers that are not plain numbers
(`1AU`, `Annual 1`, `½`) are left out, and only the first entry with a number is used.

Default priority per media type is the order in the tables: manga AniList, MangaDex, MangaUpdates;
comics Metron, ComicVine. Because the first non-empty value wins per field, AniList provides the
series data and MangaDex the covers of the volumes (nobody else has them).

Defaults: 1 request per second (Google Books 2), responses cached 30 days (searches 7 days). The
default priority is Hardcover, DNB, Open Library, Google Books, ISBNdb. Admins set key, switch and
order under **Account menu, Metadata** (`/admin/metadata`), which also shows the queue and can queue a
refresh per library; librarians find "Refresh metadata" in the library view.

**Summaries** from every provider are plain text with paragraphs separated by one blank line (HTML is
converted, list items become `- ` lines); `metadata.PlainText` does this.

**Open Library.** Cover IDs of zero or below (Open Library lists `-1`) are skipped, and descriptions
are read as a plain string or as `{"type": "/type/text", "value": ...}`. A search hit is a work whose
`edition_key` list has editions in any language, so the hit is only turned into an edition (with ISBN,
publisher, page count) if that cannot be wrong: all its editions are in one language, which is the
library's language if that is known, and, when searching for an ISBN, there is only one edition.
Otherwise the work is used, which costs no extra request.

**Deutsche Nationalbibliothek.** The records have no summary (no MARC 520). In `GetBook` (not for
search results) the blurb is fetched from the 856 fields (ind1 4) with `$3` "Inhaltstext" whose `$u`
is `https://services.dnb.de/plus/idn/<IDN>/blurb/`; links to any other host or path are ignored. It is
requested through the provider's rate-limited, cached client and converted with `PlainText`; if it
cannot be fetched the book just has no summary. The cover service of the DNB shows a browser check
to servers, so the provider has no covers. Mapping details:

- 700 fields with `$t` are analytical entries (the original work), not contributors. If 041 `$h`
  says the book is a translation, the first `$t` is the original title.
- Role from the relator code `$4`; without one, from the German role text `$e` (Verfasser,
  Übersetzer, Illustrator ...); a main entry (100) without either is the author.
- Publisher is the first `$b` of the 264 fields with second indicator 1 (any 264, then 260, if
  there is none); page count is read from "335 S." and "4192 Seiten".
- Series: the name comes from 830, 490 ind1=1 (with volume) or 490 ind1=0 (name only, as printed).
  Publishers number their paperback lines too ("Carlsen" 1693, "dtv", "Fischer Taschenbuch"), which
  is not the story's series. A series name is therefore dropped if it equals one of the publishers
  of the record, or one starts with the other ("Carlsen" and "Carlsen Manga"), or it is a known
  paperback line (a short list in `dnb.go`). 830 is preferred to 490 and a name with a volume to one
  without. A real series named like its publisher is lost; other providers may still supply it.

**Google Books.** Without a key all anonymous requests share one daily quota, which is usually used
up (HTTP 429, "Queries per day"). The provider is therefore off by default and a key is strongly
recommended. Even with a key the daily quota can run out: such an answer pauses the provider until
the next day (Pacific midnight, the time the quota is renewed) instead of retrying within seconds,
see "Requests" below.

The fixtures of the provider tests are partly captured from real responses (Open Library and the DNB
on 2026-12-02, with shortened strings; the Google quota answer) and partly written by hand after the
documented formats (all of the manga and comic providers); the test files say which. Field names are
the part to check against the real services.

## Matching

For every series (and for volumes that are not part of a series) Tsundoku looks for the entry at each
enabled provider that serves the library's media type. The search query is built from what the library
knows: title (without volume suffix and bracketed parts), authors, year, language, and the ISBN of the
first volume or of the book itself.

**Existing IDs skip the search.** An ID in `series_provider_ids` (from `<uniqueid type="anilist">` in
`series.nfo`) or `book_provider_ids`, or one confirmed by a person, is used directly.

**Normalization.** Titles are compared in a normalized form: case-insensitive, without diacritics
(`ä ö ü ß` become `ae oe ue ss`, so "Müller" equals "Mueller"; macrons are dropped), without
punctuation, leading/trailing articles (`The Hobbit` = `Hobbit, The`; `der die das ein eine le la ...`),
volume suffixes (`v01`, `Vol. 1`, `Volume 1`, `Band 1`, `Tome 1`, `#1`) and bracketed parts
(`(2019)`, `[Digital]`). Romanized Japanese is compared with the usual long-vowel variants folded
(`Yūsha` = `Yuusha` = `Yusha`). Similarity is the better of Jaro-Winkler and an order-independent word
score (which tolerates typos per word and subtitles). All of this is implemented in Go without
dependencies.

**Score** (0 to 1): weighted title similarity (70 %), author overlap (20 %), year proximity (10 %).
Signals that are unknown on either side are left out and the rest scaled up. An equal ISBN is certain
(1.0). A poor title is never rescued by author and year.

| Result | Condition | Status |
|---|---|---|
| applied automatically | best score at least **0.90** and at least **0.05** ahead of the runner-up, or the only ISBN match | `auto` |
| needs review | best score at least **0.60** but not clearly ahead; the best 5 candidates are stored | `pending` |
| nothing found | best score below **0.60** | `none` |

Further statuses: `confirmed` (a person chose a candidate or entered an ID, or an ID was pinned) and
`rejected` ("none of these"; never searched automatically again, a manual `set` overrides it).
A match is stored per entry **and provider**, so several providers can contribute to one series.

## Which value wins (precedence)

Per field, highest first:

1. **Locked fields** are never changed. `<lockedfield>` in `series.nfo` ends up in
   `series_locked_fields` (`book_locked_fields` for volumes).
2. **Values from files, `series.nfo` or manual edits.** A non-empty value that a provider did not
   write is never overwritten. This includes the title the folder name gave a series.
3. **Providers**, in the configured priority for the media type: the first non-empty value wins per
   field. Lists (genres, tags, alternative titles, authors) are taken whole from that provider.

Who wrote a value is recorded in `metadata_field_sources` (entry, field, provider). A field with a
value and **no row there is treated as local**. Only fields with a row can be replaced on refresh,
which is how a provider that moves up in the priority list takes over. When the scanner reads a
changed file or `series.nfo`, it deletes the rows of the fields it sets, so those values become local
again, and marks the entry for a new lookup. Fields: `title`, `sort_title`, `original_title`,
`alt_titles`, `summary`, `publisher`, `release_date`, `year`, `language`, `genres`, `tags`,
`age_rating`, `status`, `total_volumes`, `authors`, `cover`, `isbn`, `page_count`, `number`.

Series metadata can list volumes. Volumes of the series are matched by number and get ISBN, release
date, page count and cover under the same rules.

**Covers** are downloaded through the provider's rate-limited client, scaled to the usual thumbnail
size and stored next to the others in `covers/`. A cover is only fetched if the entry has none (a
series counts as having one if a volume has a cover), and not again while the URL is unchanged.

## Requests: rate limits, retries, cache

All providers use one HTTP client wrapper:

- **Rate limit**: a token bucket per provider, shared by all workers. Defaults come from the provider;
  admins can override `rate_per_second` and `burst` in the provider's settings.
- **429 / 503**: `Retry-After` (seconds or date) is honored; all requests of that provider wait. If
  the wait is longer than 30 seconds the job is put back into the queue for that time instead of
  blocking a worker, and the provider is left out of other jobs for that time (the same goes for a
  provider that was told to wait long by `Client.Classify`, see "For provider authors"). Requests
  made while such a long pause is on fail at once instead of sleeping. Other temporary errors (5xx, network) are retried with exponential backoff and
  jitter (1 s, 2 s, 4 s, ... up to 30 s, 3 retries). 4xx errors are not retried.
- **Timeouts**: 30 seconds per request, responses over 16 MiB are refused.
- **User-Agent**: `Tsundoku/<version> (+https://github.com/Jeansy91/tsundoku)`.
- **Cache**: responses are stored in `metadata_cache` for 24 hours by default (`cache_ttl_hours`
  setting; `0` disables caching; "not found" is kept 1/8 of that, at least a minute). The key is a
  SHA-256 of method, normalized URL and body. Headers are never part of it, and providers name the
  query parameters that carry API keys so they are left out as well. Expired rows are pruned hourly.
  Retrying a failed job or refreshing twice therefore costs no requests.
- Credentials and API keys do not appear in error messages and logs.

## Jobs

Jobs live in the table `metadata_jobs` and survive restarts: jobs that were running when the server
stopped are queued again at startup. There is at most one job per series or book; enqueueing one that
is already queued upgrades it (a refresh replaces a match, the higher priority wins).

| Kind | Does |
|---|---|
| `match` | searches providers that have no match for the entry yet, then fetches and applies metadata |
| `refresh` | additionally searches again where nothing was found or decided (`none`, `pending`), and re-reads matched entries |

A small pool of workers (4) takes jobs by priority: requests from people (10) before new entries (0)
before periodic refreshes (-1). Searching and downloading happen without a database transaction; the
result of a job is written in one short transaction, so the UI is never blocked.

A failed job is retried after 30 s, 1 min, 2 min, ... (up to 1 h, with jitter). After 5 attempts, or
at once for errors that retrying cannot fix (for example a provider that rejects the credentials: it
is also paused for 15 minutes; only providers that have credentials stored can reject them, so a 401 or 403
from one without, such as MangaUpdates, is just an error), the job is parked as `failed` with its error and deleted after a week.
Requesting a refresh revives it. When the server shuts down, running jobs are put back without
counting an attempt.

Jobs are created:

- **after a scan**, for series and volumes that were never looked up (`metadata_refreshed_at IS NULL`),
  if a provider is enabled for the library's media type; one SQL statement, regardless of library size
- **on request** (API below)
- **periodically** for entries older than `TSUNDOKU_METADATA_REFRESH_INTERVAL`, oldest first, at most
  2,000 per library and hour

Enabling a provider later does not queue anything by itself; use the library refresh, or wait for the
periodic refresh.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_METADATA_REFRESH_INTERVAL` | `168h` | age after which fetched metadata is refreshed (`24h`, `7d`; `0` disables the periodic refresh) |

## API

Admin only:

| Request | Description |
|---|---|
| `GET /api/v1/metadata/providers` | providers with `id`, `name`, `media_types`, `capabilities`, `enabled`, `requires_credentials`, `description`, `key_url`, `paid`, `default_enabled`, `credentials_set`, `credential_fields` (`name`, `label`, `secret`), `settings`, `default_rate` and `priority` (position per media type, 0 = first). Never the credentials |
| `PUT /api/v1/metadata/providers/{id}` | `{"enabled"?, "settings"?, "credentials"?}`; omitted fields stay, `"credentials": ""` removes them. For a provider with several credential fields `credentials` is a JSON object (as a string) with all of them, else 400 |
| `PUT /api/v1/metadata/priority/{book\|manga\|comic}` | `{"providers": ["anilist", "mangadex"]}` |

Admin and librarian (only for libraries they may see; others answer 404):

| Request | Description |
|---|---|
| `POST /api/v1/series/{id}/metadata/refresh`, `POST /api/v1/books/{id}/metadata/refresh` | queue a refresh; `202`, or `409` if no provider is enabled |
| `POST /api/v1/libraries/{id}/metadata/refresh` | queue a refresh of the whole library |
| `GET /api/v1/libraries/{id}/metadata/review?limit=&offset=` | matches waiting for a decision, with candidates; served from a partial index |
| `GET /api/v1/series/{id}/metadata/matches`, `GET /api/v1/books/{id}/metadata/matches` | stored matches of one entry |
| `POST /api/v1/series/{id}/metadata/match`, `POST /api/v1/books/{id}/metadata/match` | `{"provider", "action": "confirm" \| "set" \| "reject", "external_id"}`: `confirm` accepts a stored candidate, `set` any ID entered by hand, `reject` says none fits. Confirming and setting queue a refresh that applies the metadata |
| `GET /api/v1/metadata/jobs` | queue counts: `queued`, `delayed`, `running`, `failed` |

## For provider authors

A provider implements `metadata.Provider` and is registered with a `metadata.Factory` (info and a
constructor that receives the shared client, the decrypted credentials and the settings). It must do
all requests through `Env.Client`, naming API-key query parameters in `Request.SecretParams`, and
return `metadata.ErrNotFound` / `ErrUnsupported` where fitting. `internal/metadata/metadatatest`
contains an in-memory provider for tests. A provider can set `Client.Classify` (in its factory) to
recognise error answers that the status alone does not explain, e.g. an exhausted daily quota
(429 without `Retry-After`), and return how long the provider should be left alone.
