# Format conversion

Files in a **managed** library are converted into the library's **target format**. Read-only libraries are
never touched. This page describes the conversion engine, its queue and API (stage 1), and naming
templates and "organise library" for existing collections (stage 2). What it does not do yet is in
[Not yet](#not-yet).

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
- Changing `target_format` (or a naming template) changes nothing on disk. An existing collection is only
  converted and renamed by the explicit [organise](#organise-a-library) action, after a preview. The one
  exception are files from requests, which get their [final name](requests.md#placing) once their metadata
  has been found.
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
| `GET /api/v1/conversions?library=&status=&limit=&cursor=` | jobs: `{"items": [...], "next_cursor": cursor or null, "counts": {queued, running, done, failed, restored}}`. `status`: one or several of `queued`, `running`, `done`, `failed`, `restored`, separated by commas. Running, queued and failed jobs come first, then done and restored ones, newest first in each group. `limit` defaults to 50, at most 200; pass `next_cursor` as `cursor` for the next page (the cursor is opaque: a keyset over the job ID, so paging stays cheap and stable on large tables). `counts` follow the library filter and the caller's libraries, not `status` |
| `POST /api/v1/conversions/{id}/retry` | queue a failed job again for the book's current file; 409 if it is not failed |
| `POST /api/v1/conversions/retry-failed?library=` | retry every failed job the caller can see (optionally of one library): `{"count": retried, "skipped": n}`; jobs that cannot be retried (read-only library, book gone, nothing to convert, already queued) are skipped |
| `GET /api/v1/books/{id}/conversion` | the book's file for the edit sheet: `format`, `file_name`, `managed`, `target_format`, `needs_conversion`, `keep_days` and `job` (the latest job: `id`, `status`, `error_headline` if failed or null) |
| `POST /api/v1/conversions/{id}/restore` | put the original back (see above) |

A job: `id`, `book_id`, `book_title`, `library_id`, `source_name`, `source_format`, `target_format`,
`status`, `error`, `created_at`, `started_at`, `finished_at`, `can_restore`, and for the history `series_title`,
`number`, `cover_url` (the book's cover, "" if none) and `backup_until` (when the kept original expires:
`finished_at` plus the library's `originals_keep_days`; null if it is kept for ever, was not kept, or the
backup file is gone; in the list `can_restore` also checks that the file exists).

`GET /api/v1/libraries` adds `conversions: {failed, queued, running}` to every managed library (one grouped query).

Library settings (`POST /api/v1/libraries`, `PATCH /api/v1/libraries/{id}`, returned by `GET`; admin; the naming templates are described [below](#naming-templates)):
`convert_pdf` (bool, default `false`) and `originals_keep_days` (`-1`, `0` or up to 3650; default `30`).

## Duplicate cover cleanups

Removing a duplicate cover from a CBZ or EPUB ([scanning](scanning.md#duplicate-covers)) is recorded here as a
job with `kind: "cover"` (conversions have `kind: "convert"`): it is `done` at once, the format stays, the
original is kept like a converted one and `POST /api/v1/conversions/{id}/restore` puts it back in place. These
entries are never queued, retried or run by the workers. Removing page 2 by hand
([scanning](scanning.md#removing-page-2-by-hand)) creates the same kind of entry.

## Naming templates

A managed library names the files it places (imports) and, on request, the files it already has with
two templates: `naming_template` for books **with** a series and `naming_template_noseries` for books
without one. `null` (the UI's "Standard") means the layout Tsundoku has always used, which is exactly what
`library.Place` produces; the defaults, written as templates, are

| Type | With series | Without series |
|---|---|---|
| Books | `{author}/{series}/{number:00} - {title}` | `{author}/{title} ({year})` |
| Manga | `{series}/{series} v{number:00}` | `{title}/{title}` |
| Comics | `{series} ({series_year})/{series} #{number:000} ({year})` | `{title} ({year})/{title} ({year})` |

**Without a series there is no number.** A book, volume or issue without a series is named without a
number, whatever the database holds: `Namer.Place` drops the number before it renders, `Place` does the
same, and the importer names manga and comics of an unknown series after their title as the series. The
template for books without a series therefore must not contain `{number}` or `{series_year}`; saving or
previewing one answers `number_without_series` or `series_year_without_series` (400 on save). A template saved earlier that still has `{number}` keeps working,
the number simply collapses away.

(For books the default needs an author; without one Place drops the series. Tests pin both to each other.)

`/` separates folders, the extension is added. Tokens are written in English and are case-insensitive:
`{author}`, `{author_sort}` (Pratchett, Terry), `{series}`, `{series_year}` (year the series started), `{number}`,
`{number:00}` / `{number:000}` (integer part padded, a fraction is kept: 1.5 becomes `01.5`), `{title}`,
`{year}`, `{publisher}`, `{language}`, `{isbn}`. German names (`{Autor}`, `{Autor sortiert}`, `{Serie}`,
`{Serienjahr}`, `{Nummer}`, `{Titel}`, `{Jahr}`, `{Verlag}`, `{Sprache}`) are accepted and stored as the English ones; the
web UI shows the names in the user's language.

`{series_year}` is `series.year` for every kind and is empty where the series has no year, so an optional
`{series} ({series_year})` loses its brackets. Only comics fall back to the year of the volume (the default
comic folder); books and manga never do.

**Empty values collapse**, so one template serves books with and without a year or number:

- An empty token disappears together with the literal text in front of it: `{number:00} - {title}` without
  a number is `{title}`, `{series} v{number}` is `{series}`.
- Separators left over at the start by an empty first token are dropped.
- A bracket group containing tokens, `(...)` or `[...]`, disappears with its brackets when all its tokens
  are empty: `{title} ({year})` without a year is `{title}`.
- A folder that comes out empty is left out. An empty file name makes the book unplaceable (it is skipped).
- Every piece goes through `SafeName`, so values never add folders and names are valid on Windows:
  these become look-alikes: `*` → `﹡`, `:` → `꞉`, `<` → `＜`, `>` → `＞`, `?` → `？`, `|` → `ǀ`, `"` → `″`,
  `/` → ` ∕ ` (with blanks, so `AC/DC` is `AC ∕ DC`), `\` → `⧵`; reserved device names
  (CON, NUL, COM1, …) get a trailing `_`, no leading or trailing dots, 120 characters per value (cut at a
  word boundary). A name never ends in `, ; : - _` (also as look-alikes) or in an unclosed `(`/`[` group left by a
  cut. A title longer than 80 characters loses its subtitle (everything after `: `, `꞉`, `：` or ` - `).
- A book whose series is named like one of its authors (an old scan of `_oneshots/Author/Title`) is named as a
  book without a series, without a number. The author of a name is the first creator with the role author, in
  file order; illustrators and translators come after. Applying also detaches the moved books from that
  series in the database and removes series left empty (not watched ones or ones in a collection).

**Validation** (on save and in the preview): only known tokens, `{title}` or `{series}` with `{number}`
present, no `..`, no absolute path or backslash, no empty folder name, balanced braces. Errors carry a
stable `code` (`unknown_token`, `missing_title`, `absolute_path`, `parent_path`, `empty_segment`,
`unclosed_brace`, `empty`).

The scanner derives series and number from the folders (see [scanning](scanning.md)), so a template should
keep the series as a folder (`{author}/{series}/...`) for a later full rescan to find it again.

**Author name order.** Every library has a third setting, `naming_author` (`"natural"`, the default, or
`"sorted"`; migration 0023, sent and returned by `GET`, `POST` and `PATCH` of a library, validated with 400,
for book, manga and comic libraries alike). It is also how the library shows author names (`display_name` of
authors, see [library](library.md#authors-editing-and-merging)). In managed libraries it decides how the author
is written in file and folder names:

| `naming_author` | Standard scheme and `{author}` | `{author_sort}` |
|---|---|---|
| `natural` | `J. R. R. Tolkien/The Hobbit (1937)` | always `Tolkien, J. R. R.` |
| `sorted` | `Tolkien, J. R. R./The Hobbit (1937)` | always `Tolkien, J. R. R.` |

So the setting is the one place to choose the form of `{author}`, and `{author_sort}` stays explicitly
sorted. Authors are stored in either form (file metadata often has `Tolkien, J. R. R.`), so the names are
normalised first (`library.AuthorName`):

- *natural* flips a name with exactly one comma into `First Last`. Names without a comma, with more than one
  comma (`Doe, John, Jr.`) or with only a suffix after the comma (`King, Jr.`) stay as they are.
- *sorted* never flips twice: a name that already has a comma stays. Else the stored sort name of the author
  (`authors.sort_name`) is used if it looks like one (`Last, First` or a single word), else the name is
  derived (`Frank Herbert` becomes `Herbert, Frank`; a trailing `Jr.`, `Sr.`, `II`, `III`, `IV` stays with the
  surname: `Downey Jr., Robert`). Single-word names stay.
- A trailing dot at the end of a folder name is removed by `SafeName` (`Tolkien, J. R. R`), as for any name.

Saved folders are read back by the scanner as they are, so a library in the *sorted* form shows authors as
`Tolkien, J. R. R.` after a full rescan; organise with the *natural* setting flips them back.
The setting is part of the organise plan's cache token, so changing it gives a new plan.

The request importer uses the templates and the author order for new files (an existing series folder still
wins) and renames them once their metadata has been found. Saving a template or the order touches no older file. `POST /api/v1/libraries/{id}/naming/preview` (admin)
takes `{"naming_template", "naming_template_noseries", "naming_author"}` (the last one optional: omitted or
`""` means the saved order, anything but `natural` and `sorted` is a 400) and answers
`{"examples": [...], "errors": {...}}`: examples named with the unsaved values, and an error per field.

The examples show different cases, at most four, never two from the same series or with the same result.
`case` names the case: `series` (a numbered volume of a series; comics prefer one with a series year),
`noseries` (a book without a series, with a year if there is one), `author` (books only: a different author,
preferably one stored as `Last, First`, so the author order is visible) and `fraction` (a volume like 10.5;
`number` carries it). They come from real books of the library. A core case (`series`, `noseries`) the
library has no book for is shown with a built-in sample marked `sample`; the optional ones (`author`,
`fraction`) are left out, unless the library has no books at all, then all samples are shown. Manga:
`series`, `fraction`, `noseries`; comics: `series`, `noseries`. The web UI labels each row with its case and,
for books, also shows the preview under the Standard scheme.

## Organise a library

"Organise" brings the existing files of a managed library in line with its templates and target format. It
never runs by itself. (Files from requests get their [final name](requests.md#placing) by themselves; files
that were there before are only renamed here.)

**Plan.** `GET /api/v1/libraries/{id}/organise?filter=all|rename|convert|conflict&limit=&cursor=` answers
`{"counts": {rename, convert, conflict, unchanged}, "items": [{book_id, from, to, from_format, to_format,
kind, conflict_reason}], "next_cursor"}` (`limit` 100, at most 500; the cursor is an offset). Paths are
relative to the library folder. It is computed in one pass over the library's books (books, series, first
author, metadata, no per-file reads) and cached for two minutes, keyed by the library's books, series and
settings, so paging is cheap; only the targets of books that change are looked at on disk. A book is

- `rename`: the template gives another path;
- `convert`: its format needs converting ([`Needs`](#what-is-converted)); `to` has the new extension and may
  also have a new folder or name;
- `conflict`, skipped: `duplicate_target` (two books map to one path, or a book already is there),
  `target_exists` (another book or file is at the target), `no_name` (the template gives no file name),
  `outside_library`, `busy` (a conversion is queued or running);
- unchanged: only counted.

**Apply.** `POST /api/v1/libraries/{id}/organise` (202; 409 if one runs; 400 for a read-only library, which
the service also refuses itself) computes the plan again and then, in the background:

1. Moves files, in batches of 50 under the library lock the scanner and conversions use. For each file the
   `books.path` update runs in a transaction that commits after the rename worked. The book keeps its ID,
   so reading progress, metadata and request links stay.
2. Keeps folders together: if all books below a folder go below one new folder, the files in it that are not
   books (`series.nfo`, `author.nfo`, `cover.jpg`) move along (never over an existing file), and the series
   row follows its folder. Folders that are empty afterwards (or hold only `.DS_Store`, `Thumbs.db`) are
   removed, never the library folder or anything outside it.
3. Queues the conversions of the moved books, one by one, through the queue of stage 1. They run in the
   background; originals are kept as the library's `originals_keep_days` says.

A file that vanished or changed since the plan is skipped and counted. `GET .../organise/status` answers
`{running, total, done, renamed, converted, queued, failed, skipped, current, error, cancelled, phase}`
(`converted` and `failed` follow the queued conversions, also after the run ended); `DELETE .../organise`
stops after the current file (files already moved stay). Libraries that are organising carry `organise`
(`running`, `done`, `total`) in `GET /libraries`.

**If it is interrupted** (crash, power loss): each move is a transaction around the rename. A crash before
the commit leaves the file under its new name and the row with the old path; the next scan sees a missing
and a new file with the same hash and records a move (same book ID). A crash after the commit is complete.
Folder sidecars and series rows are tidied after the moves; if that part did not run, a full rescan
recreates the series from the folders. Starting the apply again plans what is left.

Admins and librarians (for their libraries) may plan and apply; the preview needs an admin.

## Conversion history (web UI)

The page **Conversions** lives at `/conversions` (not under `/admin`, because librarians use it too; it shows
the libraries of the signed-in user, admins see all). It has the summary per status, a status filter and a
library filter (`?status=failed&library=3`; the status can be `all`, `active`, `failed`, `done`, `restored`),
retry per job and for all failed jobs, details of a failure (the end of the tool output; the list itself
only says the file could not be converted), and "restore original" with a confirmation. It refreshes
every few seconds while a job is queued or running and the tab is visible. Entry points: the
"Conversions" button and the status chips of managed libraries on the Libraries page, and the "File"
section of the volume edit sheet (format, target, "convert to ...", "view history").

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_CONVERT_WORKERS` | `1` | conversions that run at the same time (1 to 32) |
| `TSUNDOKU_CONVERT_TIMEOUT` | `10m` | longest run of one external tool (`30m`, `1h`) |

The Docker image has Calibre (`ebook-convert`) and MuPDF (`mutool`). Without a tool, conversions that need
it fail with a message and are retried by hand (`retry`) once it is installed.

## Not yet

- Backups of a deleted library are left on disk.
- A crash in the middle of the swap (between the rename and the database update) can leave the converted
  file next to its original; the next scan then lists it as a new book.

## Third-party code

[kepubify](https://github.com/pgaskin/kepubify) v4 (MIT, (c) 2017-2022 Patrick Gaskin) is linked into the
binary, with its dependencies `github.com/beevik/etree` (BSD-2-Clause), `github.com/kr/smartypants` (BSD-2-Clause),
`golang.org/x/sync` (BSD-3-Clause) and the BSD-licensed `go116-zip.go117` and `html` forks it uses. These
licences are compatible with this project's AGPL-3.0. The repository keeps no NOTICE file; this list is the
record. Calibre (GPL-3.0) and MuPDF (AGPL-3.0) are separate programs the server runs, not linked code.
