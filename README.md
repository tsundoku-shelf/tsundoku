<p align="center">
  <br>
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/badges/wordmark-dark.svg"><img src="docs/badges/wordmark.svg" height="96" alt="Tsundoku 積ん読"></picture>
  <br><br>
</p>

<h3 align="center">Your books, manga and comics on a shelf of your own.</h3>

<p align="center">
  A self-hosted library and reader for <b>books, manga and comics</b>.<br>
  Bookshelves, metadata from many sources, Kobo sync and a reader that installs as a PWA.<br>
  One Go binary, one SQLite file, no other services.
</p>

<p align="center">
  <a href="#quick-start"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/badges/docker-dark.svg"><img src="docs/badges/docker.svg" height="56" alt="Run with Docker"></picture></a>
  &nbsp;
  <a href="https://github.com/tsundoku-shelf/tsundoku/releases/latest"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/badges/github-dark.svg"><img src="docs/badges/github.svg" height="56" alt="Download from GitHub releases"></picture></a>
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> &middot;
  <a href="docs/">Documentation</a> &middot;
  <a href="CHANGELOG.md">Changelog</a> &middot;
  <a href="https://github.com/tsundoku-shelf/tsundoku/issues/new/choose">Report a bug</a>
</p>

<p align="center">
  <a href="https://github.com/tsundoku-shelf/tsundoku/releases/latest"><img src="https://img.shields.io/github/v/release/tsundoku-shelf/tsundoku?include_prereleases&sort=semver&style=flat" alt="Latest release"></a>
  <a href="https://github.com/tsundoku-shelf/tsundoku/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/tsundoku-shelf/tsundoku/ci.yml?branch=main&label=CI&style=flat" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/tsundoku-shelf/tsundoku?style=flat" alt="License: AGPL-3.0"></a>
</p>

<p align="center">
  <img src="docs/screenshots/shelf-paper.png" width="800" alt="The Tsundoku library in the Paper theme">
</p>

