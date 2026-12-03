# Requests

Users ask for a title they miss; Tsundoku searches the indexers through **Prowlarr**, sends the
release you or the system pick to a **download client**, and imports the finished download into the
right library. This page describes the plan and, in detail, the part that exists so far.

## Stages

| Stage | What | State |
|-------|------|-------|
| 1 | **Settings**: connections to Prowlarr and to download clients, tested and stored (admins) | done |
| 2 | **Requests page**: users file requests, see their state; admins approve (users with `auto_approve_requests` skip that) | done |
| 3 | **Search and download**: search Prowlarr per media type, rank releases, hand the best one to a client, follow its progress | done |
| 4 | **Import**: take the finished download (through the path mapping), name it as the library does, scan, match metadata, mark the request as done | planned |
| 5 | **Series monitoring**: watch a series and fetch new volumes when they appear | later |

## Stage 1: settings

Admins find them under **Downloads** in the account menu (`/admin/downloads`). Everything is
admin-only; librarians and readers get 403 from the API.

### Prowlarr

One connection with a name, the address, the API key, an on/off switch and the search categories
(Newznab IDs) per media type. Defaults: books `7020` (ebook), manga and comics `7030` (comics). The
fields take several comma-separated IDs, so extra or other categories work; an empty list searches
all categories. **Test connection** calls `GET /api/v1/system/status` with the key and shows the
Prowlarr version. The Go client (`internal/requests.Prowlarr`) can also search
(`GET /api/v1/search`) and returns typed releases (title, indexer, protocol, size, seeders,
leechers, download and magnet URL, GUID, date, categories); stage 3 uses that.

### Download clients

Any number of clients. Each has a name, a kind, an address, credentials, a category (a label for
Deluge and Transmission) under which Tsundoku adds its downloads, an on/off switch, a priority
(lower is used first) and an optional path mapping.

| Kind | Protocol | Address and login |
|------|----------|-------------------|
| `qbittorrent` | torrent | web UI address; user name and password (qBittorrent 4.1+, cookie login) |
| `transmission` | torrent | web address, `/transmission/rpc` is added; optional user name and password |
| `deluge` | torrent | web UI address (`/json`); password only. Labels need the Label plugin |
| `sabnzbd` | usenet | address and API key |
| `nzbget` | usenet | address; user name and password |

The protocol follows from the kind. Every client implements `requests.DownloadClient`: `Test`, `Add`,
`List`, `Pause`, `Resume`, `Remove(deleteFiles)`. Stage 1 only uses `Test`; the others are
implemented and covered by tests with fake servers, so stage 3 can build on them.

### Testing and errors

The form can test **unsaved** settings. When you edit a saved connection and leave the password or key
empty, the test uses the stored one. A test always answers HTTP 200 with
`{"ok": true, "version": "..."}` or `{"ok": false, "code": "...", "error": "..."}`; the code decides
the message in the web UI:

- `unreachable`: refused, unknown host, timeout, TLS problem
- `unauthorized`: wrong key, user name or password
- `not_found`: nothing at that address (wrong URL, unsupported API version)
- `bad_response`: the answer is not what the service sends, usually the wrong address
- `failed`: the service reported an error

Addresses must be `http://` or `https://` with a host, without user name, query or fragment. Requests
time out after 20 seconds each.

### Secrets

API keys and passwords are sealed with AES-256-GCM using the key in the data folder (`secret.key`, see
`internal/secrets`), with the table, row and column as context (`indexer:1:api_key`,
`download_client:3:password`), so a value copied to another row does not open. The database alone,
for instance from a backup, reveals none of them.

The API never returns a secret. It sends `has_api_key` and `has_password` instead; when saving, an
empty or missing secret keeps the stored one. Replacing `secret.key` makes stored secrets unreadable;
enter them again then.

### Path mapping

A client in another container or on another host reports paths as it sees them (`/downloads/books/x`),
which may not exist for Tsundoku. A mapping **remote path to local path** (for example `/downloads` to
`/data/downloads`) translates them: the part of a reported path before the remote prefix is
replaced by the local one; other paths stay as they are. Both fields must be set or both empty; the
local path must be absolute. Windows paths in the remote field (`C:\Downloads`) work too. Stage 4 applies the
mapping (`requests.PathMapping.Map`) before it looks for finished files.

### API

All under `/api/v1`, admin only.

