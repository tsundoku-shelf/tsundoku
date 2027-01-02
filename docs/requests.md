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
| 4 | **Import**: take the finished download (through the path mapping), name it as the library does, scan, match metadata, mark the request as done | done |
| 5 | **Missing volumes and watched series**: gaps on the series shelf, "Request missing", fetch new volumes automatically | done |

## Stage 1: settings

Admins find them under **Downloads** in the account menu (`/admin/downloads`). Everything is
admin-only; librarians and readers get 403 from the API.

### Prowlarr

One connection with a name, the address, the API key, an on/off switch and the search categories
(Newznab IDs) per media type. Defaults: books `7020` (ebook), manga and comics `7030` (comics).
Each media type has a multi-select picker filled from Prowlarr's own category tree
(`GET /api/v1/indexer/categories`: groups with subcategories, including custom indexer categories
from 100000): the chosen categories show as removable chips, a group row selects the whole group
(its own ID plus all children). If Prowlarr is not set up or not reachable the picker falls back to the
standard Newznab list (7000 Books with 7010 Mags, 7020 EBook, 7030 Comics, 7040 Technical, 7050 Other,
7060 Foreign, and 3030 Audio/Audiobook) and says so. "Reload from Prowlarr" asks again with the address and
key as typed. Stored as before, one list of IDs per type; an empty list searches all categories.
**Test connection** calls `GET /api/v1/system/status` with the key and shows the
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
empty, the test uses the stored one, but only while the address keeps its scheme, host and port;
for another server the API answers 400 with the field `api_key` or `password` and you enter the secret again. A test always answers HTTP 200 with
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
empty or missing secret keeps the stored one, unless the address moved to another scheme, host or port: then
the save is refused with 400 (field `api_key` or `password`), so a stored secret never goes to a new server.
The HTTP client also refuses redirects to another scheme, host or port. Replacing `secret.key` makes stored secrets unreadable;
enter them again then.

### Path mapping

A client in another container or on another host reports paths as it sees them (`/downloads/books/x`),
which may not exist for Tsundoku. A mapping **remote path to local path** (for example `/downloads` to
`/data/downloads`) translates them: the part of a reported path before the remote prefix is
replaced by the local one; other paths stay as they are. Both fields must be set or both empty; the
local path must be absolute. Windows paths in the remote field (`C:\Downloads`) work too. Stage 4 applies the
mapping (`requests.PathMapping.Map`) before it looks for finished files.

The path a client reports is not trusted. `Map` cleans it and returns nothing for paths (or mappings) with `..`
segments. Before the importer reads, links, moves or deletes anything, the source is resolved (symlinks
included) and accepted only if it lies strictly inside the local folder of the path mapping. The local folder of the mapping must not equal or contain
Tsundoku's data directory or a library root (`/data` is refused, `/data/downloads` is fine), and the
source must not equal or contain one either. A client without path mapping (same machine or container) may
report any absolute folder, except the filesystem root, a folder that equals or contains the data directory
or a library root, anything inside a library root, and what Tsundoku keeps in its data directory
(`tsundoku.db*`, `secret.key`, `covers`, `originals`, `cache`, `avatars`, `trash`, `dictionaries`, `kepub`,
`banners`, `authors`). Other data subfolders such as `/data/downloads` work. Symlinks inside
a download are never followed. The cleanup of empty folders applies the same checks and never climbs above the
download root. A refused path fails the request with a hint at the path mapping. For the tightest setup,
always configure a path mapping, even if remote and local are the same folder.

### API

All under `/api/v1`, admin only.

| Method and path | Purpose |
|-----------------|---------|
| `GET /requests/prowlarr` | settings (defaults if none are saved), `configured`, `has_api_key` |
| `PUT /requests/prowlarr` | create or update; `base_url`, `api_key` (empty keeps), `enabled`, `categories` |
| `DELETE /requests/prowlarr` | remove the connection |
| `POST /requests/prowlarr/test` | test `base_url` and `api_key` (empty key: the stored one) |
| `POST /requests/prowlarr/categories` | optional `base_url`, `api_key` (empty: the stored ones); `{source: "prowlarr" or "default", items: [{id, name, children}], error}`, always 200 |
| `GET /requests/settings` | `{preferred_protocol}` |
| `PUT /requests/settings` | `{preferred_protocol: "usenet" or "torrent" or "none"}` |
| `GET /requests/download-clients` | list, ordered by priority |
| `POST /requests/download-clients` | create |
| `PUT /requests/download-clients/{id}` | update; empty secrets are kept |
| `DELETE /requests/download-clients/{id}` | delete |
| `POST /requests/download-clients/{id}/test` | test the stored client |
| `POST /requests/download-clients/test` | test unsaved settings; `id` borrows stored secrets |

