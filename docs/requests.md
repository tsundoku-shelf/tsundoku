# Requests

Users ask for a title they miss; Tsundoku searches the indexers through **Prowlarr**, sends the
release you or the system pick to a **download client**, and imports the finished download into the
right library. This page describes the plan and, in detail, the part that exists so far.

## Stages

| Stage | What | State |
|-------|------|-------|
| 1 | **Settings**: connections to Prowlarr and to download clients, tested and stored (admins) | done |
| 2 | **Requests page**: users file requests, see their state; admins approve (users with `auto_approve_requests` skip that) | planned |
| 3 | **Search and download**: search Prowlarr per media type, rank releases, hand the best one to a client, follow its progress | planned |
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
