# NFO files

Metadata for **series** and **authors** lives in an NFO file inside the respective folder. The format is
XML in the style of Kodi/Jellyfin, so it can be read and edited with any text editor.

```
Books/
  Terry Pratchett/
    author.nfo
    Discworld/
      series.nfo
      01 - The Colour of Magic.epub
Manga/
  Yotsuba&!/
    series.nfo
    Yotsuba&! v01.cbz
```

Metadata for single volumes stays inside the file itself (OPF in EPUB, ComicInfo.xml in CBZ).

## series.nfo

```xml
<?xml version="1.0" encoding="UTF-8"?>
<series>
  <title>Yotsuba&amp;!</title>
  <sorttitle>Yotsuba</sorttitle>
  <originaltitle>よつばと!</originaltitle>
  <kind>manga</kind>                       <!-- book | manga | comic -->
  <status>ongoing</status>                 <!-- ongoing | ended | hiatus | cancelled -->
  <year>2003</year>
  <publisher>ASCII Media Works</publisher>
  <language>ja</language>
  <readingdirection>rtl</readingdirection> <!-- ltr | rtl | vertical -->
  <agerating>all</agerating>
  <summary>…</summary>
  <author>Kiyohiko Azuma</author>          <!-- repeatable -->
  <genre>Comedy</genre>                    <!-- repeatable -->
  <tag>Slice of Life</tag>                 <!-- repeatable -->
  <totalvolumes>15</totalvolumes>
  <uniqueid type="anilist">30104</uniqueid>
  <uniqueid type="mangadex">58be6aa6-…</uniqueid>
  <lockedfield>summary</lockedfield>       <!-- never overwritten by metadata refresh -->
</series>
```

## author.nfo

```xml
<?xml version="1.0" encoding="UTF-8"?>
<author>
  <name>Terry Pratchett</name>
  <sortname>Pratchett, Terry</sortname>
  <born>1948-04-28</born>
  <died>2015-03-12</died>
  <biography>…</biography>
  <website>https://www.terrypratchettbooks.com</website>
  <uniqueid type="openlibrary">OL25712A</uniqueid>
  <lockedfield>biography</lockedfield>
</author>
```

## Rules

- **Reading:** during a scan Tsundoku reads existing NFO files in every library, including read-only
  ones. Values from an NFO take precedence over values from metadata providers.
- **Writing:** Tsundoku creates and updates NFO files only in *managed* libraries (with write-back on),
  shortly after the series changed; in *read-only* libraries they are left untouched. The file mirrors the
  database: values from providers and manual edits are written, locked fields as `<lockedfield>`. A new file
  is only created if there is more to say than the folder name. Details in
  [metadata](metadata.md#writing-metadata-to-files).
- **Our own writes are not NFO values:** Tsundoku remembers a hash of what it wrote. Reading that content
  again (touched file, forced scan) does not turn provider values into NFO values; only a changed file does.
- **Locked fields:** fields listed in `<lockedfield>` are never overwritten by the automatic refresh.
  Correct a summary by hand and lock it to keep it.
- **Provider IDs:** `<uniqueid>` pins the series to a provider entry, so matching no longer has to guess.
- **Providers never overwrite NFO values:** what the NFO sets stays, whether locked or not; details in
  [metadata](metadata.md#which-value-wins-precedence).
- Unknown elements are ignored when reading, and **kept** when Tsundoku writes the file again (comments are not).
- `author.nfo`: authors have no provider IDs in the database, so existing `<uniqueid>` entries are preserved, not generated.

## Author portraits

An image named `author`, `portrait` or `folder` (`.jpg`, `.jpeg`, `.png` or `.webp`) next to `author.nfo`
is used as the author's portrait and always wins. Without one, Tsundoku looks the portrait up in the
background: Wikidata (P18 via Wikimedia Commons) first, then Open Library, AniList (staff) or ComicVine,
depending on which providers are enabled. Librarians can upload, remove or look up a portrait again on
the author page; an uploaded or removed portrait is never replaced by a refresh. In managed book
libraries with writeback enabled, a fetched or uploaded portrait is written as `author.jpg` into the
author folder unless a file of that name already exists.