Tables: `indexers` and `download_clients` (migration `0011_requests.sql`), `request_settings` (key and value,
migration `0026_request_settings.sql`).

## Stage 2: the Requests page

Everyone who is signed in finds **Requests** in the main navigation (`/requests`; the tab bar at the
bottom on a phone). The page has a search field with a type switch (All, Books, Manga, Comics), the
results as cards, and the list of requests with the tabs **Open**, **Needs approval** (librarians and
admins, with a count) and **Done**. Admins also see the configured download clients in a card on the
right (no live data yet).

### Search

`GET /api/v1/requests/search?q=&type=&lang=` asks every enabled metadata provider of the type at once
(book search and, for real book series, the series search of providers that have one of their own; series
search of the manga and comic providers, where series put together from a book search count too), merges equal hits (same
ISBN, or same title and author) and ranks them. Without `type` (or `all`) all three types are asked.
Each hit carries title, author, year, ISBN, summary, cover, the providers that found it (`sources`),
`in_library` and `requested`. It also has `kind` (`series` or `book`; manga and comic hits are series),
`volumes` and `status` of a series (0 and empty: unknown), `collection` (omnibus, box set, "Gesamtausgabe" and
the like: ranked down unless searched for by name, never merged with the single work), `series_id` (the series
in a library the user may see) and `refs` (series: `{provider, id}`, one per provider, best first, at most 5;
see [creating a series](#creating-a-series-from-the-search)). A series hit's `key` starts with `series:`; a
series and a book are never merged. The answer also has `providers` (how many were asked; 0 means none is
enabled) and `failed` (names of providers that did not answer).

- `in_library`: an ISBN or provider ID of a book or series the user may see, else the same normalized
  title (and author, if both sides have one) in a library of the same kind. Libraries and age limits
  apply as everywhere, so a title in a library the user cannot see is not given away. A series hit counts
  only series (then `series_id` is set), a book hit ignores wanted series that have no book yet.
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
| `importing` | the download is complete, its path is stored; the import worker places the files in the library |
| `available` | in the library |
| `failed` | nothing found or the download failed; `status_detail` says why |
| `denied` | a librarian or admin said no; `status_detail` may hold the reason |
| `cancelled` | withdrawn |

Active states are `pending` to `importing`. List filters: `open` = active, `pending` = waiting for
approval, `done` = `available`, `denied`, `cancelled`, `failed` = `failed` (failed searches, downloads and
imports; the page shows it as its own tab with a highlighted count when it is not empty).

### Permissions

| | reader | librarian, admin |
|-|--------|------------------|
| search, create | yes | yes |
| starts as | `pending`, or `approved` with `auto_approve_requests` | `approved` |
| list | own requests, no requester name | everyone's, with `requested_by` |
| approve, deny | no (403) | yes, from `pending` (deny also from `approved`) |
| cancel | own, in any active state | any active request |

A reader asking for another user's request gets 404. Changing a request that is not in the right
state answers 409. Creating a request for an item that already has an active one (same provider ID,
same ISBN, or same normalized title and author for the same volume) returns the existing one with
HTTP 200 and `created: false`; a new one answers 201.

### Clearing finished requests

Finished requests (`available`, `denied`, `cancelled`, `failed`) can be removed from the list one by one
or all at once ("Clear finished" on the Done tab). This only hides them: the row stays with
`dismissed_at` set (migration `0036_request_dismissed.sql`), the lists and counts skip it, and imported
books stay in the library. The series watcher still remembers the volume as asked for, so it does not
request it again. Active requests cannot be hidden.

### API

| Method and path | Purpose |
|-----------------|---------|
| `GET /requests/search` | see above |
| `GET /requests/cover` | cover of a hit |
| `GET /requests?filter=open\|pending\|done\|failed` | `{items, counts}`; the counts cover all four filters |
| `POST /requests` | `media_type`, `title`, `author`, `volume`, `year`, `isbn`, `provider`, `provider_id`, `cover_url`, `description`, `language`, `series_id` (a series the user may see: missing volumes) |
| `POST /requests/{id}/approve` | librarian, admin |
| `POST /requests/{id}/deny` | librarian, admin; optional `{"reason": "..."}` |
| `POST /requests/{id}/cancel` | owner or librarian, admin |
| `POST /requests/{id}/dismiss` | hide a finished request; owner or librarian, admin; 409 while active |
| `POST /requests/dismiss` | `{"filter": "done"}` (or `"failed"`) hides all of them, answers `{"dismissed": n}`; readers: their own, librarians and admins: everyone's |

Each item also says what the caller may do (`can_approve`, `can_deny`, `can_cancel`). Table
`requests` is in migration `0014_request_items.sql`; `decided_by` and `decided_at` record who approved or
denied.

## Stage 3: search and download

A worker starts with the server (`requests.Service.Run`, started in `cmd/tsundoku`). It runs two
loops: the **search** (every 30 s, and at once when a request is approved) and the **poller**.

### Search

For every `approved` request, and every `searching` one whose `next_search_at` has come, the worker asks
Prowlarr (`Prowlarr.Search`, with the categories of the media type). Queries, at most three per run:
books the clean title (no edition words, no subtitle) with the author's surname, the clean title alone,
then series and volume number (`Das NEINhorn 2`); manga and comics `title volume` (if a volume is set)
then `title`. Hits are merged by GUID. The worker stops at the first query that has a release it would grab
(a pack that only holds the wanted volume does not stop it; the pack is taken when no query gives the volume alone);
the manual list (`GET /requests/{id}/releases`) runs all of them.
With `?q=` (trimmed, at most 200 characters; staff only like the rest of the endpoint) the manual list asks
Prowlarr with exactly that query (same categories) and scores the results against the request as usual. If
none of them is acceptable (all rejected, or none found) and the query names words of the first author besides
others, Prowlarr is asked a second time without the author words (in any spelling the matching rules accept;
words of the title or series stay), and both answers are merged. The response carries `query`, the first generated query, which the release sheet prefills in its
search field. Grabbing from a custom search uses the normal manual grab. The sheet lists rejected releases in
a collapsed "Rejected" group; they can be picked, too.

A request made from a series (request missing, one volume, extras, watcher) stores the volume's own title
where the metadata knows it, and the series name in `requests.series` (the web UI shows "Series · Vol. N").
Older requests carry the series name as title; the scorer takes the series from `series_id` and treats a
title equal to the series name as "series name only".

The author of a request made from a series is the author of the volume where the metadata knows it (Goodreads and
Hardcover list the author per volume; the per-volume lookup in the language of the series stores the author of the
book it picks; table columns `series_known_volumes.author` and `series_volume_lookups.author`, migration `0038`,
names joined with ", "). The series author is only a fallback: "The Meaning of Liff" is by Douglas Adams, but its
volume "Afterliff" is by John Lloyd and Jon Canter. A request still carrying the series author gets the volume author
before its next search. An author the requester chose is kept. `GET /series/{id}/volumes-status` returns the known
volume authors as `authors` (number to name).

### Volume numbers of manga and comics

A request for a volume or issue only takes releases that show that number: better keep searching than
grab a wrong one. The wanted title and the series name are taken out of the release name first (once each,
ignoring case, accents and separators), so their digits are not volumes (`7 Seeds`, `Area 51`, `20th Century
Boys`). A number the request's title carries (`Fate-stay night 21`, `Band 21`) stays visible.

1. **Marked numbers** win: `v`, `Vol`, `Volume`, `Band`, `Bd.`, `Tome`, `Issue`, `No.`, `Nr.`, `#`,
   `Einzelband`, `Sammelband`, `Heft`, `Ausgabe`, `Teil`, `Buch`, `Book`, `Folge`, `Part`. So do ranges
   (`v01-12`, `01-20`).
2. Otherwise **bare numbers** of up to four digits (also with one decimal, `4.5`): a number directly after the title or series name is
   the volume, else the numbers outside brackets, else a number alone in brackets (`(20)`). Several
   different numbers that include the wanted one are ambiguous and count as no number.
3. Never a volume: chapters (`Ch. 21`, `Chapter`, `Kapitel`, `c021`), years (1900 to 2099), dates, sizes,
   part counters (`[01/25]`, `1 of 5`), numbers before `Auflage` or `Edition`, and digits inside a word
   (`1200px`, `2nd`, `x264`).

Another number is rejected. A range stands for a whole number, not for a fraction like 4.5; such a pack
scores below every single volume and is only grabbed when there is none (`pack` in the score). Without a
number the release is not grabbed automatically ("no volume number"), unless the request has its own
volume title (not the series name or a placeholder such as "Band 21") and the release has it whole.
"Complete" or "Gesamtausgabe" without numbers is never automatic.

### Matching rules for books

Besides the score, a release has a reason not to be grabbed automatically (`not_auto`). Such a release is
still listed and can be picked by hand; hard rejections (`rejected`) stay hidden by default.

- **Title** is matched as a word sequence (stop words kept, scene group tag such as `-BitBook` and edition
  words such as German Edition, Retail, Taschenbuch removed). One run of words gets the full title score.
  Words inside the title ("The *Deeper* Meaning of Liff"), more title words after it ("Dune Messiah" for
  "Dune", "Das NEINhorn" does not satisfy "Das NEINhorn und die Schlangeweile"), a content word right before a
  short title ("Children of Dune"), or only part of the words: not automatic. Below 75 % of the content words
  the release is rejected.
- **Author**: the surname must be in the release (one letter off is fine for names of four letters or more,
  so Mark/Marc; word order and hyphens do not matter). Spelling variants of four letters or more count
  (Otomo/Ootomo, Yuki/Yuuki), and so does the whole name written together or apart, in either order, within
  four adjacent words (Hyuganatsu/Natsu Hyuuga; six letters or more, no typos). Without it: not automatic.
  A short title with no author word at all is rejected.
- **Volume** (books with a volume): markers `Band`, `Bd.`, `Book`, `Buch`, `Vol`, `Teil`, `Folge`, `Part`,
  `Nr.`, `#`, a number with a leading zero (`Cryptos.02.-.Canvas`, `03 - Title`) or a number before a
  dash (or several: `Title 1 -- Author`), and a bare number directly after the title or series name (`Das NEINhorn 2`; not a year, not before
  `Auflage` or `Edition`). Another number: rejected. Fractions (4.5) need exact numbers; a range does not
  stand for them. "Complete" without a number is not automatic ("no volume number"). No number: automatic only when the request has its own volume title
  (different from the series name) and the release has it whole; otherwise "no volume number" (not automatic). A release that names the series
  and the exact volume number, but not the volume title, is accepted.
- **Collected editions** (all media types): omnibus, box set, Schuber, Gesamtausgabe, Gesamtband,
  Doppelband, compendium, "3-in-1", complete or ultimate collection, bundle; for a book without a volume
  also a range such as `1-7`. -20 and not automatic, unless the wanted title or series name says so itself.
  Sammelband, Deluxe and "edition" do not count. Manga and comics without a wanted volume get no penalty
  (the whole series is asked for). With one, box set, Schuber, Gesamtausgabe, complete or ultimate
  collection and bundle do not count when an explicit range holds the volume (an ordinary pack); omnibus,
  Gesamtband, Doppelband, compendium and "3-in-1" renumber the volumes and always count.
- **Size**: EPUB, AZW3, MOBI and releases naming no format over 40 MB: -40 and not automatic, unless the
  name says illustrated, collection, omnibus, complete and the like; without a format, a pack of several
  volumes is exempt too. PDF is exempt.
- **Minimum**: the list recommends releases from `MinScore` (50) up, the worker grabs only from
  `AutoMinScore` (55) up and only releases without a `not_auto` reason.
- **One release, one request**: the worker skips a release that another request holds (downloading,
  importing or available), by indexer GUID, hash of the download address (`requests.release_guid`,
  `release_addr`; the address itself is not stored) or, when neither is known, the normalized name.

Every automatic grab is logged at info (request, release, indexer, score and its parts); at debug level the
best three candidates that were not taken are logged with their reasons.

**Scoring** (`requests.ScoreRelease`, a pure function; weights are constants in `score.go`):

| Part | Points |
|------|--------|
| title words found in the release | up to 40; below 75 % the release is rejected |
| author words found | up to 15; a short book title without any author word is rejected |
| words that belong to neither (noise such as epub, German, numbers excluded) | up to -12 |
| format, books | EPUB 30, AZW3 22, MOBI 14, PDF 6 |
| format, manga and comics | CBZ 30, CBR 22, CB7 14, PDF 8, EPUB 4 |
| language: match or multi / untagged English / untagged other / other language | +20 / +5 / -5 / -60 |
| volume (manga, comics, books with a volume): exact / inside a range or "complete" (pack) / none named | +25 / -10 / -10 (books with their own volume title: -5); another volume is rejected; none named or "complete" alone is not automatic (see above) |
| manga and comics, no volume wanted: a pack / a single volume | +10 / -10 |
| collected edition that was not asked for | -20, not automatic |
| torrent seeders | up to 5 (log scale); 0 seeders is rejected |
| usenet age | 5 (30 days), 4 (a year), 3, 2 |
| preferred protocol (setting, default usenet; "none" turns it off) | +3.5 |
| size inside the usual range | +5; implausible sizes are rejected |

The preferred protocol bonus (+3.5, `wPrefer`) is chosen against the other weights: availability (seeders or age)
is worth 0.75 to 5 points for both protocols, so at equal format and language the preferred protocol always
wins (worst case 2 + 3.5 against 5); but the best case (5 + 3.5 against 0.75) stays below the smallest step
between two formats (8 points) and far below the language bonus (20), so a better format or the right language
still wins. It is set on the Downloads settings page (Usenet / Torrent / Either, in the download clients card).

Languages are read from tags (German, Deutsch, GER, DE, English, EN and more; two and three letter codes
count only in capitals). The wanted language is the request's, else its series'. Audiobooks are rejected.
The best release the worker would grab (see the matching rules above; a single volume before any pack) is
*recommended*; the worker grabs it. A release in the wrong language can never reach the minimum.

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
downloading or importing request (`POST /requests/{id}/cancel`, owner or staff) also takes the download out of
the client, best effort: an unreachable client does not stop the cancel. The files of an unfinished download are
deleted with it; those of a finished one stay, and an import that is running is undone. Migration `0015_request_downloads.sql`.
The Requests page polls every 5 s while a request is on the move and the Downloads card every 5 s; both
stop in a hidden tab.

## Stage 4: import into the library

When a download is complete (`importing`) the import worker (`requests.Service.ImportDue`, every 30 s and
right after the poller completed a download) places its files into a managed library.

### Target library

One library per media type receives imports. An admin chooses it in Settings, Downloads, "Import into"
(`GET/PUT /requests/import-targets`, admin only; `{"manga": 3}` sets, `null` means automatic). Automatic is
the only managed library of that type, if there is exactly one. Read-only libraries are never targets.
Without a target the request fails with `No library to import into for manga...`. Table
`request_import_targets`, migration `0016_request_import.sql`.

A request made from a series page goes into the library of that series instead, if that is a managed library
of the request's media type; this also works when no target is configured. If the series is in a read-only
library (or one of another type), the target is used as above.

### Picking the files

The download path (a file or a folder, searched recursively) is looked at for the formats a release of
the media type is scored for (books: EPUB, AZW3, MOBI, PDF; manga and comics: CBZ, CBR, CB7, PDF, EPUB).
Samples, hidden files, nfo, txt and images are ignored. Nothing is unpacked, except when no such file exists
and the download holds a single ZIP, RAR or 7z that contains exactly one book or comic file; that file is
extracted. Several archives, or one with several files, fail with a clear message.

- Book: one file, by the format preference of `score.go`, then by how well the file name fits the title, then size.
- Manga and comic with a requested volume: the files whose volume number (read from the name like the scanner
  does) is that volume, best format wins; a single file without any number is taken as that volume. None
  matches: failed, naming what the download holds.
- Manga and comic without a volume: every volume of the download, the best format of each.

### Placing

The name follows the scanner's layout (`library.Place`): books `Author/Title (Year).ext` or
`Author/Series/NN - Title.ext`, manga `Series/Series v01.ext`, comics `Series (Year)/Series #001 (Year).ext`.
If the request belongs to a series of the library that has a folder, that folder is used, also when it lies in
an additional folder of the library. The templates also get what the library already knows of that series (year,
publisher, language, status, number of volumes, known volume titles).

**The final name.** The metadata is often found only after the import, so Tsundoku renames the imported files
(never converting them) until it has: after each lookup and every 30 seconds, for at least 10 minutes and at
most 24 hours after the import. It waits while a first lookup, a conversion or a file write-back of the book is
pending or running. Volumes of the same series that requests placed earlier follow (new series title or year, a
one-shot that got a second volume). Files that were there before, or that somebody moved, are only renamed by
[Organise](conversion.md#organise-a-library); a series with such files in its folder stays in that folder. A
name that is already taken is left as it is.

- Torrents: hard link when both folders are on the same file system, else copy, so the client keeps seeding.
- Usenet: moved (link and delete the source; copy and delete across file systems).
- A file never replaces another one. If the same volume (same number, or same title for a single book) is
  already in the folder, in any format, nothing is added, and the request becomes `available` with
  `already in library`. A better format is not swapped in; do that by hand.

Then the library is scanned. If the scan did not put an imported book into the series of the request (the naming
template has no series folder, or another series of the same name owns the folder), the importer moves it
there, as *Change series* does, keeping the volume number; such a book keeps this series in later scans
(`series_manual`). A volume that was there already is only moved if nobody chose its series and it is in no
series or in one of the same name, as after an import that stopped half way. A series left empty is removed.

Then the request's provider and ID are stored as the provider ID of the new
series (manga, comics) or volume (books) and a metadata refresh is queued, so the metadata job matches that title.
`series_id` and `book_id` of the request point at what was imported (the Available row opens the series, or the
book if it has none); the status is `available` with `Imported into <library>`. Writing metadata into files and NFOs
is left to the managed-library writeback as for every file.

After the import a client with "remove after import" set (default on for usenet, off for torrents) removes the
download, with its files, from the client.

Afterwards the empty download folder is removed: the folder of the download (a usenet job folder, whose
files were moved), its empty subfolders and the folders above it that have become empty, up to but never
including the client's download root (the local side of its path mapping) and its category folder. Only
folders that really are empty go; leftover files (an NFO, samples) keep their folder, and a torrent that
is still seeding keeps everything. Without a path mapping only the download's own folder is considered.
Nothing outside the download path is touched.

### Errors and retry

A download that is not at the stored path (usually a wrong path mapping of the client), permission denied,
no matching file or no target library: `failed` with a detail that names the path and the path mapping where
it matters. Problems that may pass (library folder unavailable, scan failed, database) leave the request in
`importing` with `import postponed, trying again`, retried after a minute, five times in all. Readers see
`import failed` instead of the details (they name server folders).

`POST /requests/{id}/import` (librarian, admin) puts a `failed` or `importing` request that has a finished download back to
`importing` for the worker (409 otherwise). Requests carry `book_id` and `can_retry_import`; clients carry
`remove_after_import`.


## Stage 5: missing volumes and watched series

### Where the volume information comes from

Volumes a series is known to have come from the metadata that is already stored:

- `series.total_volumes` (the numbers 1 to the total are known volumes), set by a provider or by hand in the
  metadata editor. A manual value locks the field, so a provider no longer overwrites it.
- Table `series_known_volumes` (migration `0017_series_watch.sql`): the volume list a provider delivers with a series,
  with the release date where it has one. Every metadata job that fetched the series replaces it, and sets
  `series.volumes_checked_at`. The first provider in priority order that knows a number wins; a later one may add its date.

| Provider | Total | Volume list with dates |
|----------|-------|------------------------|
| AniList | yes (`volumes`; null while a series is releasing, then nothing is set) | no |
| MangaUpdates | yes, from the status text ("12 Volumes (Complete)") | no |
| MangaDex | yes (last volume), if given | volumes that have a cover, without dates |
| ComicVine | `count_of_issues` | issues with number and store or cover date (future dates become announced volumes) |
| Metron | issue count | issues with number and date |
| Hardcover | `primary_books_count` | series positions with release date |
| Open Library, DNB, Goodreads, Amazon, Kobo | no | no |

Totals describe the series at the provider (usually the original edition), which can differ from the edition in
the library; set the total by hand then. In practice only ComicVine, Metron and Hardcover give release dates, so
announced volumes of manga normally need a manual entry or one of those providers. Nothing was checked against live
services from the sandbox; the provider tests use fixtures.

### Hand-kept volumes

Staff edit the list by hand (series page, menu "Edit volumes"). Hand data lives in `series_manual_volumes`
(migration `0039`), apart from `series_known_volumes` and `series_volume_lookups`, which metadata jobs replace, so a
metadata run or rescan never touches it. A row holds only overrides (empty title, author or date: take the provider's
value) plus `hidden` (a wrong provider volume) and `added` (a volume no provider lists).

`Store.SeriesVolumes` lays the table over the providers' data after the lookups: hidden numbers leave `Known`,
`Titles`, `Sources` and the `1..Total` expansion of `PlanVolumes` (`VolumeInfo.Hidden`); a hand title or date wins;
added numbers are known even beyond the total (`VolumeInfo.Added`) and are never extras if whole; hand authors are in
`VolumeInfo.ManualAuthors` and used as the author of a request for that volume. `Store.ProviderVolumes` is the same
without the overlay. The per-volume lookups skip hidden and hand-titled numbers.

Volumes in the library are not stored there: their edits go through `metadata.Service.Edit` on the book (manual and
locked, written back like the edit sheet). The total goes through a series patch (manual, locked); `reset_total`
unlocks it and resets the field like the metadata editor.

| Method and path | Purpose |
|-----------------|---------|
| `GET /series/{id}/volumes-edit` | `total`, `total_manual`, `total_locked`, `provider_total` (`value`, `provider`; only while the total is not manual), and `rows` by number: `status` (`owned`, `missing`, `announced`, `extra`; empty if hidden), `owned` (`id`, `title`, `authors`, `release_date`, `edited`), `provider` (`title`, `author`, `release_date`, `sources`), `manual`, `hidden`, `added`; `unlisted` (`number`, `title`, `release_date`): known volumes without a row (undated ones outside the total, number 0); librarian, admin |
| `PUT /series/{id}/volumes` | `{"total": n/null, "reset_total": bool, "volumes": [{number, title, author, release_date, hidden, added, book_id?, new_number?}], "removed": [numbers]}`; at most 1000 rows; answers like the GET. A row without overrides that is not hidden or added is deleted. For a row with `book_id` the values are those of the book (an empty title is ignored, an empty author or date clears it); librarian, admin |

### Missing, requested, announced

`requests.PlanVolumes` (a pure function) computes, from the total, the list, the volume numbers in the library and
the active requests of the series:

- Known volumes: the whole numbers 1 to the total (at most 1000) and every listed volume. A listed volume without a
  date counts only if the total is unknown or it lies within it. Zero and negative numbers are no volumes.
  A decimal such as 10.5 is known only if a provider lists it; a decimal in the library never counts as 10 or 11.
- A known volume whose date is ahead (a month or year counts once it is over) is **announced**, unless owned.
- **Missing** = released known volumes, minus volumes in the library, minus volumes with an active request.
- **Extras** are known volumes outside the series proper: every fraction (0.5, 1.5, 10.5), and, when the metadata
  status is `ended` and the total is known, every whole number beyond the total (a running series may just have a
  lagging total, so there such numbers stay normal volumes). Extras that are neither owned nor requested are listed in
  `extras` (released or not), never in `missing` or `announced`. They are not requested by "Request missing" and never by
  the watcher, and `complete` ignores them. A request that names one explicitly is allowed. Owned extras are shelved as usual.
- **Marked complete** (`series.marked_complete`, migration `0033`): staff can mark a series as complete. Then `missing`,
  `announced` and `extras` are empty, `complete` is true, `can_watch` is false, the watch is removed and cannot be switched
  on (409). Taking the mark away restores everything.
- Without total and list nothing is missing: gaps are not guessed from the numbers in the library (chapter numbering).

Books of the series that the user may not see by age limit still count as owned, so they do not show up as gaps.

### Watched series

Table `series_watch` (who switched it on, `baseline`, `last_refresh_at`). Only librarians and admins may
switch it (readers may request volumes, and see a note that the series is watched; they do not see by whom).
The **baseline** is the highest volume number that exists when watching begins (in the library, or released per
metadata); it is set by the first check if nothing was known yet. Gaps below it stay a manual "Request missing".

**Finished series**: when the metadata status is `ended` and the series is complete (volume information known, nothing
missing, nothing announced), the watch is switched off automatically (in `CheckSeries`, so by the hourly pass and
after each metadata job), and `can_watch` is false so the switch is hidden. A finished series with gaps shows a
"Load missing volumes" button (`POST /series/{id}/request-missing`) instead of the switch. An unknown status never
counts as finished.

The watcher (`requests.Service.CheckWatched`, started with the server) runs hourly: it queues a metadata refresh for
each watched series that has not been refreshed for 24 hours, and checks every watched series. It is also called
right after a metadata job of a series (`metadata.Service.AfterSeriesRefresh`) and when watching is switched on.
A check requests each missing volume that is above the baseline, released (date reached, or listed or counted by a
provider without a date) and that **no request ever named** (so cancelled or failed ones are not repeated). The requests
are `approved`, in the name of whoever switched watching on (the first active admin if that account is gone), with
`series_id`, series title and author, media type and language of the series.

### API

| Method and path | Purpose |
|-----------------|---------|
| `GET /missing-volumes?library=<id>&kind=book\|manga\|comic` | librarian, admin; both parameters optional. `items` (series with at least one missing or requested, not yet arrived volume, and series with an unknown number of volumes, by title: `series_id`, `library_id`, `title`, `author`, `author_id`, `media_type`, `cover_url`, `total`, `have`, `unknown`, `shelf`, `expected`, `finished`, `missing`, `titles`, `requested`, `next`), `missing_total`, `unknown` (number of items with `unknown`). `unknown`: no total and no known volumes (hand-added ones count as known). `shelf`: owned whole volumes of the series proper. `expected`: distinct whole volumes on the shelf, missing, requested or announced up to the total (so a lagging total does not read as "20 of 20, 21 missing"); null if unknown. `have`: length of `shelf`, for unknown series all owned numbers. One-shots of unknown length are left out unless something is requested; series marked complete are always left out |
| `POST /missing-volumes/refresh?library=<id>&kind=book\|manga\|comic` | librarian, admin; same parameters and scope as the GET. Queues a metadata refresh for every series the GET reports as unknown. 202 `{"queued": n}`; 409 if nothing could be queued because no provider is enabled for the kind |
| `GET /series/{id}/volumes-status` | `total`, `checked_at`, `owned`, `missing`, `requested` (`number`, `request_id`, `status`, `progress`, `mine`), `announced` and `extras` (`number`, `date`, `title` where known; `titles` maps every known number to its title), `marked_complete`, `watched`, `watched_by` (staff), `can_watch`, `finished` (metadata status `ended`), `complete` (nothing missing or announced), `request_status` |
| `POST /series/{id}/request-missing` | `{"numbers": [..]}` (default: all missing; at most 200). One request per volume, started like any request (pending, or approved for staff and `auto_approve_requests`). Numbers that are not missing are returned in `skipped`. 201 if something was created, else 200: `created`, `existing`, `skipped` |
| `PUT /series/{id}/complete` | `{"on": bool}`; marks the series as complete (ends its watch) or undoes it; librarian, admin |
| `PUT /series/{id}/watch` | `{"on": bool}`; librarian, admin |
| `GET /requests/watched` | watched series the user may see with `next` (the next announced volume) and `missing`; librarian, admin |

All need a series the user may see (libraries and age limit; else 404).

### Web UI

The series page shows slots between the volumes on the shelf: dashed for a missing volume (with a **Request**
button), a slot with the state and progress for a requested one (the page polls every 5 s while one is on the move),
dotted for an announced one ("Out 6 Jan., will be fetched" when watched). Above the shelves: the summary, the switch
"Fetch new volumes automatically" (staff) and **Request missing (n)** (hidden when n is 0). The Requests page has the
card "New volumes automatically" in its right column (staff). Slot colours are the `--slot-*` theme tokens.
Slots show the volume's title (small, up to 3 lines, full title as tooltip) where a provider gave one. Extras are
not slots: a collapsed list "Special volumes (n)" under the shelf has number, title, date and a **Request** button each.
Staff get a quiet "Mark as complete" button in the bar while volumes are missing, announced or extra; a marked series
shows "Series marked as complete" with **Undo**.

Titles and dates of missing, announced and extra volumes come from the providers of the series and, where those are not
in the language of the series, from an extra lookup per volume (see metadata.md). Extras stand as slots like missing
volumes, in a collapsed `<details>` section.

For librarians and admins the library has a third view, **Gaps** (`?view=missing` on `/library` and `/library/{id}`), built on
`GET /missing-volumes`, in three sections: **Missing** (series with volumes to request, with **Request missing (n)** and a
volume list to request one at a time), **All requested** (series whose gaps are all requested) and **Number of volumes
unknown** (enter the total by hand, or search the providers, for all of them with `POST /missing-volumes/refresh`). Each
series shows a strip with one cell per volume. It counts by the same rules as the series page: extras, announced volumes
and series marked complete are not counted as missing. The page asks again every 15 s while a requested volume is on the
move.

## Creating a series from the search

A series hit can be created in a library before it has a single book, and its volumes requested.

- **Preview** `GET /requests/series?type=&ref=<provider>:<id>&ref=...&lang=` (1 to 5 refs, the `refs` of a hit)
  reads the entries in parallel and merges them (each value from the first entry that has it). It answers
  `title`, `authors`, `author`, `year`, `summary`, `cover`, `status`, `total` (null: unknown), `sources`,
  `failed`, `volumes` (`number`, `title`, `author`, `date`, `released`, `extra`; the numbers 1 to the total and
  the listed ones, without box sets and collections), `series_id`, `libraries` (managed, visible), `library_id`
  (the import target, else the only one, else null), `language` (most common one of that library's books, else
  `lang`), `request_status` and `can_watch`. 404 if no entry exists, 502 if none could be read for the time being.
- **Create** `POST /requests/series` with `media_type`, `refs`, `library_id`, `lang`, `language` (wanted language
  of series and releases, empty: no matter), `total` (1 to 1000; only used when the providers know no volumes),
  `numbers` (at most 200) and `watch`. The server reads the providers again. A series the library already has (by
  provider ID, else same name without another author) is used and keeps its data. Released volumes and extras are
  requested as usual; other numbers, and volumes in the library, come back in `skipped`. Staff may send no numbers
  (only create the series); `watch` is ignored for readers. 201 (created) or 200: `series_id`, `library_id`,
  `created`, `requested`, `existing`, `skipped`; 400 names the `field` (`library_id`, `refs`, `numbers`, `total`,
  `language`, `media_type`).
- A new series gets the entries as confirmed matches, the provider IDs and the volume list, and a metadata job
  fetches cover, banner and the rest. A language chosen (or left open) here is not changed by providers.
- **Without books** (`series.wanted`, migration `0044`): a series created by a librarian or admin (1) is kept
  until removed by hand; one created by a reader (2) only while it has an active or failed request, and until a
  request is approved only staff and its requesters see it. Once it has books, the next scan makes it an ordinary
  series; a new folder of its name adopts it. OPDS lists leave series without books out.
- **Remove** `DELETE /series/{id}` (librarian, admin): only without books (else 409); its active requests are
  cancelled.

Book hits that only share a series name (no series hit) are grouped in a card, whose button requests one hit per
open volume number with `POST /requests`, one after another, and stops at the first error.
