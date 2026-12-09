# Tsundoku 📚

> *積ん読 (tsundoku)*: buying books and letting them pile up unread.

Tsundoku is a self-hosted library and reader for **books, manga and comics**.
It manages your collection, fetches metadata from several providers, converts files into the format
you choose for each library, handles requests through **Prowlarr**, and ships a customizable reader
that runs in the browser as an **installable PWA**.

> **Status:** early development. Libraries can be scanned ([how](docs/scanning.md)), users can sign in
> ([how](docs/authentication.md)), the groundwork for automatic metadata is in place ([how](docs/metadata.md)); the library can be browsed as bookshelves in two themes (Paper and Ink); there is no reader yet.

## Planned features

- **Libraries** for books, manga and comics with series, volumes and reading progress
- **Reader** in the browser: EPUB, PDF, CBZ/CBR, customizable (fonts, margins, themes, page mode,
  right-to-left, double page, webtoon scroll)
- **Conversion** into one target format per library (e.g. everything to EPUB or CBZ; [how](docs/conversion.md))
- **Metadata** from several providers, merged and stored next to your files ([how](docs/metadata.md))
- **Requests**: search through Prowlarr, hand off to qBittorrent / SABnzbd, automatic import ([plan and settings](docs/requests.md))
- **Kobo sync**: EPUB books as KEPUB, covers and reading progress, both ways ([how](docs/kobo.md))
- **Dictionary** in the reader: tap-and-hold or double-click a word for its meaning, offline ([how](docs/dictionary.md))
- **Multiple users** with roles, their own reading progress and reader settings
- **Multiple languages** in the UI
- **PWA**: install on your phone's home screen, save several books for offline reading ([how](docs/offline.md))
- **OPDS** catalog for e-reader and comic apps, including page streaming ([how](docs/opds.md))
- later: Kobo sync

## Library structure

Library → series → volume/issue → file; books also have authors. Collections group series without
moving files.

Every library has a type (book, manga, comic) and a **mode**:

- **managed**: Tsundoku renames files according to a naming template, sorts them into folders and
  converts them into the target format
- **read-only**: folders and files are never touched

Default naming in *managed* mode (the **Standard** scheme):

| Type | Template |
|---|---|
| Books | `{author}/{series}/{number:00} - {title}.epub`, without a series `{author}/{title} ({year}).epub` |
| Manga | `{series}/{series} v01.cbz` (one file per volume) |
| Comics | `{series} ({series_year})/{series} #001 ({year}).cbz` |

Each library can use its own **naming templates** instead, one for books with a series and one for books
without (tokens such as `{author}`, `{author_sort}`, `{series}`, `{number:00}`, `{title}`, `{year}`; empty
values collapse cleanly). They apply to new files, and to existing files when you press **Organise** on a
managed library: a preview lists every rename and conversion, nothing is touched before you apply it.
See [Format conversion](docs/conversion.md#naming-templates).

Metadata is also kept on disk, so the library stays complete without Tsundoku:

- **Series and authors:** `series.nfo` / `author.nfo` in the respective folder ([format](docs/nfo.md))
- **Single volumes:** inside the file itself (OPF in EPUB, ComicInfo.xml in CBZ)

## Users and roles

| Role | Can |
|---|---|
| Admin | everything, including users, settings and libraries |
| Librarian | edit metadata, approve requests, start scans and conversions |
| Reader | read and file requests (which need approval) |

Per user: visible libraries, requests without approval, and an optional age rating limit
(e.g. for children's accounts). On first start, the admin account is created with a setup token
from the server log. Users can sign in with passkeys and protect their account with a second
factor (passkey or authenticator app, plus recovery codes). Single sign-on works with OpenID Connect
providers such as Authelia, Authentik and Keycloak. Passwords are hashed with Argon2id,
sessions are server-side, and logins are throttled; see [authentication](docs/authentication.md).

## Tech stack

| Area | Choice | Why |
|---|---|---|
| Backend | Go (chi) | Single lean binary, fast at scanning large libraries and streaming pages from archives |
| Database | SQLite (WAL, FTS5), pure-Go driver | No extra service, built-in full-text search |
| Frontend | React, Vite, TypeScript, TanStack Query, Motion | Large ecosystem, smooth animations |
| i18n | i18next / react-i18next | UI translations, language detection |
| PWA | vite-plugin-pwa (Workbox) | Installable, offline cache |
| Reader | foliate-js (EPUB/MOBI/FB2), PDF.js, custom image reader for manga/comics | |
| Conversion | Calibre `ebook-convert`, kepubify, MuPDF `mutool`, in-process CBR/CB7 repacking ([details](docs/conversion.md)) | Proven tools, included in the Docker image |
| Metadata | Open Library, Apple Books, Deutsche Nationalbibliothek, Google Books, Hardcover, ISBNdb (books); AniList, MangaDex, MangaUpdates, ComicVine (manga); Metron, ComicVine (comics) | |
| Deployment | Docker (amd64/arm64) via GHCR | |

## Project layout

```
cmd/tsundoku/      server entry point
internal/config/   configuration from environment variables
internal/db/       SQLite and migrations
internal/auth/     users, passwords, sessions, passkeys, TOTP, login throttling
internal/secrets/  encryption of secrets at rest (key in the data folder)
internal/server/   HTTP API and serving the PWA
internal/library/  scanning library folders into the database
internal/media/    formats, comic archives, embedded metadata, covers
internal/convert/  format conversion
internal/metadata/ metadata providers: matching, merging, rate-limited client, background jobs
internal/nfo/      reading/writing series.nfo and author.nfo
internal/requests/ Prowlarr and download clients
internal/dictionary/ offline dictionaries for looking up words in the reader
web/               PWA (React + Vite), embedded into the binary
web/src/locales/   UI translations
```

## Development

Requirements: Go 1.26+, Node.js 22+.

```sh
make build        # builds the PWA and the Go binary into bin/tsundoku
./bin/tsundoku    # starts on http://localhost:8080

make dev-web      # Vite dev server with hot reload (proxies /api to :8080)
make test         # go vet + go test
```

Configuration via environment variables:

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_ADDR` | `:8080` | HTTP listen address |
| `TSUNDOKU_DATA_DIR` | `./data` | database, covers and cache |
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

### Adding a language

Copy `web/src/locales/en.json` to `web/src/locales/<code>.json`, translate the values and register the
file (plus its own-language name for the language picker) in `web/src/i18n.ts`. Run `npm run check:i18n`
in `web/` to catch missing or extra keys, mismatched `{{variables}}` and empty values; CI runs it too.

## Docker

```sh
docker compose up -d
```

Adjust the library and download paths in `docker-compose.yml` first. On first start, take the
setup token from `docker logs tsundoku` to create the admin account.

## Third-party data

- Dictionaries: [Wiktionary](https://www.wiktionary.org/) via [kaikki.org](https://kaikki.org/) / Wiktextract, CC BY-SA 4.0, downloaded by an admin.
- Word frequencies: [wordfreq](https://github.com/rspeer/wordfreq), CC BY-SA 4.0, downloaded by an admin.
- Part-of-speech models (`internal/dictionary/postag/models/`): derived from [UD German-GSD](https://github.com/UniversalDependencies/UD_German-GSD)
  and [UD English-EWT](https://github.com/UniversalDependencies/UD_English-EWT), CC BY-SA 4.0, see the `NOTICE.md` there.
  Details in [docs/dictionary.md](docs/dictionary.md).

## License

[AGPL-3.0](LICENSE)
