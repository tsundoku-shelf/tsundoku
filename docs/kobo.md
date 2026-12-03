# Kobo sync

Tsundoku can act as the store a Kobo e-reader syncs with, the way Komga and calibre-web do. The
device then gets your EPUB books (converted to Kobo's KEPUB format on the fly), their covers, and
reading progress is exchanged in both directions between the e-reader and the web reader.

## Set up

1. In the web app open **Account, Devices, Reader apps and e-readers** and create a device of the
   kind **Kobo**. Optionally restrict it to some of your libraries. Tsundoku shows one line once:

   ```
   api_endpoint=https://tsundoku.example.org/kobo/<token>
   ```

   The token is the device's password. Anyone who has it can read what the device may read, so keep
   it private. You can create one device per e-reader and revoke them separately.
2. Connect the Kobo to your computer with USB. Open the hidden folder `.kobo/Kobo/` on the device
   and edit `Kobo eReader.conf`. Under `[OneStoreServices]` replace the existing `api_endpoint=...`
   line with the one Tsundoku showed.
3. Eject the Kobo and start a sync from its home screen. The books of your libraries appear after a
   moment; large libraries are delivered in batches of 100 per sync round.

To stop syncing, delete the device in Tsundoku (the e-reader gets no more updates) and restore the
original line `api_endpoint=https://storeapi.kobo.com` in `Kobo eReader.conf`. Books already on the
device stay until you remove them there.

## What syncs

- **EPUB books** (also files that already are Kobo EPUBs, `.kepub.epub`) of the libraries the user
  may see and, if set, the device's libraries. Title, authors, series and volume, description,
  language, publisher, release date and ISBN come with them.
- **Covers**, scaled to the size the device asks for.
- **Reading progress, both ways.** Position, percentage and the status (unread, reading, finished)
  go to Tsundoku when you read on the Kobo and come back when you read in the web reader or on
  another device. When you read on the Kobo, Tsundoku keeps the device's own position; the web
  reader opens at the same percentage in the book. Progress made in the web reader reaches the Kobo
  as a percentage only, because the two use different kinds of positions. The device may therefore
  open such a book at its start and only show the percentage.
- **Removals.** A book that is deleted, hidden from the user (library assignment, age limit) or
  removed from the device's libraries is removed from the device with the next sync.

Not synced: comics and manga (CBZ, CBR, ...), PDF, MOBI and AZW3 files. Convert them to EPUB first
(see [Format conversion](conversion.md)); a library with the target format KEPUB avoids the on-the-fly
conversion. Shelves and collections of the device are not synchronised, and the Kobo's own
"remove from device" does not delete anything in Tsundoku.

### KEPUB conversion

A plain EPUB is converted with kepubify on the first download and the result is cached in
`<data dir>/cache/kepub`, keyed by the book and the size and modification time of its file. The cache
is kept below 2 GB (least recently used entries go first), and entries of changed files are removed.

## The Kobo store

The Kobo asks its store for more than the library: the store front, recommendations, its user
profile and analytics. Tsundoku passes those requests on to `storeapi.kobo.com` (without your token or
any cookie) and returns the answer. If the store cannot be reached, refuses the device (usual when
it never signed in with a Kobo account) or the proxy is switched off with `TSUNDOKU_KOBO_STORE_PROXY=false` (default `true`; `0` works too), Tsundoku answers with minimal
stubs so the device does not report errors. Store features then simply do not work. Books you bought
from Kobo keep working as long as the device may talk to the store. With the proxy off, Tsundoku
never contacts Kobo.

## Network and HTTPS

The Kobo must be able to reach Tsundoku from wherever it syncs. For use outside your home network
put Tsundoku behind a reverse proxy with HTTPS; the token travels in the URL, so do not expose the
plain HTTP port. Older Kobo firmware may not know recent certificate authorities; Let's Encrypt
works on current firmware.

Tsundoku builds the addresses it hands to the device from the `Host` header of the request (and
`X-Forwarded-Proto` for https). Make sure your proxy keeps the `Host` header, or set the public
address of the server explicitly with `TSUNDOKU_PUBLIC_URL` if it differs.

Kobo requests can carry large headers, because the device echoes the sync token of the store. If
sync fails with "400 Request Header Or Cookie Too Large" or a 502 behind nginx, raise the proxy
buffers, for example:

```nginx
proxy_buffer_size 128k;
proxy_buffers 4 256k;
proxy_busy_buffers_size 256k;
```

Downloads support ranged requests, so interrupted book downloads resume.
