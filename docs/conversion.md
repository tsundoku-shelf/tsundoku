# Format conversion

Files in a **managed** library are converted into the library's **target format**. Read-only libraries are
never touched. This page describes stage 1: the conversion engine, its queue and API. What it does not
do yet is in [Not yet](#not-yet).

## What is converted

The target format is a setting of the library (`target_format`):

| Library | Target | Converted | Left alone |
|---|---|---|---|
| book | `epub` | MOBI, AZW, PRC, AZW3 (Calibre `ebook-convert`); PDF if `convert_pdf` is on | EPUB, Kobo EPUB |
| book | `kepub` | the same, then EPUB to Kobo EPUB; a plain EPUB too | Kobo EPUB (`.kepub.epub`) |
| manga, comic | `cbz` | CBR and CB7 (repacked), PDF (rendered) | CBZ |
| any | none | nothing | everything |

Only formats the scanner knows are listed: FB2, DOCX, RTF and TXT never reach a library, so they are not
converted. The decision lives in one pure function, `convert.Needs(kind, target, sourceFormat, convertPDF)`.

- **PDF to EPUB** gives poor results, so it is off unless the library has `convert_pdf` set. PDF to CBZ
  is not gated: rendering pages is what you want for a scanned comic.
- **EPUB to Kobo EPUB** runs in-process with [kepubify](https://github.com/pgaskin/kepubify) (v4, `kepub`
  package). The output is named `Title.kepub.epub`. The scanner reads it as an EPUB and leaves the
  `.kepub` out of the title.
- **CBR and CB7 to CBZ** are repacked in-process, no external tool: pages are stored, not deflated (they
  are images already), in natural order (`page2` before `page10`), `ComicInfo.xml` is kept, and junk
  (`__MACOSX`, `Thumbs.db`, hidden files, text files) is left out. A source without `ComicInfo.xml` gets
  one made from what the database knows.
- **PDF to CBZ** renders every page with `mutool draw` at 200 dpi, at most 2000 pixels high. JPEG is used
  if the installed `mutool` lists it in its usage text (and falls back to PNG if it refuses), else PNG.
  `ComicInfo.xml` comes from the database.

## How a conversion runs

1. The job moves from `queued` to `running`. The library is checked again: **a read-only library fails
   the job here, whoever queued it**; the service never touches such a library.
2. The file is converted into `<library folder>/.tsundoku-tmp/job-<id>-*/`, on the same file system as
   the library so the final rename is atomic. The scanner skips folders starting with a dot.
3. The result is validated: it is at least 256 bytes, opens with the media package, and has content
   (a non-empty reading order for an EPUB, at least one page for a CBZ, and for a repack or PDF render as
   many pages as the source). A failed validation, a tool error, or a timeout leaves the original
   untouched and records the error on the job.
4. The original is kept as the library asks (see [Originals](#originals-and-restore)).
5. Under a per-library lock that scans also take (so a scan never sees half a swap), the converted file
   is renamed next to the original with the same name and the new extension, the `books` row is updated
   in place (`path`, `format`, `size_bytes`, `file_hash`, `mtime`, `page_count`) and the original is
   removed from the library. The **book keeps its ID**: reading progress, metadata and request links stay.
   If a file of the new name already exists, or the original changed while converting, the job fails.
6. If the library has write-back on, the book's metadata is written into the new file
   ([how](metadata.md#writing-metadata-to-files)). A failure there does not fail the conversion.

External tools run with a timeout (`TSUNDOKU_CONVERT_TIMEOUT`, default 10 minutes) and, if `nice` is
installed, at low priority. The end of their error output is kept in the job's `error`. A missing tool
gives a clear message such as `ebook-convert not found; it is included in the Docker image`.

## When files are queued

- A scan queues the books it **added** to a managed library with a target format. The first scan of a
  library does not: the collection that was there is "existing", not new.
- The request importer queues the books it placed, after its scan registered them. The import does not
  wait for the conversion.
- Changing `target_format` queues nothing. Converting an existing collection will be an explicit action
  with a preview (stage 2). The service already has `EnqueueLibrary`, one `INSERT ... SELECT` for a whole
  library, for that.
- `POST /api/v1/books/{id}/convert` queues one book by hand.

Jobs live in the `conversions` table, so the queue survives restarts: on start, jobs that were `running`
go back to `queued` and leftover working folders are removed. A book has at most one queued or running job.
Workers (`TSUNDOKU_CONVERT_WORKERS`, default 1) wake when a job is queued.

## Originals and restore

The original of a converted file moves to `<data dir>/originals/<library id>/<path relative to the library
folder>` (a hard link followed by removing the original when both are on one file system, else copy,
fsync, remove). How long it stays is a setting of the library, `originals_keep_days`:

| Value | Meaning |
|---|---|
| `30` (default) | delete 30 days after the conversion |
| `N` | delete N days after the conversion |
| `0` | delete right after a validated conversion; nothing is kept |
| `-1` | keep for ever |

A cleanup at start and then every hour removes expired originals; the job stays in the list, without a
backup. Only files inside the `originals` folder are ever removed. The backups of a deleted library are not
removed.

`POST /api/v1/conversions/{id}/restore` undoes a finished conversion while its original is still kept: the
original goes back under its old name, the converted file is removed, and the book points at the original
again (same book ID). The job becomes `restored`. It fails with 409 if the original is gone, or if
something else sits at the original's name or the book's file is no longer the converted one, and with 400
if the library is no longer managed. A restored file is not converted again by itself.

## API

Admins and librarians; a librarian only reaches the libraries assigned to them (404 otherwise). Server
paths (`source_path`, `backup_path`, `output_path`) are only shown to admins; everyone gets `source_name`.

| Request | Description |
|---|---|
| `POST /api/v1/books/{id}/convert` | queue one book; 202 with the job. 400: library read-only, or the file needs no conversion. 409: already queued |
| `GET /api/v1/conversions?library=&status=&limit=&cursor=` | jobs, newest first: `{"items": [...], "next_cursor": id or null}`. `status`: `queued`, `running`, `done`, `failed`, `restored`. `limit` defaults to 50, at most 200; pass `next_cursor` as `cursor` for the next page |
| `POST /api/v1/conversions/{id}/retry` | queue a failed job again for the book's current file; 409 if it is not failed |
| `POST /api/v1/conversions/{id}/restore` | put the original back (see above) |

A job: `id`, `book_id`, `book_title`, `library_id`, `source_name`, `source_format`, `target_format`,
`status`, `error`, `created_at`, `started_at`, `finished_at`, `can_restore`.

Library settings (`POST /api/v1/libraries`, `PATCH /api/v1/libraries/{id}`, returned by `GET`; admin):
`convert_pdf` (bool, default `false`) and `originals_keep_days` (`-1`, `0` or up to 3650; default `30`).

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_CONVERT_WORKERS` | `1` | conversions that run at the same time (1 to 32) |
| `TSUNDOKU_CONVERT_TIMEOUT` | `10m` | longest run of one external tool (`30m`, `1h`) |

The Docker image has Calibre (`ebook-convert`) and MuPDF (`mutool`). Without a tool, conversions that need
it fail with a message and are retried by hand (`retry`) once it is installed.

## Not yet

- A preview and an action to convert a library's existing files (stage 2), and any web UI.
- Backups of a deleted library are left on disk.
- A crash in the middle of the swap (between the rename and the database update) can leave the converted
  file next to its original; the next scan then lists it as a new book.

## Third-party code

[kepubify](https://github.com/pgaskin/kepubify) v4 (MIT, (c) 2017-2022 Patrick Gaskin) is linked into the
binary, with its dependencies `github.com/beevik/etree` (BSD-2-Clause), `github.com/kr/smartypants` (BSD-2-Clause),
`golang.org/x/sync` (BSD-3-Clause) and the BSD-licensed `go116-zip.go117` and `html` forks it uses. These
licences are compatible with this project's AGPL-3.0. The repository keeps no NOTICE file; this list is the
record. Calibre (GPL-3.0) and MuPDF (AGPL-3.0) are separate programs the server runs, not linked code.
