# Library scanning

The scanner keeps the database in sync with the files in each library folder. It never changes
files, in *managed* or *read-only* libraries alike (a duplicate cover is only *looked for*, see
[below](#duplicate-covers)); renaming, converting ([conversion](conversion.md)) and
writing metadata back ([metadata](metadata.md#writing-metadata-to-files)) are separate steps. Folders whose
name starts with a dot are skipped, which includes the `.tsundoku-tmp` folder conversions work in.

## When scans run

- when a library is created
- at startup and then every `TSUNDOKU_SCAN_INTERVAL` (default `1h`, `0` disables it)
- on request: `POST /api/v1/libraries/{id}/scan` (add `?force=1` to re-read every file)
- on request for one series: **⋯ > Check for new volumes** on the series page ([below](#checking-one-series))

Only one scan per library runs at a time; different libraries are scanned in parallel.

## Checking one series

Librarians and admins can check a single series for new volumes without scanning the whole library
(`POST /api/v1/series/{id}/scan`; `GET` on the same path gives the state and `new_volumes`). It reads new and
changed files like any scan, but only in these folders:

- **Manga and comics:** the series folder, and the folder of the same name in every other folder of the
  library, with their subfolders; plus the files of each folder that holds one of the series' volumes.
- **Books:** the author folders of the series, with their subfolders, in every folder of the library.

A library folder itself and a grouping folder (`_oneshots`) are never searched with their subfolders: only the
files directly in them are looked at, if the series has files there. A new folder elsewhere is found by the next
library scan. A series that has no volumes yet has no known folder, so the whole library is searched.

Such a check **never removes** books: a missing file may have moved to another place, which only a library scan
can tell. A file that was moved into the searched folders keeps its ID and reading progress. While another scan
of the library runs, the check waits for it (and a library scan waits for a running check). It does not change
the library's **Last scanned** time.

A file that is listed in a folder but cannot be opened is not added. Any scan counts such files as `unreadable`
in its result and logs a warning with the path; after a series check the series page says so.

## Incremental scans

A scan walks the folder and compares each file's size and modification time with the database.
Only new and changed files are opened, so rescanning a large library that did not change costs
little more than listing its folders (5,000 volumes: about 20 ms on a test machine).

Files are read in parallel (one worker per CPU, at least 4) and written in batches of 200 per
transaction, so the web UI stays responsive during a scan. A write transaction is only open while a batch
that has been read already is written, never while files are read. Scans of different libraries take
turns for the database's write lock and leave it free for a moment after each batch, so other writers
(metadata jobs, the UI) are not starved. A batch that still meets a locked database (`SQLITE_BUSY`) is
tried again, and a scan that fails anyway is logged and run again (up to 4 attempts, with growing pauses);
what it had written stays, so the retry only does the rest.

- **Moved or renamed files** are recognized by a fingerprint (size plus the first and last 64 KiB)
  and keep their ID, so reading progress survives a rename.
- **Deleted files** are removed from the database, together with series and authors that no longer
  have any books. Series created from the request search stay without books
  ([requests](requests.md#creating-a-series-from-the-search)). A file only counts as deleted when its folder
  no longer lists it. A file that is listed but cannot be read, and everything below a folder that cannot be
  opened, stays in the database with its reading progress, and the log names it (some mounts, such as Docker
  Desktop bind mounts, can list a file and still refuse access to it for a while).
- **Unreadable files** (corrupt, DRM-protected) are still listed, with `scan_error` set.
- **Missing folders:** if the library folder is missing, or empty while the database still has
  books for it, the scan is aborted without changing anything. An unmounted drive therefore does not
  wipe the library.

Hidden files and folders (starting with `.`) as well as `@eaDir`, `#recycle`, `$RECYCLE.BIN` and
`__MACOSX` are ignored.

## Files Tsundoku wrote itself

In managed libraries Tsundoku writes metadata into EPUB and CBZ files and NFO files, and records their new
size, modification time and a fingerprint of the embedded metadata. An ordinary scan therefore sees no change.
If a file is read again anyway and holds exactly what Tsundoku wrote, the database stays authoritative and
the origin of every field (provider, manual, NFO) is kept; any other change is read as before and resets the
origins.

## Supported formats

| Format | Metadata | Cover |
|---|---|---|
| EPUB (`.epub`, `.kepub`) | OPF: title, creators with roles, series (calibre and EPUB 3), description, publisher, date, language, ISBN; page count (see below) | cover image from the OPF |
| MOBI / AZW / AZW3 | EXTH: title, author, description, publisher, date, language, ISBN; page count estimated from the text length | embedded cover image |
| PDF | info dictionary: title, author, subject, date; page count | page 1 rendered with MuPDF (`mutool`, included in the Docker image) |
| CBZ / CBR / CB7 | `ComicInfo.xml`: title, series, number, creators, publisher, date, language, age rating, right-to-left; page count | `FrontCover` page from ComicInfo, else the first image |

Comic archives are opened by content, not extension, so a `.cbr` that is really a ZIP works. RAR and
7z are read in pure Go; no `unrar` or `7z` is needed. Pages are sorted naturally (`2.jpg` before
`10.jpg`).

Thumbnails (400 px wide JPEG) are stored in `$TSUNDOKU_DATA_DIR/covers/`.

### Page count

The page count always comes from the file; it is not metadata and cannot be edited. Comics count their
images, PDFs their pages. An EPUB is counted like this:

- A fixed-layout book (`rendition:layout` is `pre-paginated`) has one page per item of the reading order.
- Otherwise the count is estimated from the visible text of the reading order, 1800 characters to a page (CJK
  characters count three times); a document that is only a picture adds one page.
- If the book has a list of the printed edition's pages (EPUB 3 `page-list` or NCX `pageList`) with between a
  third and three times as many entries as the estimate, its length is used.

MOBI and AZW3 are estimated from the length of the uncompressed text (markup included), 2300 bytes to a page.
The API marks estimates with `page_count_estimated`, and the web app shows them as "about 350". OPDS carries
the number without that mark.

Books scanned by an earlier version get their count in the background after the server starts, one file at a
time. A file that cannot be read (or is not mounted) is tried again at the next start. This does not mark the
book as changed.

## Duplicate covers

Some files hold their cover twice: a tool prepended a new cover page to a CBZ, an earlier write-back added its
own cover image while the old cover page stayed, or the same picture is simply the first two pages. Tsundoku
finds these and, on request, removes the duplicate. **Finding** never changes a file and runs in every library;
**removing** is never automatic and only happens in *managed* libraries.

### Finding

A scan resets `books.duplicate_cover` of every new or changed file to "not checked", and when it has finished a
background check looks at the unchecked books of the library (one worker, reads only the first three pages). The
result is stored on the book: empty if nothing was found, else the finding as JSON (level, action, the candidate
pictures and which one stays by default). `POST /api/v1/libraries/{id}/duplicate-covers/check` runs the same
check for files that were never looked at (add `?all=1` to forget earlier results first). It runs in the
background; the progress is in `status` of the library list and of `GET .../duplicate-covers`.

A finding has a **level**:

- `same`: the pictures are the same. Page pictures are compared by a 64-bit dHash (grey, 9x8 grid, each cell
  against its right neighbour). They are the same if the bytes are identical, or the aspect ratios are within
  5 %, the Hamming distance is 4 or less and the mean colours and colourfulness are close (a black and white
  print of a cover, or a flat page of another colour, is not a copy).
- `different`: structurally a second cover, but the pictures differ. A person decides which one stays.

| Format | `same` | `different` |
|---|---|---|
| CBZ, CBR, CB7 (reading order as in the reader: natural sort of the image names) | one of pages 2 and 3 shows the picture of page 1 | pages 1 and 2 have a similar shape and exactly one of them looks like a cover by name or place: named `cover` or `front`, in another folder than the other pages, or `000...` where the other pages are numbered differently |
| EPUB (first three linear spine documents) | two picture pages (one image, at most 40 characters of other text) show the same picture: same file, same bytes or like above | the first two documents are picture pages and one is called cover; or the first document is a picture page with another picture than the manifest cover (cover-like name, similar shape): the page is then pointed at the current cover (`action: repoint`) and nothing is removed |

CBR and CB7 are only reported, never rewritten. When in doubt nothing is flagged. A colour insert page, a title
page that reprints the cover in black and white or a single frontispiece after the cover are not findings. A plain
title page (light background, a little black text, at most a small emblem) is never treated as a second cover in a
`different` finding.

### Removing

`POST /api/v1/books/{id}/duplicate-cover/remove` (`{"keep": n}`, an index into the finding's pictures, default
the finding's own choice) removes the other candidates; `POST /api/v1/libraries/{id}/duplicate-covers/remove`
does it in the background for every `same` finding of a library with the default choice. `different` findings
are only removed one by one, after a person looked at the pictures
(`GET /api/v1/books/{id}/duplicate-cover/{n}/image` serves candidate `n` as a small JPEG). Librarians and admins;
a librarian only reaches libraries assigned to them. A read-only library answers 400.

The file is read again first and must still show the same finding (else 409, check again). Then:

- **CBZ:** the page entries are left out and every other entry is copied as it is (compressed bytes, order).
  `ComicInfo.xml` is edited in place: `PageCount` follows, `<Page Image="n">` entries of removed pages go and the
  other indices move up. Nothing else in it changes.
- **EPUB:** the spine entry and manifest item of the removed page go, so does its document, and its picture
  unless another document or a stylesheet still uses it or it is the manifest cover. Links in the NCX, the
  navigation document, the guide and other documents that pointed at the removed page now point at the kept one.
  The OPF is edited in place.
- The result is written to a temporary file in the library folder (fsync, permissions kept) and renamed over the
  original.

The cleanup is recorded in the [conversion history](conversion.md) as an entry of kind `cover` (format
unchanged, `source_path` equals `output_path`). The original is kept under `<data dir>/originals` for the
library's `originals_keep_days` and can be restored there like a conversion (with `0` nothing is kept and there
is nothing to restore). The book keeps its ID; size, modification time, hash and page count are updated, the
metadata write-back state is cleared, and the cover thumbnail follows the kept picture unless the cover comes
from a metadata provider or an upload. A rescan sees no change.

The library cards show "N books with a duplicate cover" with *Check* and *Remove*; *Remove* opens a list of the
affected books with the candidate pictures side by side, the preselected one to keep and a choice for each book.
The *File* section of a volume's edit sheet shows a hint and "Remove duplicate cover" for that book.

### Removing page 2 by hand

The detector misses some second covers. A librarian or admin who sees one while reading can remove that page:
`POST /api/v1/books/{id}/cover-page/remove` with

* comics: `{"page": 2, "pages": 180}`. Only page 2 can be removed. `pages` is the page count the client saw; if
  the file has another one the answer is 409, so a double click or a stale tab cannot delete a real page. The
  file needs at least three pages.
* EPUB: `{"doc": "OEBPS/Text/cover2.xhtml"}`, the spine document (percent-encoded paths are accepted). It must
  be one of the first three linear documents, not the first of the spine, and a single picture without text.
  Links to it are pointed at the document before it; the manifest cover stays.

Otherwise the same rules apply as for a detected duplicate (managed libraries, CBZ and EPUB, original kept,
history entry of kind `cover`), and the file is checked again for a duplicate cover.

Reading positions and bookmarks of all users move with the pages: comic page numbers and percentages, and
the spine step of EPUB CFIs (a position in the removed document goes to the start of the one now in its
place; other locators are left alone). This applies to detected duplicates too. Restoring the original moves
them back. Restoring an older entry also undoes later cleanups of that file, which then can no longer be
restored themselves.

## From folders to series

The folder layout decides which series a file belongs to; embedded metadata fills in the details.

| Library | Layout | Series | Number |
|---|---|---|---|
| Books | `{Author}/{Series}/{Number} - {Title}.epub` | series folder | `01 - ` prefix, or the OPF series index |
| Books | `{Author}/{Title} ({Year}).epub` | series from the OPF if it names one, else none | OPF series index |
| Manga | `{Series}/{Series} v01.cbz` | series folder | `v01`, `Vol. 1`, `Volume 1`, `Band 1` or a trailing number |
| Comics | `{Publisher}/{Series} ({Year})/{Series} #001 ({Year}).cbz` | series folder (year split off) | `#001` or a trailing number |

A folder is not a series if it is named like an author of the book (case, punctuation and the order of
the names do not matter: `Tolkien, J.R.R.` is `J. R. R. Tolkien`). `_oneshots/Angie Thomas/On the Come Up.epub`
and `Rick Riordan/Rick Riordan/05.5 - Title.epub` are books without a series by that author; the number
from the path is dropped, and a series in the OPF that is only an author's name is ignored. A first-level
folder starting with `_` (`_oneshots`, `_misc`) only groups author folders and is never an author. Of the
creators of a book, the organiser takes the first one with the role author (`aut`, or no role, or writer)
in file order, before illustrators, translators and editors.

Series that earlier scans made of such folders are repaired at the end of every scan of a book library
(so also at startup, where unchanged files are not read again): a series whose title is the name of an
author of every one of its books is dissolved. The books lose series and number and show as standalone
books; the empty series is removed. A series with a watch or in a collection is left alone, and so is a
series with books by other authors or a genuine one that merely contains a name ("Rick Riordan's Percy
Jackson"). Organising does the same for the books it moves and for the series left empty.

An unchanged file is not read again, so a normal scan does not repair series rows an older version
made from such folders. A full rescan (force) does, and the organise plan treats a series named like an
author of the book as no series in any case.

Files directly in the library root get their series from the file name (`Berserk v03.cbz` → Berserk).
For comics and manga, `<Number>` from ComicInfo.xml wins over the file name.

A series is recognised by its folder. Without a series folder it is recognised by the series named in the
embedded metadata (per author) or, for loose manga and comic files, in the file name; a series made by hand
has its title only. A scan keeps these from becoming two series of the same name (compared without case,
punctuation and spacing; a series with a folder also by the folder name without its year):

- A new series folder takes over a series of the library that has no folder, keeping its ID and everything
  attached to it: the one the books directly in the folder already belong to (organising moved them there),
  else a series of the same name made by hand, else one of the same name.
- A file without a series folder that would start a new series joins the existing series of the same name.

Except for series made by hand and for books already in the folder, this only happens if exactly one series
fits and neither the authors nor the start years contradict each other (other spellings of a renamed or merged
author count as that author); otherwise a new series is made.

Series folder metadata:

- `series.nfo` overrides the folder name and fills summary, status, genres, tags and provider IDs
  ([format](nfo.md)). It is only re-read when it changes.
- `author.nfo` in an author folder (book libraries) sets the author's name, biography and sort name.
- `cover.jpg`, `folder.jpg` or `poster.jpg` (also `.png`/`.webp`) in a series folder is used as the
  series cover; otherwise the cover of the first volume.

## Managing books by hand

Librarians and admins can change single books in the web UI (the server answers 403 to readers).

**Series.** *Add to series* / *Change series* on a book opens a sheet: pick one of the library's series by
title (search), or create a new one by name, and give a volume number (the next free one is suggested).
*Remove from series* makes the book standalone. `PUT /api/v1/books/{id}/series` takes
`{"series_id": 12, "number": 3}`, `{"new_title": "Saga", "number": 1}` (an existing series of that title
is reused) or `{}` (leave the series). `GET /api/v1/libraries/{id}/series-picker?q=` lists series for the
sheet with `next_number`.

The choice is stored (`books.series_manual = 1`, the number gets origin *manual*) and **scans keep it**: the
scanner does not take series or number from folders or file contents for such a book, also on a forced
scan, and the file-name number correction skips it. A series left empty is removed like after a scan. A new
series has no folder (`scan_key` `manual:<title>`). In managed libraries with write-back on the series and
number are written into the file like other edits (after the usual delay), so *organise* moves the file into
the series folder afterwards. Files already holding another series name keep it until rewritten (write-back is
additive), the database wins in the UI.

**Deleting.** `DELETE /api/v1/books/{id}` (librarian or admin).

- *Managed library:* the file is moved to `<data dir>/trash/<library id>/<book id>-<time>/` (with `ORIGIN.txt`
  holding its old path) and kept for the library's `originals_keep_days` (0: removed at once, -1: for ever),
  like converted originals. Only files inside a folder of the library are touched; a symbolic link is removed
  itself, never its target. Empty folders above it are removed up to the library folder. To restore, move the
  file back into the library and scan.
- *Read-only library:* Tsundoku never touches files. The book is hidden instead: the path and fingerprint go
  into `book_exclusions`, and scans (also forced ones) skip that path and the same content under another
  name. The file stays on disk.
- Reading progress, matches, search entry, covers, and series and authors that are empty now are removed
  with the row.

## Several folders per library

A library can have several folders. They act as one library: a series folder with the same relative
name in two folders (for example `Saga/` in both) is one series, and files may move between the folders
without losing reading progress. Folders of one library, or of different libraries, must not overlap.
If any folder is missing or unexpectedly empty (an unmounted drive), the scan is aborted and nothing is
removed.

## API

| Request | Description |
|---|---|
| `GET /api/v1/libraries` | libraries with counts and scan status |
| `POST /api/v1/libraries` | create (admin): `{"name", "paths": ["/abs/folder", ...], "kind": "book"\|"manga"\|"comic", "mode": "readonly"\|"managed", "target_format", "convert_pdf", "originals_keep_days"}`; the legacy `"root_path"` (one folder) still works; starts a scan |
| `GET /api/v1/libraries/{id}` | one library; admins also get `"paths"` and `"root_path"` (the first folder) |
| `PATCH /api/v1/libraries/{id}` | change (admin), all fields optional: `name`, `mode`, `paths`, `target_format` (`""` clears; book: `epub`, `kepub`; manga/comic: `cbz`), `writeback`, `convert_pdf` and `originals_keep_days` ([conversion](conversion.md)). `kind` may only be sent unchanged (else 400). Changing `paths` starts a scan (409 if one is running) |
| `GET /api/v1/fs/dirs?path=/abs/folder` | list subfolders for the folder picker (admin): `{"path", "parent", "dirs": [{"name", "path", "library", "inside_library"}], "truncated"?}` |
| `DELETE /api/v1/libraries/{id}` | remove the library from Tsundoku (files stay on disk) |
| `POST /api/v1/libraries/{id}/scan[?force=1]` | start a scan |
| `GET /api/v1/libraries/{id}/scan` | scan progress and last result |
| `GET /api/v1/libraries/{id}/series?limit=&offset=` | series, sorted by sort title |
| `GET /api/v1/series/{id}` | series with its volumes |
| `GET /api/v1/books/{id}` | one volume |
| `PUT /api/v1/books/{id}/series` | set or remove the series and number (librarian), see above |
| `DELETE /api/v1/books/{id}` | delete a book (librarian) |
| `GET /api/v1/libraries/{id}/series-picker?q=&limit=` | series by title for the series sheet (librarian) |
| `GET /api/v1/series/{id}/cover`, `GET /api/v1/books/{id}/cover` | thumbnails |

These endpoints are not protected yet; access control follows with the login.

## Series pictures and cover colours

- **Series picture** (shown behind the series page header and across the spines of a series on the shelf). It has four
  sources; a picture is only replaced by a better one, and `banner_source` in the series JSON says which one it is:

  | Priority | `banner_source` | Where it comes from |
  |---|---|---|
  | 1 | `upload` | uploaded in the series editor (`POST /api/v1/series/{id}/banner`, librarian or admin) |
  | 2 | `file` | a file named `banner.*`, `fanart.*` or `background.*` (jpg, jpeg, png, webp, in this order) in the series folder |
  | 3 | `anilist`, `kitsu` | downloaded when metadata is applied (AniList `bannerImage`; Kitsu `coverImage` for manga when AniList has none) |
  | 4 | `generated` | manga and comic libraries only: a 3:1 band cut from the cover of the first volume (or the series cover) |

  Pictures are scaled to at most 1600 px width and stored under `covers/banners/`. Scans and metadata jobs never replace an
  upload. A file removed from the folder falls back to the next source on the next scan. Books libraries have no generated
  picture; their spines take the colour of the covers instead.
  Generated pictures are made during scans and in a background pass at startup, only when missing or when the source
  cover changed. The band sits where the cover has the most detail (edge energy per row), avoiding the title area at the top
  where possible; a cover is never enlarged, so a small cover gives a small picture. `POST /api/v1/series/{id}/banner/generate`
  with `{"book_id": 12}` (or no body for the first volume) regenerates it from another volume; that choice stays on later scans.
  `DELETE /api/v1/series/{id}/banner` removes the picture and falls back to a file in the folder or a generated picture at once.

  **Focal point.** Whenever a picture is stored or changed (any source; also backfilled at startup for existing ones, once
  per picture version), the server rates a downscaled copy cell by cell (mid-frequency detail, colour, skin tones for
  faces; flat, near-white/near-black areas and text-like hard strokes count against it) and finds the best window with a
  summed-area table. The series JSON carries the result as `banner_focus: [x, y]` (fractions of the picture) and
  `banner_aspect` (width / height). The shelf crops the slices across the spines around that point, and the series page
  header uses it as `object-position`. Flat pictures fall back to the centre; pictures without a focus are cropped centred.
  In a library in mode `managed` with write-back, an upload is also written as `banner.jpg` into the series folder (and
  removed again with the upload, if the file is still the one Tsundoku wrote); otherwise it only lives inside Tsundoku.
  Served at `GET /api/v1/series/{id}/banner?v=<banner>`; the series JSON carries `banner` (a version stamp, 0 = none).
- **Cover colour**: a dominant, vibrant colour per volume (`cover_color`, `#rrggbb`) is computed once when the cover is stored
  (scan, metadata, upload). Books scanned earlier get theirs in the background at startup. Series lists also carry
  `volume_colors` and `volume_titles` (the volume's own title, empty if none or equal to the series title) for every volume, in
  volume order (one shelf spine each), next to `volume_covers`, which holds the cover URL of every volume (the spine marks; the hover fan uses the first twelve). `volume_progress` is the signed-in user's progress (0..1, 1 when completed) in every volume, in the same order; it is left out when all are 0.
- `GET /api/v1/libraries/{id}/items` returns series and standalone volumes mixed, sorted by title without leading articles.