| Method and path | Purpose |
|-----------------|---------|
| `GET /requests/prowlarr` | settings (defaults if none are saved), `configured`, `has_api_key` |
| `PUT /requests/prowlarr` | create or update; `base_url`, `api_key` (empty keeps), `enabled`, `categories` |
| `DELETE /requests/prowlarr` | remove the connection |
| `POST /requests/prowlarr/test` | test `base_url` and `api_key` (empty key: the stored one) |
| `GET /requests/download-clients` | list, ordered by priority |
| `POST /requests/download-clients` | create |
| `PUT /requests/download-clients/{id}` | update; empty secrets are kept |
| `DELETE /requests/download-clients/{id}` | delete |
| `POST /requests/download-clients/{id}/test` | test the stored client |
| `POST /requests/download-clients/test` | test unsaved settings; `id` borrows stored secrets |

Tables: `indexers` and `download_clients` (migration `0011_requests.sql`).

## Stage 2: the Requests page

Everyone who is signed in finds **Requests** in the main navigation (`/requests`; the tab bar at the
bottom on a phone). The page has a search field with a type switch (All, Books, Manga, Comics), the
results as cards, and the list of requests with the tabs **Open**, **Needs approval** (librarians and
admins, with a count) and **Done**. Admins also see the configured download clients in a card on the
right (no live data yet).

### Search

`GET /api/v1/requests/search?q=&type=` asks every enabled metadata provider of the type at once
(book providers for books, series search of the manga and comic providers), merges equal hits (same
ISBN, or same title and author) and ranks them. Without `type` (or `all`) all three types are asked.
Each hit carries title, author, year, ISBN, summary, cover, the providers that found it (`sources`),
`in_library` and `requested`. The answer also has `providers` (how many were asked; 0 means none is
enabled) and `failed` (names of providers that did not answer).

- `in_library`: an ISBN or provider ID of a book or series the user may see, else the same normalized
  title (and author, if both sides have one) in a library of the same kind. Libraries and age limits
  apply as everywhere, so a title in a library the user cannot see is not given away.
