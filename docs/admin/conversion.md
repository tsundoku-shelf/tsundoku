# Conversion and naming

In a library in mode **Managed**, Tsundoku can keep every file in one format (for example everything as EPUB or CBZ) and name files and folders by a scheme you choose. Libraries in mode **Read only** are never touched. Nothing changes on its own for files that are already there: you review a preview first.

All settings are in the library's **Files** section: **Account menu › Administration › Libraries**, **Edit** (German: **Kontomenü › Verwaltung › Bibliotheken**, **Bearbeiten**, **Dateien**).

## Choose the target format

**Library format** decides what files are converted to:

| Library | Options | What happens |
|---|---|---|
| Books | **EPUB** | MOBI, AZW, AZW3 (and PDF, see below) become EPUB with Calibre. EPUBs stay. |
| Books | **KEPUB (Kobo)** | The same, and EPUBs become Kobo EPUBs (`.kepub.epub`), which Kobo e-readers like best. |
| Manga, comics | **CBZ** | CBR and CB7 are repacked as CBZ (no recompression, `ComicInfo.xml` kept), PDFs are rendered into pages. |
| any | **Keep original** | Nothing is converted. |

**Convert PDF books too** / **Convert PDFs to CBZ too** is off by default. PDF to EPUB often gives poor results; PDF to CBZ renders the pages as images, which suits scanned comics.

To protect the server, PDFs with more than 10000 pages are not converted, and a conversion is stopped if the rendered pages would need more than 2 GiB of disk space.

Conversion needs the tools in the Docker image (Calibre, MuPDF); a missing tool makes the job fail with a clear message. Two environment variables tune it: `TSUNDOKU_CONVERT_WORKERS` (parallel conversions, default 1) and `TSUNDOKU_CONVERT_TIMEOUT` (default 10 minutes per tool run), see [Configuration](configuration.md#conversion).

Conversions run when:

- a scan adds **new** books to a managed library with a target format (the very first scan does not: existing files count as existing),
- an imported download is placed by the [request importer](requests.md),
- you convert one book by hand (the **File** section of its edit sheet) or run **Organise**.

## Naming scheme

Under **Naming scheme** choose **Standard** or **Custom**. Standard is how Tsundoku has always filed new files:

| Content | With a series | Without a series |
|---|---|---|
| Books | `Author/Series/01 - Title` | `Author/Title (Year)` |
| Manga | `Series/Series v01` | `Title/Title` |
| Comics | `Series (Year)/Series #001 (Year)` | `Title (Year)/Title (Year)` |

A custom scheme is a path relative to the library folder, with `/` between folders; the extension is added. Use **Insert placeholder** to add values (the UI shows them in your language):

`{author}`, `{author_sort}`, `{series}`, `{series_year}`, `{number}` (`{number:00}`, `{number:000}` pad it), `{title}`, `{year}`, `{publisher}`, `{language}`, `{isbn}`

Empty values disappear together with the text around them, so `{number:00} - {title}` without a number is just the title and `{title} ({year})` without a year loses its brackets. Books without a series have no number, so their scheme must not contain `{number}` or `{series_year}`. Characters that are not allowed in file names are replaced by look-alikes. For book libraries, **Author in the name** chooses between **First Last** and **Last, First**.

The **Preview** shows real examples from your library as you type, and errors such as an unknown placeholder. Saving a scheme changes no file that is already there. Files from requests get their final name once their metadata has been found, usually a few minutes after the import. Keep the series as a folder in your scheme so a later rescan finds it again. Full rules: [naming templates in the reference](../conversion.md#naming-templates).

## Organise an existing collection

**Organise** (*Ordnen*) on the library card brings the files that are already there in line with the scheme and the target format. It never runs by itself: files that were there before are only renamed by **Organise**.

1. Open **Organise**. You get a preview only: **This is only a preview. Nothing has been changed yet.** It counts what would be renamed, converted, left unchanged and what is a **conflict** (two files want the same name, the target exists, and so on). Conflicts are skipped.
2. Filter the list (**Rename**, **Convert**, **Conflicts**) and check a few entries.
3. Choose **Apply N changes**. It runs in the background; you can leave the page. **Cancel** stops after the current file; files already moved stay.
4. Conversions are queued one after another. Each result is checked before the original is replaced.

Books keep their identity through renames and conversions, so reading progress, metadata and request links stay.

## Keeping the originals

**Originals after conversion** says how long the original of a converted file is kept: **Delete immediately**, **Keep for 7 days**, **Keep for 30 days** (the default), a number of days, or **Keep for ever**. Originals are stored under `originals/` in the data folder. The same time applies to files you delete from a managed library: they go to `trash/` in the data folder instead of being removed at once (with "Delete immediately" they are removed for good).

> **Note:** Originals and trash use disk space in the data folder, and they are part of what you may want to back up. Expired ones are cleaned up hourly.

## Safety and restore

- A conversion is done in a hidden `.tsundoku-tmp` folder inside the library, validated (opens, has content, same number of pages for repacks), and only then swapped in. A failed conversion leaves the original untouched and records the error.
- **Account menu › Conversions** (German: **Konvertierungen**, for librarians and admins) lists every job with its status. For a failed one see **Details**, then **Try again** or **Retry all**.
- **Restore original** puts the original back while it is still kept; the book stays the same. The file is not converted again by itself afterwards.
- Renames are moved one file at a time; after a crash, the next scan recognises the moved files and keeps their identity.
- Before the first **Organise** of a large collection, take a [backup](backup-and-updates.md) of the library folders. Tsundoku does not back up your library for you.

More depth: [conversion reference](../conversion.md).
