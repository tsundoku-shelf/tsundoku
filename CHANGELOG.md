# Changelog

All notable changes to Tsundoku are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Security

- Docker: the container no longer runs Tsundoku as root. It starts as root only to set the owner of `/data`, then drops to the `tsundoku` user (`PUID`/`PGID`, default 1000/1000). The compose file adds `no-new-privileges` and `cap_drop: ALL`. **Upgrading:** `/data` is chowned automatically on the first start; set `PUID`/`PGID` to the owner of your library folders so managed libraries stay writable.
- Calibre, MuPDF and other external tools run with a minimal environment (no `TSUNDOKU_*` settings or secrets) and, where `prlimit` is available, limits for file size, CPU time and (not for Calibre) address space.
- Added a `.dockerignore` so local builds no longer copy `data/` and `secret.key` into image layers.
- PDF rendering and covers are bounded: PDFs with more than 10000 pages are refused, pages are rendered in chunks of 50 with a 2 GiB disk budget and both width and height limits, and the output of `mutool show` is capped.

### Fixed

- Authors: a librarian restricted to some libraries can no longer rename, merge or change the portrait of an author who also appears in libraries they cannot access (the change would apply there too, including write-back into the files). The server answers 403 `author_in_other_library`, the author page reports `can_edit` and hides the actions.
- Requests: a request cancelled while its download was being imported no longer ends up in the library. The importer checks the request again before it places files, and takes back what it placed if the cancel came during the scan.

## [0.1.0] - 2026-12-11

First public release.

### Added

- Libraries: add folders of books, manga and comics; scans run at startup and on a schedule, read only new and changed files, and pick up series, volume numbers and authors from folder and file names. Mark books and series as read or unread, add books to series, delete books, and see missing volumes.
- Bookshelf interface: shelves with series spines, covers, author views and a series page, with the Paper and Ink themes, a dark mode, and sorting by title, author, added, read or year. Large libraries scroll smoothly. Works on phones.
- Reader for EPUB, MOBI/AZW3, PDF and comic archives (CBZ, CBR, CB7): page curl, closed-book cover, selectable backgrounds and fonts, right-to-left manga, page thumbnails, and reading progress that syncs across devices (the last reading wins).
- Format conversion: convert books to EPUB in the background with Calibre and friends, keep originals and restore them, and see a conversion history. Duplicate covers inside files can be found and removed with a backup.
- Naming templates and library organisation: preview and apply a tidy folder and file layout, with author name order, series year and safe replacements for characters that Windows does not allow.
- Metadata: identify books and series through many providers (for example Open Library, Google Books, Hardcover, Goodreads, Deutsche Nationalbibliothek, AniList, MangaDex, MangaUpdates, Kitsu, ComicVine, Metron, Kobo, Apple Books and Wikipedia), compare candidates with evidence, review uncertain matches, edit by hand, and write metadata back to files. Series pictures and author portraits come from providers, uploads or generated bands.
- Requests: search for books and volumes through Prowlarr, send them to qBittorrent, Deluge, Transmission and other download clients, import finished downloads into the right library, retry failures, and watch series for new volumes.
- OPDS 1.2 and 2.0 catalogs for reader apps.
- Kobo sync with KEPUB delivery for Kobo e-readers.
- Dictionary and word hints: offline English and German dictionaries built from Wiktionary, look-ups by double-click or long press, translations between English and German, and hints above rare words while reading.
- Search across series and volumes from the library pages.
- Multiple users with the roles admin, librarian and reader.
- Sign-in with passwords, passkeys, authenticator apps (TOTP) with recovery codes, single sign-on (OIDC), and per-device app passwords for OPDS and Kobo.
- Installable web app (PWA) with offline reading of saved books.
- Interface in English and German.
- Docker image for linux/amd64 and linux/arm64 with Calibre, 7z and MuPDF included, and a built-in health check. Release builds also ship plain binaries for Linux, macOS (arm64) and Windows.

[Unreleased]: https://github.com/tsundoku-shelf/tsundoku/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/tsundoku-shelf/tsundoku/releases/tag/v0.1.0