- `requested`: an active request for the same item exists (anyone's).
- Covers go through `GET /requests/cover?type=&provider=&url=&sig=`. The address is signed by the server (HMAC with a key derived from `secret.key`), so only covers it handed out can be fetched (403 otherwise); it fetches through the provider's
  rate limited client (public hosts only), because the page may only load images from its own origin.

### Statuses

| Status | Meaning |
|--------|---------|
| `pending` | waits for approval |
| `approved` | queued for the search; stage 3 picks these up |
| `searching` | the worker looked and found nothing suitable (or could not search); it tries again later |
| `downloading` | a download client works on it |
| `importing` | the download is complete, its path is stored; stage 4 imports it |
| `available` | in the library |
| `failed` | nothing found or the download failed; `status_detail` says why |
| `denied` | a librarian or admin said no; `status_detail` may hold the reason |
| `cancelled` | withdrawn |

Active states are `pending` to `importing`. List filters: `open` = active, `pending` = waiting for
approval, `done` = `available`, `failed`, `denied`, `cancelled`.

### Permissions

| | reader | librarian, admin |
|-|--------|------------------|
| search, create | yes | yes |
| starts as | `pending`, or `approved` with `auto_approve_requests` | `approved` |
| list | own requests, no requester name | everyone's, with `requested_by` |
| approve, deny | no (403) | yes, from `pending` (deny also from `approved`) |
| cancel | own, while `pending` or `approved` | any active request |

A reader asking for another user's request gets 404. Changing a request that is not in the right
state answers 409. Creating a request for an item that already has an active one (same provider ID,
same ISBN, or same normalized title and author for the same volume) returns the existing one with
HTTP 200 and `created: false`; a new one answers 201.

### API

| Method and path | Purpose |
|-----------------|---------|
| `GET /requests/search` | see above |
| `GET /requests/cover` | cover of a hit |
| `GET /requests?filter=open\|pending\|done` | `{items, counts}`; the counts cover all three filters |
| `POST /requests` | `media_type`, `title`, `author`, `volume`, `year`, `isbn`, `provider`, `provider_id`, `cover_url`, `description`, `language`, `series_id` (a series the user may see: missing volumes) |
| `POST /requests/{id}/approve` | librarian, admin |
| `POST /requests/{id}/deny` | librarian, admin; optional `{"reason": "..."}` |
| `POST /requests/{id}/cancel` | owner or librarian, admin |

Each item also says what the caller may do (`can_approve`, `can_deny`, `can_cancel`). Table
`requests` is in migration `0014_request_items.sql`; `decided_by` and `decided_at` record who approved or
denied.

## Stage 3: search and download

A worker starts with the server (`requests.Service.Run`, started in `cmd/tsundoku`). It runs two
loops: the **search** (every 30 s, and at once when a request is approved) and the **poller**.

### Search

For every `approved` request, and every `searching` one whose `next_search_at` has come, the worker asks
Prowlarr (`Prowlarr.Search`, with the categories of the media type). Queries: books `title author`
then `title`; manga and comics `title volume` (if a volume is set) then `title`. Hits are merged by GUID.

**Scoring** (`requests.ScoreRelease`, a pure function; weights are constants in `score.go`):

| Part | Points |
|------|--------|
| title words found in the release | up to 40; below 75 % the release is rejected |
| author words found | up to 15; a short book title without any author word is rejected |
| words that belong to neither (noise such as epub, German, numbers excluded) | up to -12 |
| format, books | EPUB 30, AZW3 22, MOBI 14, PDF 6 |
| format, manga and comics | CBZ 30, CBR 22, CB7 14, PDF 8, EPUB 4 |
| language: match or multi / untagged English / untagged other / other language | +20 / +5 / -5 / -60 |
| volume (manga, comics): exact / inside a range or "complete" / none named | +25 / +10 / -10; another volume is rejected |
| no volume wanted: a pack / a single volume | +10 / -10 |
| torrent seeders | up to 15 (log scale); 0 seeders is rejected |
| usenet age | 10 (30 days), 8 (a year), 5, 2 |
| size inside the usual range | +5; implausible sizes are rejected |

Languages are read from tags (German, Deutsch, GER, DE, English, EN and more; two and three letter codes
count only in capitals). The wanted language is the request's, else its series'. Audiobooks are rejected.
The best release with at least **50** points is *recommended*; the worker grabs it. A release in the wrong
language can never reach 50.

### Retries

Nothing suitable: status `searching`, detail `no suitable release`, `search_attempts` +1, `last_search_at`,
`next_search_at` = now + 6 h, doubling per attempt up to 24 h. Prowlarr not set up (`Prowlarr is not
configured`), unreachable (`Prowlarr is not reachable: ...`), no client for the protocol or a client that
refuses: the detail says so and the worker tries again after 15 minutes (not counted as an attempt).

### Grab

The first enabled client of the release's protocol by priority gets the magnet link (torrents, if the
release has one) or the download address Prowlarr gave (it already carries the API key and is proxied
through Prowlarr, so the client must be able to reach Prowlarr under that address). Category or label is
the client's. If a client refuses, the next one is tried. The request stores `release_title`,
`release_indexer`, `release_protocol`, `release_size`, `client_id`, `client_item_id` (hash, nzo_id ...),
`grabbed_at`, and becomes `downloading`. When a client does not tell the ID (a `.torrent` address), the
poller finds the download by its name (up to 10 minutes) and stores the ID.

### Poller

Every 15 s while downloads run (60 s otherwise, and right after a grab) it lists each client's category and
stores state, progress, speed and ETA. Complete: status `importing`, `download_path` = path as the client
sees it (torrents: save path + name; usenet: the finished folder) through the client's path mapping.
Stage 4 imports from there. Failures: the client reports an error, the item vanished (two polls in a row),
or its client was deleted: `failed` with a detail. An unreachable client leaves the request downloading
with a note.

### API (librarians and admins; readers get 403)

| Method and path | Purpose |
|-----------------|---------|
| `GET /requests/{id}/releases` | search now; `items` with `score`, `breakdown`, `rejected`, `format`, `language`, `recommended`, best first. 503 `not_configured`, 502 with the client's error code |
| `POST /requests/{id}/grab` | `{"guid"}` (from the last search), or `{"download_url", "protocol", "title"}` for a magnet link or an address on the Prowlarr host; from approved, searching, failed |
| `POST /requests/{id}/search` | back to `approved`; the worker searches now |
| `POST /requests/{id}/pause`, `/resume` | while downloading |
| `POST /requests/{id}/remove` | `{"delete_files": bool, "cancel": bool}`; removes the download from the client; the request goes back to `approved`, or `cancelled` |
| `GET /requests/downloads/status` | per client `name`, `kind`, `enabled`, `reachable`, `active`, `speed`, plus the totals |

Requests carry `download` (state, progress, ETA for everyone; speed, client, release, indexer, size only
for librarians and admins), `next_search_at` and the flags `can_pick`, `can_control`, `can_remove`. Cancelling a
downloading request as staff also removes it from the client. Migration `0015_request_downloads.sql`.
The Requests page polls every 5 s while a request is on the move and the Downloads card every 5 s; both
stop in a hidden tab.
