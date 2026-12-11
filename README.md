# Tsundoku 📚

[![CI](https://img.shields.io/github/actions/workflow/status/tsundoku-shelf/tsundoku/ci.yml?branch=main&label=CI)](https://github.com/tsundoku-shelf/tsundoku/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/tsundoku-shelf/tsundoku?include_prereleases)](https://github.com/tsundoku-shelf/tsundoku/releases)
[![Container image](https://img.shields.io/badge/ghcr.io-tsundoku--shelf%2Ftsundoku-blue?logo=docker&logoColor=white)](https://github.com/tsundoku-shelf/tsundoku/pkgs/container/tsundoku)
[![License: AGPL-3.0](https://img.shields.io/github/license/tsundoku-shelf/tsundoku)](LICENSE)

> *積ん読 (tsundoku)*: buying books and letting them pile up unread.

Tsundoku is a self-hosted library and reader for **books, manga and comics**. It manages your
collection as bookshelves, fetches metadata from several providers, converts files into the format you
choose for each library, takes requests through **Prowlarr**, syncs with **Kobo** e-readers, and ships a
reader that runs in the browser as an **installable PWA**. One Go binary, one SQLite file, no other
services.

![The Tsundoku library in the Paper theme](docs/screenshots/shelf-paper.png)

## Features

**Library**

- Libraries for books, manga and comics with series, volumes, authors and reading progress, shown as
  bookshelves ([shelves](docs/library.md), [phone layout](docs/phone-layout.md)).
- Scans EPUB, PDF, MOBI/AZW3, CBZ, CBR and CB7 folders without moving anything; changes are picked up
  on a schedule or on request ([scanning](docs/scanning.md)).
- Two themes, **Paper** (light, serif, wooden shelf) and **Ink** (black and white with a signal colour,
  comic shop shelf), each in light, dark or system mode ([themes](docs/themes.md)).
- Full-text search across titles, series, authors and more ([search](docs/search.md)), author pages
  with portraits and bibliographies.
- Series and authors are also stored on disk (`series.nfo`, `author.nfo`, OPF and ComicInfo.xml
  inside the files), so the collection stays complete without Tsundoku ([NFO files](docs/nfo.md)).

**Reading**

- EPUB, MOBI and FB2 through foliate-js, PDF through PDF.js, and an own reader for manga and comics
  (single page, double page, right-to-left, webtoon scroll) ([reader](docs/reader.md)).
- Page turns that follow your finger, many paper colours and fonts, margins, line spacing and more;
  settings are kept per user.
- Offline dictionary and word hints for German and English: tap and hold or double-click a word
  ([dictionary](docs/dictionary.md)).
- Installable PWA: add it to your phone's home screen and save books for offline reading
  ([offline](docs/offline.md)).
- Reading progress per user and per book, with a "continue reading" shelf.

**Managing**

- **Metadata** from Open Library, Apple Books, Deutsche Nationalbibliothek, Google Books, Hardcover,
  ISBNdb, AniList, MangaDex, MangaUpdates, ComicVine, Metron and more, merged field by field, with a
  review queue and an Identify dialog ([metadata](docs/metadata.md)).
- **Conversion** into one target format per library (for example everything to EPUB or CBZ), with
  **naming templates** and an **Organise** preview that lists every rename and conversion before
  anything is touched ([conversion](docs/conversion.md)).
- **Requests**: search through Prowlarr and hand off to qBittorrent, Transmission, Deluge, SABnzbd or
  NZBGet; finished downloads are imported automatically ([requests](docs/requests.md)).

**Devices and sharing**

- **Kobo sync**: books as KEPUB, covers and reading progress, both ways ([Kobo](docs/kobo.md)).
- **OPDS** catalog for e-reader and comic apps, including page streaming ([OPDS](docs/opds.md)).
- Multiple users with roles (admin, librarian, reader), visible libraries per user and age rating
  limits.

**Accounts and security**

- Passwords hashed with Argon2id, server-side sessions, login throttling, passkeys, TOTP with recovery
  codes, single sign-on with OpenID Connect (Authelia, Authentik, Keycloak and others) and app
  passwords for OPDS and Kobo ([authentication](docs/authentication.md)).
- The interface is available in English and German; adding a language takes one JSON file
  ([translations](#translations)).

## Screenshots

| Paper | Ink |
|:---:|:---:|
| <img src="docs/screenshots/shelf-paper.png" alt="Library in the Paper theme" width="400"><br>The library | <img src="docs/screenshots/shelf-ink.png" alt="Library in the Ink theme, dark" width="400"><br>The library, dark |
| <img src="docs/screenshots/series-paper.png" alt="A series page in the Paper theme" width="400"><br>A series | <img src="docs/screenshots/series-ink.png" alt="A series page in the Ink theme" width="400"><br>A series |
| <img src="docs/screenshots/book-paper.png" alt="A book page in the Paper theme" width="400"><br>A book | <img src="docs/screenshots/book-ink.png" alt="A book page in the Ink theme" width="400"><br>A book |
| <img src="docs/screenshots/reader-book-paper.png" alt="The EPUB reader in the Paper theme" width="400"><br>The book reader | <img src="docs/screenshots/reader-book-ink.png" alt="The EPUB reader in the Ink theme" width="400"><br>The book reader |
| <img src="docs/screenshots/reader-comic-paper.png" alt="The comic reader in the Paper theme" width="400"><br>The comic reader | <img src="docs/screenshots/reader-comic-ink.png" alt="The comic reader in the Ink theme" width="400"><br>The comic reader |
| <img src="docs/screenshots/shelf-comics-paper.png" alt="A comics library in the Paper theme" width="400"><br>Comics | <img src="docs/screenshots/shelf-comics-ink.png" alt="A comics library in the Ink theme" width="400"><br>Comics |
| <img src="docs/screenshots/phone-paper.png" alt="The library on a phone, Paper theme" width="160"><br>On a phone | <img src="docs/screenshots/phone-ink.png" alt="The library on a phone, Ink theme, dark" width="160"><br>On a phone, dark |

The demo library in these screenshots consists only of public-domain works.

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

With plain Docker:

```sh
docker run -d --name tsundoku -p 8080:8080 -v "$PWD/data":/data -v /path/to/library:/library -v /path/to/downloads:/downloads --restart unless-stopped ghcr.io/tsundoku-shelf/tsundoku:latest
```

### Image tags

| Tag | Contents |
|---|---|
| `latest` | the newest release |
| `x.y.z` (for example `0.1.0`) | that exact release, pinned |
| `edge` | the current `main` branch, may contain unfinished work |

Images are published for `linux/amd64` and `linux/arm64` (so Raspberry Pi 4/5 and Apple silicon
hosts work).

## Configuration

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
| `TSUNDOKU_OIDC_*` | (none) | single sign-on, see [authentication](docs/authentication.md#single-sign-on-openid-connect) |
| `TSUNDOKU_TRUSTED_PROXIES` | (none) | reverse proxies allowed to set `X-Forwarded-For`, e.g. `172.16.0.0/12` ([why](docs/authentication.md#behind-a-reverse-proxy)) |

Libraries, metadata providers, download clients and users are set up in the web interface.

### Reverse proxy and HTTPS

For anything beyond your home network, put Tsundoku behind a reverse proxy that terminates HTTPS
(Caddy, Traefik, nginx and so on). Passkeys and the installable PWA need HTTPS (`localhost` is the
exception), and passkeys are bound to the host name, so set `TSUNDOKU_PUBLIC_URL` to the address users
actually open, for example `https://books.example.com`. Set `TSUNDOKU_TRUSTED_PROXIES` to the proxy's
address or network so login throttling sees the real client addresses; see
[authentication](docs/authentication.md#behind-a-reverse-proxy).

## Updating

```sh
docker compose pull
docker compose up -d
```

Database migrations run on startup. Pin a version tag such as `0.1.0` if you prefer to update on your
own schedule, and read [CHANGELOG.md](CHANGELOG.md) before a bigger step.

## Backups

Back up the whole `/data` folder (`./data` in the compose file) and keep its files together: it holds
the SQLite database, covers and caches, and **`secret.key`**, which encrypts stored secrets
(provider and download client credentials, passkey and TOTP secrets). A database without its `secret.key` cannot be fully
restored. Stop the container, or use a file system snapshot, while you copy. Your library folders hold
your files and are backed up like any other media; metadata is also stored next to them
([NFO files](docs/nfo.md)).

## Development

Requirements: Go 1.26+, Node.js 22+. See [CONTRIBUTING.md](CONTRIBUTING.md) for how to contribute.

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
                     convert, metadata, nfo, requests, dictionary
web/                 PWA (React + Vite), embedded into the binary
web/src/locales/     UI translations
docs/                design and behaviour notes for each area
scripts/demo-library builds the public-domain demo library and the README screenshots
```

### Regenerating the screenshots

`scripts/demo-library/` builds a demo library from public-domain works (first-edition covers and comic scans from
Wikimedia Commons, texts from Project Gutenberg; see `scripts/demo-library/SOURCES.md`), runs a throw-away server on it and takes the
screenshots with Playwright. See the script headers for the steps.

## Translations

The interface is available in English and German. To add a language, copy `web/src/locales/en.json` to
`web/src/locales/<code>.json`, translate the values and register the file (plus its own-language name
for the language picker) in `web/src/i18n.ts`. Run `npm run check:i18n` in `web/` to catch missing or
extra keys, mismatched `{{variables}}` and empty values; CI runs it too. Pull requests with new
languages are welcome.

## Security

Please do not report vulnerabilities in public issues; see [SECURITY.md](SECURITY.md) for how to reach
us privately.

## Third-party data

- Dictionaries: [Wiktionary](https://www.wiktionary.org/) via [kaikki.org](https://kaikki.org/) / Wiktextract, CC BY-SA 4.0, downloaded by an admin.
- Word frequencies: [wordfreq](https://github.com/rspeer/wordfreq), CC BY-SA 4.0, downloaded by an admin.
- Part-of-speech models (`internal/dictionary/postag/models/`): derived from [UD German-GSD](https://github.com/UniversalDependencies/UD_German-GSD)
  and [UD English-EWT](https://github.com/UniversalDependencies/UD_English-EWT), CC BY-SA 4.0, see the `NOTICE.md` there.
  Details in [docs/dictionary.md](docs/dictionary.md).

## License

Tsundoku is licensed under the [AGPL-3.0](LICENSE). Licenses and notices of bundled third-party
components are listed in [NOTICE.md](NOTICE.md).
