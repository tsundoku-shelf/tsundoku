# Install on a phone and read offline

Tsundoku is a progressive web app (PWA). You can put it on the home screen of a phone or tablet, save
books on the device and read them without a connection. Reading progress, bookmarks and notes made offline are
sent to the server once the device is online again.

## Installing

| Platform | How |
| --- | --- |
| Android (Chrome, Edge, Samsung Internet) | Account menu, **Install app** (the browser then shows its own dialog), or the browser's menu, "Install app". On a phone the home page also shows a small hint card; dismissing it is remembered. |
| iPhone and iPad (Safari) | Safari has no install dialog for web apps. **Install app** in the account menu (or **Show how** on the hint card) shows the steps: Share, then "Add to Home Screen", then Add. |
| Desktop (Chrome, Edge) | The install icon in the address bar, or **Install app** in the account menu. |

The menu entry and the hint disappear once the app is installed (opened from the home screen).
The manifest sets `display: standalone`, the icons (including a maskable one and the 180 px
`apple-touch-icon`) and a shortcut to **On this device**. The icons are rendered from
`web/public/favicon.svg` by `web/scripts/make-icons.mjs`; the PNGs are committed.

Installing needs HTTPS (or `localhost`), like every service worker. Behind a reverse proxy, serve Tsundoku
over HTTPS and set `TSUNDOKU_PUBLIC_URL`.

## Saving books for offline reading

- **Book page**: **Save offline** next to Read. It shows the progress, can be cancelled, and then turns into
  **On this device** with a button to remove the book from the device again. If the file on the server
  changed since (its size), the button offers **Update offline copy**.
