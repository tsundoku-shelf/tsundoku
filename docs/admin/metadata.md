# Metadata

Tsundoku fills in summaries, authors, covers and series details from online providers in the background and merges them field by field. You decide which providers are asked, in which order, and whether the result is written back into your files. Values that come from your files and your own edits are never overwritten by a provider.

The admin page is **Account menu › Administration › Metadata** (German: **Kontomenü › Verwaltung › Metadaten**, titled **Metadata providers**). Providers are grouped by media type (books, manga, comics); pick the type to see its list.

## Providers and keys

Most providers need nothing. These need an account or key:

| Provider | Media | What you need | Where to get it |
|---|---|---|---|
| Hardcover | books | a free API token | <https://hardcover.app/account/api> |
| Google Books | books | optional but strongly recommended API key; without one the shared anonymous daily quota is usually used up | <https://developers.google.com/books/docs/v1/using#APIKey> |
| ISBNdb | books | a **paid** key | <https://isbndb.com/isbn-database> |
| ComicVine | comics, manga in Western editions | a free API key (non-commercial use) | <https://comicvine.gamespot.com/api/> |
| Metron | comics | a free account: user name and password | <https://metron.cloud/accounts/signup/> |
| Thalia | books, manga, comics | nothing; a web page provider, off by default | <https://www.thalia.de> |

The page shows for each provider whether a key is needed (**Key needed**, **Key stored**, **No key needed**). A provider that needs credentials cannot be switched on before they are set.

Web-page providers (Goodreads, Thalia, Bücherserien.de, Amazon, Kobo) read the shops' websites. They are marked **Web page**, off by default, can break when a site changes and may be against a site's terms. Amazon often shows a captcha to servers, which pauses the provider for hours. Thalia's `robots.txt` disallows its search page (`/suche`) for automated clients, and the Thalia search uses it; decide for yourself before you switch it on.

The remaining providers (Open Library, Apple Books, Deutsche Nationalbibliothek, Wikipedia, AniList, MangaDex, MangaUpdates, Kitsu) are on from the start. Each provider's terms and quirks are listed in the [metadata reference](../metadata.md#providers).

## Switch providers on, off and into order

1. Open the provider's row. Use the switch (**Use ...**) to enable or disable it.
2. For a provider that needs a key: choose **Set key** (**Get a key** opens the provider's sign-up page), paste it and choose **Save key** or **Save and switch on**. Keys are stored encrypted on the server (with `secret.key`) and never shown again; **Replace key** and **Remove key** are there when you need them. Removing a key switches the provider off.
3. Drag the handle (or use the arrows) to set the order. Providers are asked from top to bottom and **the first one with a value for a field wins**. The order applies to all libraries of that media type.
4. Some providers have **Settings**, for example the summary language of MangaDex and Wikipedia, or the store of Amazon and Kobo.

Enabling a provider later does not queue anything by itself: use **Refresh metadata** for the library (below), or wait for the periodic refresh.

## Looking up and refreshing

- **New files** are looked up automatically after a scan.
- **Refresh metadata** (under **Look up libraries again**) asks the providers again for every series and book of a library. Values from your files and your edits stay.
- The **periodic refresh** repeats this for old entries. It is set by `TSUNDOKU_METADATA_REFRESH_INTERVAL` (default `168h`, seven days; `0` turns it off), see [Configuration](configuration.md).
- The box **Background work** shows what is queued, running, retrying later or failed.

If a provider is rate limited or unreachable, Tsundoku waits and retries later; credentials never appear in the log.

## Review queue

When Tsundoku finds several plausible matches for a series or volume, it does not guess. These entries wait in the **Review queue** (**To review**), reachable from the library page and from the Metadata admin page. Librarians and admins can, for each entry, **Confirm** the best match, pick another candidate (**Use this**), **Search manually**, or say **Not this one**. See [matching in the reference](../metadata.md#matching).

## Taking values field by field

Librarians and admins decide per field. After **Identify** and a chosen hit, the **Compare and take** sheet lists, for every field the provider offers, your current value next to the provider's value, with a checkbox per field. Only the checked fields are taken. The fields you leave alone stay as they are, also at the next refresh, even if they are empty. The magnifier next to a field in the edit sheet searches all providers for that one field and lists the different values found, with the providers that agree; **Take** writes only that field. A **reset** (arrow) opens a field for the providers again. Details: [Compare and take](../metadata.md#editing-by-hand).

## Writing metadata into files

Only libraries in mode **Managed** are ever written to; **Read only** libraries are never touched.

- Per library, the switch **Write metadata into the files** in the library's settings (also on the Metadata page, as **Write metadata to files**) is on by default. It keeps the metadata in the files up to date a short while after it changes (about 30 seconds after the last change): the OPF in EPUBs, `ComicInfo.xml` in CBZ files, and `series.nfo` and `author.nfo` in the folders ([NFO files](../nfo.md)).
- **Write to files now** writes everything of the library at once. Files that already match are not touched.
- Not written: CBR, CB7, MOBI/AZW and PDF (their metadata stays in the database), and DRM-protected or signed EPUBs (skipped and logged).
- Writes are additive and safe: a temporary file is written and renamed over the original, everything else in the file is copied byte for byte, and permissions are kept. There is no `.bak` copy, so keep your own [backup](backup-and-updates.md) of the library before you switch on write-back for a large collection.

Details: [writing metadata to files](../metadata.md#writing-metadata-to-files).

## Reference

- [Automatic metadata](../metadata.md): providers, matching, precedence, editing by hand.
- [NFO files](../nfo.md): the `series.nfo` and `author.nfo` format.
