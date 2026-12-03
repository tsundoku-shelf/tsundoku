# OPDS catalog

Tsundoku serves an [OPDS](https://opds.io) catalog so that e-reader apps and book readers can browse
your library, download books and, for comics and manga, stream pages without downloading the file.

## Addresses

Enter one of these in your app (replace `tsundoku.example.com` with your server):

| Standard | Address |
|----------|---------|
| OPDS 1.2 (Atom), works with nearly every app | `https://tsundoku.example.com/opds/v1.2/catalog` |
| OPDS 2.0 (JSON) | `https://tsundoku.example.com/opds/v2/catalog` |

`https://tsundoku.example.com/opds` redirects to the OPDS 1.2 catalog.

## Signing in

OPDS apps cannot do a browser login, so they sign in with HTTP Basic authentication using an **app
password**:

1. In Tsundoku open **Account → Devices → Reader apps and e-readers** and create an app password.
2. In the app enter your Tsundoku **username** and that app password.

Your real password does not work for OPDS. An app password can be revoked at any time without
touching your account. Use HTTPS: Basic authentication sends the credentials with every request.

## What you see

- **Continue reading**: books you started and have not finished, most recently read first
- **Recently added**: the newest books
- **Libraries**: every library you may access, then its series, then the volumes of a series.
  Books that belong to no series are listed under "Books without series".
- **Search** by series title, book title and author

You only see what you may see in the web app: libraries assigned to your account and, if your account
has an age limit, only content within it. Hidden content answers "not found".

Feeds are paged (50 entries per page) with `next`/`previous`/`first`/`last` links, so large libraries
stay fast.

## Downloads and covers

Each book has a download link with the correct media type (EPUB, KEPUB as EPUB, PDF, CBZ, CBR, CB7,
MOBI, AZW3) and a readable file name (`<title>.<extension>`). Downloads support HTTP Range requests, so
interrupted downloads can resume. Covers and thumbnails are linked as images.

## Page streaming (OPDS-PSE)

For comics and manga in CBZ, CBR or CB7 format, entries carry an
[OPDS Page Streaming Extension](https://github.com/anansi-project/opds-pse) link. Apps that support it
can read page by page without downloading the whole file:

```
/opds/v1.2/books/<id>/pages/{pageNumber}?maxWidth={maxWidth}
```

`pageNumber` starts at 0. With `maxWidth`, pages wider than that are scaled down to JPEG; smaller pages
are sent unchanged. The link also tells the app how many pages there are and the last page you read in
Tsundoku (`pse:lastRead`). Fetching pages through OPDS does not change your reading progress. PDFs are
offered as downloads only.

## Apps

These apps speak OPDS and should work with Tsundoku. Not every combination has been tested.

| App | Platform | Notes |
|-----|----------|-------|
| KOReader | e-readers, Android | OPDS 1.2, search, downloads |
| Moon+ Reader | Android | OPDS 1.2 |
| Librera | Android, iOS | OPDS 1.2 |
| Panels | iOS, iPadOS | OPDS 1.2, page streaming for comics |
| Chunky | iOS, iPadOS | OPDS 1.2, page streaming for comics |
| Thorium Reader | Windows, macOS, Linux | OPDS 2.0 (use `/opds/v2/catalog`) |

If an app cannot open the catalog, try the other standard, check that you entered the app password and
that the server address is reachable over HTTPS from your device.