- **Series page**: **Save unread volumes offline** downloads every volume that is not finished yet, with
  one overall progress, and follows the series. **Save new volumes offline** in the same menu switches
  following on and off by itself. See [New volumes of a series](#new-volumes-of-a-series).
- **On this device** (`/offline`, in the account menu): the saved books grouped by series with cover, size and
  progress, remove one or all, the storage used and about how much is free, the sync state and the settings
  below. The settings are a sidebar on wide screens and a sheet behind **Settings** otherwise.

Downloads run one after another in the page. If the device is full, the download stops with a message and
removes what it already stored.

### What is stored

Per book, in the Cache Storage cache `tsundoku-offline-v1`:

| Book type | Stored |
| --- | --- |
| EPUB, MOBI, AZW3 | `GET /api/v1/books/{id}/file` |
| PDF | the file, plus PDF.js (library chunk, worker and standard fonts), which the service worker keeps in its own cache |
| CBZ, CBR, CB7 | the page list, every page image and every thumbnail |
| EPUB, MOBI, AZW3 with a [narration](speech.md#narrations-whole-books-ahead-of-time), if chosen | the index of the passages and the audio in parts of about 8 MB |
| all | the book record, the reader settings, the reading progress, your bookmarks and notes, and the cover |

An index of the saved books (title, series, size, user, download time) lives in IndexedDB
(`tsundoku-offline`), next to the queues of reading positions and of bookmark and note changes that still wait
to be sent.

The service worker (`web/src/sw.ts`) answers requests for exactly these URLs from the cache: files, pages,
thumbnails and covers cache first (with `Range` support, so PDFs open), the JSON network first with a 3 second
timeout and the stored copy as fallback. It never stores anything by itself; only a download does. The narration is not answered by the service worker: the reader looks
its passages up in the cache itself (`web/src/reader/book/speech/stored.ts`). Everything else
(the library, search, requests ...) needs a connection.

### Removing read books

**Remove read books automatically** under **Automatic** on **On this device** is a setting of the device (`localStorage`,
`tsundoku.offline.removeRead`, off by default; it survives signing out). The logic is in
`web/src/offline/removeRead.ts`.

- **Rule**: a saved book is removed, with its narration, once its progress is `completed`. Books that are open,
  have a running or queued download, or an unsent reading position, bookmark or note, stay for the moment.
- **Marked as read by hand** on this device (one tap, the book page, the series menu): the saved copy gets
  `keepRead` and a question offers to remove it. It has no timer; unanswered, the book stays. Nothing is
  removed while such a request runs.
- **Server confirmed**: the service worker answers the progress of a saved book from the stored copy when the
  network fails, so the sweep asks for `/api/v1/books/{id}/progress?fresh`, which the worker does not find in
  its cache. Without a clear answer nothing is removed. The answer also updates the stored progress.
- **Open books**: the reader holds a shared Web Lock (`tsundoku-reading-{id}`), and removing needs the
  exclusive one, so a reader in another tab counts too. Without Web Locks (no HTTPS) only the current tab is known.
- **`keepRead`**: set on the index entry when a book is already read when it is saved, when it is marked as read
  by hand, or when you choose **Keep** while turning the setting on. Such a book stays until it has been seen
  unfinished and is finished again.
- **When**: shortly after the reader is closed, after marking as read or unread, when
  the setting is turned on, at start and when the browser goes online (after the queues were sent), and at most
  once a minute when the app returns to the foreground.

### New volumes of a series

A device can follow a series: unread volumes added to it later are downloaded without being asked for, while the
app is open and online. The records are in the `follows` store of IndexedDB (per series: user, title, dealt-with
volumes, failures, why something waits, time of the last check); the logic is in `web/src/offline/follow.ts`.

- **Start**: **Save unread volumes offline** follows the series and downloads what is missing.
  **Save new volumes offline** alone only takes volumes added from then on.
- **Dealt with**: these are never downloaded by themselves (again): what existed when following began (unless
  wanted right then), everything downloaded once, every cancelled download and volumes first seen already read.
  So a volume removed by hand or by "remove read books" does not come back, even if marked unread later. A
  download that was not finished (the app was closed) is still wanted and starts again.
- **When**: at start, when the browser goes online, when the app returns to the foreground if the last check is
  five minutes old, every 15 minutes while visible, and when the page of a followed series shows a volume not seen
  yet. Queued positions and marks are sent first, then read books are removed, then the series are asked for.
- **Server**: `GET /api/v1/series/{id}` without cache. A 404 from the API ends following (the series is gone or
  not visible any more); saved books stay. A 401 stops the run, other errors are tried again next time.
- **Wi-Fi**: automatic downloads wait while `navigator.connection` reports `cellular` (or data saving, if it does not tell the type), unless
  **Also over mobile data** (under **Automatic** on **On this device**) is on (`localStorage`, `tsundoku.offline.followMobile`). Browsers without the
  connection type (Safari, Firefox, most desktop browsers) cannot tell, so there they load over any connection.
  Downloads started by hand are not affected.
- **Space**: a volume is only started if 1.2 times its size fits into 90 % of the free space the browser
  estimates. After a full device nothing is started automatically for a day, or until the free space has grown by
  the size of that volume.
- **Failures**: a failed volume is tried again a day later at the earliest, three attempts in total. Lost
  connections do not count.
- **Two tabs**: a download holds the Web Lock `tsundoku-download-{id}`, so only one tab loads a book.
- Narration is not downloaded. Signing out forgets all follows.
- **Limit**: nothing happens while the app is closed. iOS Safari, the WebView of the Android app and Firefox have
  no periodic background sync; only an installed Chrome would, and that is not used.

### Starting without a connection

When the app starts and the server cannot be reached (or the browser is offline), and the device holds books of
the last signed-in user, Tsundoku opens a small offline shell: an "offline" notice, **On this device** and the
reader. When the connection returns, the app loads normally again. Without saved books the usual error screen
appears.

### Privacy

Signing out deletes all saved books, the index, the followed series, unsent reading positions and unsent bookmarks and notes from
the device. The same happens
when a different user signs in on the device. Do not rely on offline copies on a shared device without signing out.

## Reading progress sync

While offline (or when a save fails because the server cannot be reached), the reader keeps the latest position
of each book in the IndexedDB queue and in the stored progress of the book, so reopening it offline resumes there.
The queue is sent when the app starts, when the browser goes online and when the app returns to the foreground:

```
PUT /api/v1/books/{id}/progress
{"locator": "...", "percent": 0.42, "updated_at": "2026-05-01T08:15:00Z"}
```

`updated_at` is optional (RFC 3339). With it, the server stores that time (UTC, in the same format as for other
saves) and **only replaces the stored position if it is not older**: the reading that happened last wins, so a
stale offline position never overwrites newer reading on another device. A time in the future is clamped to
now. Without `updated_at` a save works as before and always wins. The device's clock decides for offline readings,
so a clock that is far off can make an offline position lose (or win) wrongly.

## Bookmarks and notes sync

A new, changed or deleted bookmark or note shows at once and is sent right away. When that is not possible
(offline, server unreachable or busy, session expired) the change is queued in IndexedDB, only the latest one
per mark, and sent on the same occasions as reading positions. The reader applies queued changes to the list it
shows. For a saved book the list is stored with it and kept current; a book saved before bookmarks existed gets
it the next time it is opened online.

Conflicts between devices:

- A queued change carries the time it was made (`updated_at`). The server only replaces a mark if that time is
  not older than the stored one: the latest change wins. A time in the future is clamped to now.
- A deletion carries no time and always applies.
- There is no record of deletions: a change queued on one device for a mark that was deleted on another creates
  it again.
- A change the server refuses (for example the book is no longer shared with you) is dropped.

See the [marks API](reader.md#marks).

## Limits

- **iOS and Safari** limit and evict storage. A site that was not opened for about seven days can lose its data
  (not for an app added to the home screen, but do not count on it). Open the app now and then, and check
  **On this device** before a trip. `navigator.storage.persist()` is requested on the first download; browsers
  may refuse.
- The quota is a share of the free disk space and differs per browser. Large comic volumes can need hundreds of
  megabytes; the page shows the usage.
- Metadata edits, library browsing, search and requests need a connection. Reader settings changed offline are
  not saved.
- A book is saved in the form the server delivers it at that moment (a later conversion or metadata write-back is
  not picked up until you update the offline copy).
- Fonts and PDF.js data that were never used are not available offline (CJK fonts for PDFs, for example).
- A new version of the app is picked up automatically (the service worker updates itself and the page reloads).