> [!NOTE]
> Tsundoku is young and still growing. If something does not work, please [report it](https://github.com/tsundoku-shelf/tsundoku/issues/new/choose).

*積ん読 (tsundoku)*: buying books and letting them pile up unread.

## Features

<table>
<tr>
<td valign="top" width="50%">

**Library**
- Shelves with covers, series, progress and "continue reading" ([library](docs/library.md), [phone layout](docs/phone-layout.md))
- Themes *Paper* (light, serif, wooden shelf) and *Ink* (black and white with a signal colour), each in light, dark or system mode ([themes](docs/themes.md))
- Scans EPUB, PDF, MOBI/AZW3, CBZ, CBR and CB7 folders in place, on a schedule or on request ([scanning](docs/scanning.md))
- Full-text search, author pages with portraits and bibliographies ([search](docs/search.md))
- Series and authors also stored on disk as NFO, OPF and ComicInfo.xml, so nothing is locked in ([NFO files](docs/nfo.md))

**Reader**
- EPUB, MOBI, FB2 (foliate-js), PDF (PDF.js), manga and comics ([reader](docs/reader.md))
- Paper colours, fonts, margins and spacing, kept per user
- Single page, double page spreads, right-to-left and webtoon scroll
- Offline dictionary and word hints, German and English ([dictionary](docs/dictionary.md))
- Books read aloud by your device, or by natural voices on your own server ([read aloud](docs/admin/read-aloud.md))
- Reading progress per user and per book

**Metadata and conversion**
- Open Library, Google Books, AniList, MangaDex, ComicVine and 10 more, merged field by field with a review queue and Identify dialog ([metadata](docs/metadata.md))
- Convert to one target format per library, with naming templates and an Organise preview of every change ([conversion](docs/conversion.md))

</td>
<td valign="top" width="50%">

**Requests**
- Search through Prowlarr, download with qBittorrent, Transmission, Deluge, SABnzbd or NZBGet; finished downloads are imported automatically ([requests](docs/requests.md))

**Devices and sync**
- Kobo sync: KEPUB books, covers and reading progress, both ways ([Kobo](docs/kobo.md))
- OPDS catalog for e-reader and comic apps, with page streaming ([OPDS](docs/opds.md))
- Installable PWA with books saved for offline reading ([offline](docs/offline.md))

**Users and security**
- Roles admin, librarian and reader, with visible libraries per user and age rating limits
- Argon2id passwords, server-side sessions, login throttling, passkeys, TOTP with recovery codes
- Single sign-on with OpenID Connect (Authelia, Authentik, Keycloak and others), app passwords for OPDS and Kobo ([authentication](docs/authentication.md))

**Languages**
- English and German; a new language is one JSON file ([translations](#contributing))

</td>
</tr>
</table>

## Screenshots

The demo library consists only of public-domain works.

<table>
<tr><th width="50%">Paper</th><th width="50%">Ink</th></tr>
<tr>
<td><img src="docs/screenshots/shelf-paper.png" alt="Books on a shelf in the Paper theme"></td>
<td><img src="docs/screenshots/shelf-ink.png" alt="Books on a shelf in the Ink theme, dark"></td>
</tr>
<tr>
<td><img src="docs/screenshots/reader-book-paper.png" alt="The EPUB reader in the Paper theme"></td>
<td><img src="docs/screenshots/reader-book-ink.png" alt="The EPUB reader in the Ink theme"></td>
</tr>
</table>

<details>
<summary><b>More screenshots</b></summary>
<br>

<table>
<tr><th width="50%">Paper</th><th width="50%">Ink</th></tr>
<tr>
<td><img src="docs/screenshots/shelf-comics-paper.png" alt="A comics library in the Paper theme"></td>
<td><img src="docs/screenshots/shelf-comics-ink.png" alt="A comics library in the Ink theme"></td>
</tr>
<tr>
<td><img src="docs/screenshots/reader-manga-paper.png" alt="The manga reader in the Paper theme, showing a double-page spread of Hokusai Manga read right to left"></td>
<td><img src="docs/screenshots/reader-manga-ink.png" alt="The manga reader in the Ink theme, showing the same double-page spread"></td>
</tr>
<tr>
<td><img src="docs/screenshots/series-paper.png" alt="A series page in the Paper theme"></td>
<td><img src="docs/screenshots/series-ink.png" alt="A series page in the Ink theme"></td>
</tr>
<tr>
<td><img src="docs/screenshots/book-paper.png" alt="A book page in the Paper theme"></td>
<td><img src="docs/screenshots/book-ink.png" alt="A book page in the Ink theme"></td>
</tr>
<tr>
<td align="center"><img src="docs/screenshots/phone-paper.png" width="200" alt="The library on a phone, Paper theme"></td>
<td align="center"><img src="docs/screenshots/phone-ink.png" width="200" alt="The library on a phone, Ink theme"></td>
</tr>
</table>

</details>

## Quick start

You need Docker with Compose. Create a `docker-compose.yml`:

```yaml
services:
  tsundoku:
    image: ghcr.io/tsundoku-shelf/tsundoku:latest
    container_name: tsundoku
    ports:
      - "8080:8080"
    volumes:
      - ./data:/data                  # database, secret.key, covers, cache (back up together)
      - /path/to/library:/library     # your books, manga and comics
      - /path/to/downloads:/downloads # where your download client puts finished files
    # environment:
    #   # The address you open Tsundoku at; passkeys are bound to it (needs HTTPS).
    #   TSUNDOKU_PUBLIC_URL: https://books.example.com
    #   # Behind a reverse proxy: its address or network.
    #   TSUNDOKU_TRUSTED_PROXIES: 172.16.0.0/12
    restart: unless-stopped
```

Adjust the two paths, then start it and read the one-time setup token from the log:

```sh
docker compose up -d
docker logs tsundoku        # shows the setup token
```

Open <http://localhost:8080>, enter the token and create the admin account. Then add your libraries
(for example `/library/books` as a book library) under **Account menu, Libraries**; Tsundoku scans
them right away. `/downloads` is only needed for requests.

> [!TIP]
> For anything beyond your home network, put Tsundoku behind a reverse proxy with HTTPS and set `TSUNDOKU_PUBLIC_URL` to the address you open. Passkeys are bound to that host name.

<details>
<summary><b>docker run</b></summary>

```sh
docker run -d --name tsundoku -p 8080:8080 -v "$PWD/data":/data -v /path/to/library:/library -v /path/to/downloads:/downloads --restart unless-stopped ghcr.io/tsundoku-shelf/tsundoku:latest
```

</details>

<details>
<summary><b>Image tags</b></summary>

| Tag | Contents |
|---|---|
| `latest` | the newest release |
| `x.y.z` (for example `0.1.0`) | that exact release, pinned |
| `edge` | the current `main` branch, may contain unfinished work |

Images are published for `linux/amd64` and `linux/arm64` (so Raspberry Pi 4/5 and Apple silicon
hosts work).

</details>

<details>
<summary><b>Requirements</b></summary>

| | |
|:---|:---|
| **Server** | Docker on `linux/amd64` or `linux/arm64` (Raspberry Pi 4/5 and Apple silicon work), or a binary you build yourself (see [Contributing](#contributing)) |
| **Browser** | Any current browser; passkeys and the PWA need HTTPS (`localhost` is the exception) |
| **Optional** | Prowlarr and a download client for requests; Calibre, kepubify and MuPDF for conversion (the Docker image includes them) |

</details>

<details>
<summary><b>Configuration</b></summary>

Tsundoku is configured through environment variables:

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_ADDR` | `:8080` | HTTP listen address |
| `TSUNDOKU_DATA_DIR` | `./data` (`/data` in the image) | database, covers and cache |
| `TSUNDOKU_SCAN_INTERVAL` | `1h` | how often all libraries are rescanned (`30m`, `6h`, `0` = only at startup and on request) |
| `TSUNDOKU_METADATA_REFRESH_INTERVAL` | `168h` | how old fetched metadata gets before it is refreshed (`24h`, `7d`, `0` = never; [details](docs/metadata.md)) |
| `TSUNDOKU_CONVERT_WORKERS` | `1` | format conversions that run at the same time (1 to 32; [details](docs/conversion.md)) |
| `TSUNDOKU_CONVERT_TIMEOUT` | `10m` | longest run of one external conversion tool (`30m`, `1h`) |
| `TSUNDOKU_PUBLIC_URL` | (none) | address users open, e.g. `https://books.example.com`; passkeys are bound to its host name |
| `TSUNDOKU_KOBO_STORE_PROXY` | `true` | pass a Kobo e-reader's store requests on to the real Kobo store (`false` or `0` = never contact it; [details](docs/kobo.md#the-kobo-store)) |
| `TSUNDOKU_DICTIONARY_URL_DE`, `TSUNDOKU_DICTIONARY_URL_EN` | kaikki.org dumps | where the offline dictionaries for the reader are downloaded from (http(s) or `file://`; [details](docs/dictionary.md)) |
| `TSUNDOKU_WORDFREQ_URL_DE`, `TSUNDOKU_WORDFREQ_URL_EN` | wordfreq `large_*.msgpack.gz` on GitHub | where the word frequency lists for the reader's word hints are downloaded from while installing a dictionary (http(s) or `file://`; [details](docs/dictionary.md)) |
| `TSUNDOKU_HINTS_URL_DE`, `TSUNDOKU_HINTS_URL_EN` | `hints-*.jsonl.gz` of tsundoku-dictionaries on GitHub | where the word hint annotations (level and short explanation per word sense) are downloaded from while installing a dictionary (http(s) or `file://`; [details](docs/dictionary.md)) |
| `TSUNDOKU_VOICE_URL`, `TSUNDOKU_VOICE_KEY`, `TSUNDOKU_VOICE_CACHE_MB` | (off), (none), `2048` | optional voice service for reading aloud and the size of its audio cache ([details](docs/admin/read-aloud.md)) |
| `TSUNDOKU_OIDC_*` | (none) | single sign-on, see [authentication](docs/authentication.md#single-sign-on-openid-connect) |
| `TSUNDOKU_TRUSTED_PROXIES` | (none) | reverse proxies allowed to set `X-Forwarded-For`, e.g. `172.16.0.0/12` ([why](docs/authentication.md#behind-a-reverse-proxy)) |

Libraries, metadata providers, download clients and users are set up in the web interface.

#### Reverse proxy and HTTPS

For anything beyond your home network, put Tsundoku behind a reverse proxy that terminates HTTPS
(Caddy, Traefik, nginx and so on). Passkeys and the installable PWA need HTTPS (`localhost` is the
exception), and passkeys are bound to the host name, so set `TSUNDOKU_PUBLIC_URL` to the address users
actually open, for example `https://books.example.com`. Set `TSUNDOKU_TRUSTED_PROXIES` to the proxy's
address or network so login throttling sees the real client addresses; see
[authentication](docs/authentication.md#behind-a-reverse-proxy).

</details>

<details>
<summary><b>Updates</b></summary>

```sh
docker compose pull
docker compose up -d
```

Database migrations run on startup. Pin a version tag such as `0.1.0` if you prefer to update on your
own schedule, and read [CHANGELOG.md](CHANGELOG.md) before a bigger step.

</details>

<details>
<summary><b>Backups</b></summary>

Back up the whole `/data` folder (`./data` in the compose file) and keep its files together: it holds
the SQLite database, covers and caches, and **`secret.key`**, which encrypts stored secrets
(provider and download client credentials, passkey and TOTP secrets). A database without its `secret.key` cannot be fully
restored. Stop the container, or use a file system snapshot, while you copy. Your library folders hold
your files and are backed up like any other media; metadata is also stored next to them
([NFO files](docs/nfo.md)).

</details>

## Documentation

- [Library and shelves](docs/library.md), [phone layout](docs/phone-layout.md), [themes](docs/themes.md)
- [Scanning](docs/scanning.md), [search](docs/search.md), [NFO files](docs/nfo.md)
- [Reader](docs/reader.md), [read aloud](docs/speech.md), [dictionary](docs/dictionary.md), [offline](docs/offline.md)
- [Metadata](docs/metadata.md), [conversion](docs/conversion.md), [requests](docs/requests.md)
- [Kobo](docs/kobo.md), [OPDS](docs/opds.md), [authentication](docs/authentication.md)
- [Changelog](CHANGELOG.md)

## Contributing

Contributions are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md). Translations are welcome too: to add a
language, copy `web/src/locales/en.json` to `web/src/locales/<code>.json`, translate the values and
register the file (plus its own-language name for the language picker) in `web/src/i18n.ts`. Run
`npm run check:i18n` in `web/` to catch missing or extra keys, mismatched `{{variables}}` and empty
values; CI runs it too.

<details>
<summary><b>Building from source</b></summary>

Requirements: Go 1.26+, Node.js 22+.

```sh
make build        # builds the PWA and the Go binary into bin/tsundoku
./bin/tsundoku    # starts on http://localhost:8080

make dev-web      # Vite dev server with hot reload (proxies /api to :8080)
make test         # go vet + go test
```

Go (chi) backend, SQLite (WAL, FTS5, pure-Go driver), React/Vite/TypeScript frontend embedded into the
binary; conversion uses Calibre, kepubify and MuPDF, which the Docker image includes.

Project layout:

```
cmd/tsundoku/        server entry point
internal/            backend: config, db, auth, server (HTTP API), library (scanning), media,
                     convert, metadata, nfo, requests, dictionary, organise, writeback
web/                 PWA (React + Vite), embedded into the binary
web/src/locales/     UI translations
docs/                design and behaviour notes for each area
scripts/demo-library builds the public-domain demo library and the README screenshots
```

**Regenerating the screenshots.** `scripts/demo-library/` builds a demo library from public-domain works
(generated covers, texts from Project Gutenberg, comic scans from Wikimedia Commons), runs a throw-away
server on it and takes the screenshots with Playwright. See the script headers for the steps.

</details>

## How I build Tsundoku

Tsundoku is a hobby project. I work as a software developer, and next to my job I use Tsundoku to find out how to build software together with AI. I want to be open about what that means. Almost all code, tests and documentation are written with [Claude Code](https://claude.com/claude-code), Anthropic's coding assistant, working together with me. Every commit it worked on says so with a `Co-Authored-By: Claude` line, and today that is nearly every commit. I decide what Tsundoku does and how it looks and feels. I review the changes and test them on my own library before they ship. On top of that, every change goes through lint, tests and security scans in CI, and releases are built only by GitHub from the public source code. Tsundoku itself has no AI features and sends nothing to AI services. AI makes mistakes, and so do I. If something looks wrong, please [tell me](https://github.com/tsundoku-shelf/tsundoku/issues/new/choose).

## Support

Tsundoku is built in spare time and stays free. A [star on GitHub](https://github.com/tsundoku-shelf/tsundoku) takes one click and helps other readers find Tsundoku. If it makes your reading a little better, a coffee on Ko-fi keeps it going.

<a href="https://ko-fi.com/jeansy91"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/badges/kofi-dark.svg"><img src="docs/badges/kofi.svg" height="56" alt="Buy me a coffee on Ko-fi"></picture></a>

## Security

Please do not report vulnerabilities in public issues; see [SECURITY.md](SECURITY.md) for how to reach us privately.

## License

Tsundoku is licensed under the [AGPL-3.0](LICENSE). Licenses and notices of bundled third-party components and data (Wiktionary and wordfreq dictionaries, UD-derived part-of-speech models) are listed in [NOTICE.md](NOTICE.md) and [docs/dictionary.md](docs/dictionary.md).
Kobo, Prowlarr, qBittorrent and the other products named here are trademarks of their owners; Tsundoku is not affiliated with them.
