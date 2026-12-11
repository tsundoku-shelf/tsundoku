<p align="center">
  <br>
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/badges/wordmark-dark.svg"><img src="docs/badges/wordmark.svg" height="84" alt="Tsundoku 積ん読"></picture>
  <br><br>
</p>

<h3 align="center">Your books, manga and comics on a shelf of your own.</h3>

<p align="center">
  A self-hosted library and reader for <b>books, manga and comics</b>.<br>
  Bookshelves, metadata from many sources, Kobo sync and a reader that installs as a PWA.<br>
  One Go binary, one SQLite file, no other services.
</p>

<p align="center">
  <a href="#installation"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/badges/docker-dark.svg"><img src="docs/badges/docker.svg" height="56" alt="Run with Docker"></picture></a>
  &nbsp;
  <a href="https://github.com/tsundoku-shelf/tsundoku/releases/latest"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/badges/github-dark.svg"><img src="docs/badges/github.svg" height="56" alt="Download from GitHub releases"></picture></a>
</p>

<p align="center">
  <a href="#installation">Installation</a> &middot;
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

## A library that looks like a bookshelf

<p align="center">
  <img src="docs/screenshots/shelf-paper.png" width="49%" alt="Books on a shelf in the Paper theme">
  <img src="docs/screenshots/shelf-ink.png" width="49%" alt="Books on a shelf in the Ink theme, dark">
</p>

**Your collection, shelved.** Books, manga and comics sit on shelves with their covers, grouped into series, with reading progress and a "continue reading" shelf. [Shelves](docs/library.md) and the [phone layout](docs/phone-layout.md) are described in the docs.

- **Two themes.** *Paper* is light, serif and has a wooden shelf; *Ink* is black and white with a signal colour, like a comic shop shelf. Each comes in light, dark or system mode ([themes](docs/themes.md)).
- **Your files stay where they are.** Tsundoku scans EPUB, PDF, MOBI/AZW3, CBZ, CBR and CB7 folders without moving anything; changes are picked up on a schedule or on request ([scanning](docs/scanning.md)).
- **Findable.** Full-text search across titles, series, authors and more ([search](docs/search.md)), plus author pages with portraits and bibliographies.
- **Nothing locked in.** Series and authors are also stored on disk (`series.nfo`, `author.nfo`, OPF and ComicInfo.xml inside the files), so the collection stays complete without Tsundoku ([NFO files](docs/nfo.md)).

<p align="center">
  <img src="docs/screenshots/shelf-comics-paper.png" width="49%" alt="A comics library in the Paper theme">
  <img src="docs/screenshots/shelf-comics-ink.png" width="49%" alt="A comics library in the Ink theme">
</p>

## A reader that feels like a book

<p align="center">
  <img src="docs/screenshots/reader-book-paper.png" width="49%" alt="The EPUB reader in the Paper theme">
  <img src="docs/screenshots/reader-book-ink.png" width="49%" alt="The EPUB reader in the Ink theme">
</p>
<p align="center">
  <img src="docs/screenshots/reader-manga-paper.png" width="49%" alt="The manga reader in the Paper theme, showing a double-page spread of Hokusai Manga read right to left">
  <img src="docs/screenshots/reader-manga-ink.png" width="49%" alt="The manga reader in the Ink theme, showing the same double-page spread">
</p>

**Read in the browser, on any device.** EPUB, MOBI and FB2 open through foliate-js, PDF through PDF.js, and manga and comics in a reader of their own ([reader](docs/reader.md)).

- **Pages that follow your finger.** Many paper colours and fonts, margins and line spacing; settings are kept per user.
- **Comics and manga.** Single page, double page spreads, right-to-left and webtoon scroll; wide scans of two facing pages are shown as the spread they are.
- **A dictionary at hand.** Offline dictionary and word hints for German and English: tap and hold or double-click a word ([dictionary](docs/dictionary.md)).
- **Offline.** Install the PWA on your phone's home screen and save books for offline reading ([offline](docs/offline.md)).
- **Where you stopped.** Reading progress per user and per book.

## Every detail of a book

<p align="center">
  <img src="docs/screenshots/series-paper.png" width="49%" alt="A series page in the Paper theme">
  <img src="docs/screenshots/series-ink.png" width="49%" alt="A series page in the Ink theme">
</p>
<p align="center">
  <img src="docs/screenshots/book-paper.png" width="49%" alt="A book page in the Paper theme">
  <img src="docs/screenshots/book-ink.png" width="49%" alt="A book page in the Ink theme">
</p>

**Metadata from many sources.** Open Library, Apple Books, Deutsche Nationalbibliothek, Google Books, Hardcover, ISBNdb, AniList, MangaDex, MangaUpdates, ComicVine, Metron and more are merged field by field, with a review queue and an Identify dialog ([metadata](docs/metadata.md)).

**Conversion that shows its plan.** Convert into one target format per library (for example everything to EPUB or CBZ), with naming templates and an Organise preview that lists every rename and conversion before anything is touched ([conversion](docs/conversion.md)).

## On your phone

<p align="center">
  <img src="docs/screenshots/phone-paper.png" width="24%" alt="The library on a phone, Paper theme">
  <img src="docs/screenshots/phone-ink.png" width="24%" alt="The library on a phone, Ink theme">
</p>

**The same shelves, in your pocket.** Tsundoku installs as a PWA, so the library, the reader and your offline books are one tap away on the home screen.

## Requests and downloads

**Ask for a book, get a book.** Search through Prowlarr and hand the result to qBittorrent, Transmission, Deluge, SABnzbd or NZBGet. Finished downloads are imported automatically ([requests](docs/requests.md)).

## More features

- **Kobo sync.** Books as KEPUB, covers and reading progress, both ways ([Kobo](docs/kobo.md)).
- **OPDS.** A catalog for e-reader and comic apps, including page streaming ([OPDS](docs/opds.md)).
- **Users and roles.** Admin, librarian and reader, with visible libraries per user and age rating limits.
- **Sign-in.** Passwords hashed with Argon2id, server-side sessions, login throttling, passkeys, TOTP with recovery codes, single sign-on with OpenID Connect (Authelia, Authentik, Keycloak and others) and app passwords for OPDS and Kobo ([authentication](docs/authentication.md)).
- **Languages.** The interface is available in English and German; adding a language takes one JSON file ([translations](#translations)).

The demo library in these screenshots consists only of public-domain works.

## Requirements

| | |
|:---|:---|
| **Server** | Docker on `linux/amd64` or `linux/arm64` (Raspberry Pi 4/5 and Apple silicon work), or a binary you build yourself (see [Building](#building)) |
| **Browser** | Any current browser; passkeys and the PWA need HTTPS (`localhost` is the exception) |
| **Optional** | Prowlarr and a download client for requests; Calibre, kepubify and MuPDF for conversion (the Docker image includes them) |

## Installation

### Docker Compose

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

### docker run


```sh
docker run -d --name tsundoku -p 8080:8080 -v "$PWD/data":/data -v /path/to/library:/library -v /path/to/downloads:/downloads --restart unless-stopped ghcr.io/tsundoku-shelf/tsundoku:latest
```

> [!TIP]
> For anything beyond your home network, put Tsundoku behind a reverse proxy with HTTPS and set `TSUNDOKU_PUBLIC_URL` to the address you open. Passkeys are bound to that host name.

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
<summary><b>Updates</b></summary>

```sh
docker compose pull
docker compose up -d
```

Database migrations run on startup. Pin a version tag such as `0.1.0` if you prefer to update on your
own schedule, and read [CHANGELOG.md](CHANGELOG.md) before a bigger step.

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
<summary><b>Backups</b></summary>

Back up the whole `/data` folder (`./data` in the compose file) and keep its files together: it holds
the SQLite database, covers and caches, and **`secret.key`**, which encrypts stored secrets
(provider and download client credentials, passkey and TOTP secrets). A database without its `secret.key` cannot be fully
restored. Stop the container, or use a file system snapshot, while you copy. Your library folders hold
your files and are backed up like any other media; metadata is also stored next to them
([NFO files](docs/nfo.md)).

</details>


## Building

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

#### Regenerating the screenshots

`scripts/demo-library/` builds a demo library from public-domain works (generated covers, texts from
Project Gutenberg, comic scans from Wikimedia Commons), runs a throw-away server on it and takes the
screenshots with Playwright. See the script headers for the steps.

## How I build Tsundoku

Tsundoku is a hobby project. I work as a software developer, and next to my job I use Tsundoku to find out how to build software together with AI. I want to be open about what that means. Almost all code, tests and documentation are written with [Claude Code](https://claude.com/claude-code), Anthropic's coding assistant, working together with me. Every commit it worked on says so with a `Co-Authored-By: Claude` line, and today that is nearly every commit. I decide what Tsundoku does and how it looks and feels. I review the changes and test them on my own library before they ship. On top of that, every change goes through lint, tests and security scans in CI, and releases are built only by GitHub from the public source code. Tsundoku itself has no AI features and sends nothing to AI services. AI makes mistakes, and so do I. If something looks wrong, please [tell me](https://github.com/tsundoku-shelf/tsundoku/issues/new/choose).

## Contributing

Contributions are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md). Translations are welcome too.

### Translations

The interface is available in English and German. To add a language, copy `web/src/locales/en.json` to
`web/src/locales/<code>.json`, translate the values and register the file (plus its own-language name
for the language picker) in `web/src/i18n.ts`. Run `npm run check:i18n` in `web/` to catch missing or
extra keys, mismatched `{{variables}}` and empty values; CI runs it too. Pull requests with new
languages are welcome.

## Support

Tsundoku is built in spare time and stays free. A [star on GitHub](https://github.com/tsundoku-shelf/tsundoku) takes one click and helps other readers find Tsundoku. If it makes your reading a little better, a coffee on Ko-fi keeps it going.

<a href="https://ko-fi.com/jeansy91"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/badges/kofi-dark.svg"><img src="docs/badges/kofi.svg" height="56" alt="Buy me a coffee on Ko-fi"></picture></a>

## Security

Please do not report vulnerabilities in public issues; see [SECURITY.md](SECURITY.md) for how to reach us privately.

## License

Tsundoku is licensed under the [AGPL-3.0](LICENSE). Licenses and notices of bundled third-party components are listed in [NOTICE.md](NOTICE.md). Kobo, Prowlarr, qBittorrent and the other products named here are trademarks of their owners; Tsundoku is not affiliated with them.

### Third-party data

- Dictionaries: [Wiktionary](https://www.wiktionary.org/) via [kaikki.org](https://kaikki.org/) / Wiktextract, CC BY-SA 4.0, downloaded by an admin.
- Word frequencies: [wordfreq](https://github.com/rspeer/wordfreq), CC BY-SA 4.0, downloaded by an admin.
- Part-of-speech models (`internal/dictionary/postag/models/`): derived from [UD German-GSD](https://github.com/UniversalDependencies/UD_German-GSD)
  and [UD English-EWT](https://github.com/UniversalDependencies/UD_English-EWT), CC BY-SA 4.0, see the `NOTICE.md` there.
  Details in [docs/dictionary.md](docs/dictionary.md).
