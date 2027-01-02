# Changelog

All notable changes to Tsundoku are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Night light in the reader: makes manga, comics, books and PDFs darker than the lowest brightness of the screen, and warmer. Open it with the moon (**Night** on a phone), or swipe up and down along the left edge of the page. It can also turn on by itself in the evening, and is remembered per device. See [Reading](https://tsundoku-shelf.github.io/tsundoku/user/reading/#night-light).

## [0.4.0] - 2027-01-02

Books read aloud, boards of your own, more automatic offline reading and calmer shelves.

### Upgrading

- **Database migrations 0046 to 0049** run on start. There are no down migrations: take a backup of the data folder before you update if you may want to go back to 0.3.0.
- There are no new required settings. Server voices for reading aloud are optional and need a second container, see [Read aloud with server voices](https://tsundoku-shelf.github.io/tsundoku/admin/read-aloud/).
- **Files imported from requests are renamed by themselves** in managed libraries with a naming scheme, once their metadata is known. Files that are already in the library are not touched.
- **Narrated books** add `<data>/narrations` to the data folder. It can grow large; include or leave it out of your backups on purpose, see [Backup and updates](https://tsundoku-shelf.github.io/tsundoku/admin/backup-and-updates/).
- **Android app:** device voices for reading aloud need app 2.1.0, and waiting for Wi-Fi before new volumes are saved needs app 2.2.0.

### Added

- Boards: shelves of your own for series, single volumes and books from all libraries, under **Library → Boards**. Fill them with the plus of a board or with **Add to a board** on a series or book, and arrange boards and entries in your own order. See [Library](https://tsundoku-shelf.github.io/tsundoku/user/library/#boards).
- Mark books as read or unread on the home page with one tap on the **Read** / **Unread** label, as in the library (under a cover the label shows the volume or the author, and the file format under **More by** an author). The cards stay in place until you open Home again, and **Undo** restores the previous state. See [Getting started](https://tsundoku-shelf.github.io/tsundoku/user/getting-started/#the-home-page).
- New volumes download by themselves: after **Save unread volumes offline** on a series, or with **Save new volumes offline** in its menu, this device saves volumes added later, by default only on Wi-Fi where the browser can tell. It works only while the app is open and online: iOS Safari, the Android app and Firefox have no periodic background sync (only an installed Chrome would, and that is not used). See [Offline reading](https://tsundoku-shelf.github.io/tsundoku/user/offline/#new-volumes-download-by-themselves).
- Remove read books automatically: a switch under **On this device**, off by default and set per device, takes saved books off the device once you have finished them, and asks first when you mark one as read yourself. Nothing is deleted on the server. See [Offline reading](https://tsundoku-shelf.github.io/tsundoku/user/offline/#on-this-device).
- Two colour variants for the Ink theme: **Colour dots** (book spines, series pictures and author portraits in colour) and **Woodcut** (indigo lines, warm paper, a wooden shelf board). Black and white stays the default. Choose them under **Account → Appearance** or in the avatar menu. See [Getting started](https://tsundoku-shelf.github.io/tsundoku/user/getting-started/#theme-and-colour-mode).
- Equally tall books: under **My account**, in the new **Shelf** card, you can show all volumes of a book series at the same height on the shelves. It is off by default and saved on your account. Manga and comics are always equally tall. Migration 0048. See [Your account](https://tsundoku-shelf.github.io/tsundoku/user/account/#shelf).
- Hide read books: an eye button next to the sort control takes finished books and series off the shelves. It is saved per user, for each library and for the overview. Search, authors and series pages still show everything. Migration 0047. See [Library](https://tsundoku-shelf.github.io/tsundoku/user/library/#hiding-read-books).
- Read aloud: EPUB, MOBI and AZW3 books can be read to you, with `R` or the loudspeaker button. The spoken sentence is highlighted and the pages turn by themselves. See [Reading](https://tsundoku-shelf.github.io/tsundoku/user/reading/#read-aloud).
  - Voices of your device work without any setup. The text stays on the device unless the voice is marked "Online".
  - Optional server voices that sound more natural: a second container, `tsundoku-voice`, with Pocket TTS (CPU) or VoxCPM2 (NVIDIA GPU, tag `-cuda`). They read several sentences in one go, like a reader; Pocket TTS gets numbers, capitals, Roman numerals and some abbreviations written out. It also follows the text: in German and English it whispers, speaks softly or raises its voice as the speech tags say, statements and clauses do not end on a rising pitch like questions, it pauses by fixed rules at punctuation like an audiobook reader, and garbled passages of narrated books are generated again (`VOICE_ACTING`, on by default). Nothing goes to a cloud service. Set `TSUNDOKU_VOICE_URL`. See [Read aloud with server voices](https://tsundoku-shelf.github.io/tsundoku/admin/read-aloud/).
  - Narrate whole books ahead of time: librarians start it on the page of the book, with a sample of each voice, and the server works through it in the background and always lets listeners go first. What is finished can be heard at once. Narrated books play without pauses and can be saved with their audio to listen offline. The audio is kept in `<data>/narrations` (about 36 MB per hour) until somebody deletes it. Migration 0046. Books narrated with an earlier development build sound better when narrated again. See [Narrated books](https://tsundoku-shelf.github.io/tsundoku/user/reading/#narrated-books).
- The screen stays on while a book, comic or PDF is open in the reader. After 15 minutes without input it may turn off as usual. Needs HTTPS and a current browser (on iPhones iOS 16.4 in Safari, 18.4 from the home screen). See [Reading](https://tsundoku-shelf.github.io/tsundoku/user/reading/#screen-stays-on).

### Changed

- Files imported from requests get the name the library's scheme asks for by themselves: the folder uses what is already known of the series, such as its year, and the file is renamed once its metadata has been found, usually a few minutes after the import. Only files Tsundoku placed itself are renamed. Migration 0047. See [Conversion and naming](https://tsundoku-shelf.github.io/tsundoku/admin/conversion/).
- The **Gaps** view is easier to scan: sections for missing, fully requested and unknown, and a strip of volumes for each series. It now also lists series whose number of volumes is unknown; enter the number there, or look it up at the providers for all of them at once. See [Requests](https://tsundoku-shelf.github.io/tsundoku/user/requests/#all-missing-volumes-at-once).
- A book counts as started only after it has been open for a minute: looking in briefly leaves it unread, or finished if you had finished it. See [Reading](https://tsundoku-shelf.github.io/tsundoku/user/reading/#progress-and-sync).
- **On this device** is clearer: saved books are grouped by series, with the volumes in order, and selecting one opens it. The settings are a sidebar on wide screens and a **Settings** button on phones, and each series that downloads new volumes has a switch.
- On wider screens, the head of the library pages with search, sorting and filters stays in view while scrolling.
- Everyone can now cancel their own requests in every active state, also while they are searching, downloading or being imported; cancelling a download or an import asks first. The download is removed from the client: partly downloaded data is deleted, finished files stay. See [Requests](https://tsundoku-shelf.github.io/tsundoku/user/requests/#cancel-repeat-clear).

### Fixed

- A library scan no longer removes a book, and its reading progress with it, when the file is there but cannot be opened, as can happen on Docker Desktop bind mounts. **Check for new volumes** says so when it finds such files, and the log names them. See [Scanning](https://github.com/tsundoku-shelf/tsundoku/blob/main/docs/scanning.md).
- **On this device** shows the title, series and volume of books that are still downloading, waiting or failed, instead of only a number.
- The page curl with a single page looks like a page now: the turned sheet disappears behind the spine instead of landing beside the book, and in comics and PDFs turning back pulls the previous page out from the spine, with the page showing faintly through the back of the sheet. Pages also no longer jump on phones.
- **Update offline copy** on the page of a book did nothing; it now replaces the saved copy.
- On a phone, the display settings of the book reader now slide over the page. Before, opening them squeezed the text into the space above and laid it out again.
- The list of duplicate covers could stay empty, and its count out of date, when a check ended at the wrong moment.
- The page turning choices in the display settings of the reader stand in one row on a phone. If the labels need more room, the row scrolls sideways.

## [0.3.0] - 2026-12-26

Bookmarks and notes, whole series from the request search, a view of all missing volumes, a richer home page and an official Android app.

### Upgrading

- **Database migrations 0041 to 0045** run on start. There are no down migrations: take a backup of the data folder before you update if you may want to go back to 0.2.0.
- **Authors listed twice are merged on the first start** when their names differ only in word order, case or punctuation ("King, Stephen" and "Stephen King"). No files are written for this, but the merge itself has no undo.
- **Author names in manga and comic libraries:** the **Author names** setting of a library now applies to every kind of library. In managed libraries it also decides how author folders and file names are written.
- **Installed dictionaries are downloaded and built again** in the background, one at a time, for the better word hints. The old one stays usable meanwhile. "Update automatically" under Dictionaries turns this off for later updates.
- **Page counts** are read from the files in the background after the update. Scripts that send `page_count` to the metadata API get an error now.
- **Thalia** is gone from the metadata providers; nothing to do.
- **Android app:** if your reverse proxy answers `/.well-known/` itself, pass `/.well-known/assetlinks.json` on to Tsundoku. See [Android app](https://tsundoku-shelf.github.io/tsundoku/admin/android-app/).

### Added

- Better word hints: for many words each meaning now has its own difficulty level and short explanation, and the sentence can pick the meaning. They were made once with language models (Claude Haiku and Claude Sonnet) from Wiktionary and are downloaded with the dictionary; nothing is sent anywhere while you read. Installed dictionaries are reinstalled for this. Admins can change the source with `TSUNDOKU_HINTS_URL_DE` and `TSUNDOKU_HINTS_URL_EN`. See [Dictionary](https://tsundoku-shelf.github.io/tsundoku/dictionary/#word-hints).
- Full screen in the reader, with a button in the top bar or `F`. The choice is remembered for the next book. On a phone, pages then use the whole screen, including the area around the camera cutout. Not on iPhones, where Safari does not allow it. See [Reading](https://tsundoku-shelf.github.io/tsundoku/user/reading/#full-screen).
- A slim progress bar below scrolled books and webtoons that fills while scrolling and no longer covers the text. See [Reading](https://tsundoku-shelf.github.io/tsundoku/user/reading/#scrolled-reading).
- Librarians can delete a second cover on page 2 directly in the reader (CBZ and EPUB in managed libraries), with undo. See [Reading](https://tsundoku-shelf.github.io/tsundoku/user/reading/#deleting-a-second-cover).
- Bookmarks and notes in the reader, for books, comics and PDFs. Set a bookmark with the ribbon in the top bar or `B`, write a note on a page with `N`, or note a word, sentence or paragraph of a book from the dictionary card; the passage stays highlighted. Lists in the contents panel (in comics in their own panel) jump to the place, and removing can be undone. They are private to each user, sync between devices and work offline. See [Reading](https://tsundoku-shelf.github.io/tsundoku/user/reading/#bookmarks-and-notes).
- Create a whole series from the request search: series hits (manga, comics and real book series) open a list of their volumes, and the chosen ones are requested. The series is on the shelf at once and fills up. Librarians can remove a series without books again. See [Requests](https://tsundoku-shelf.github.io/tsundoku/user/requests/#add-a-whole-series).
- Mark books and series as read or unread in one tap: the small tag under a book, a volume or a series bundle is now a button (ring or check mark), as are the state in the list view of a series and a new button next to its progress. A message offers **Undo**, which also brings back reading positions. API: `PUT /api/v1/progress/restore`, `previous` in the answer of `PUT /api/v1/series/{id}/read`, and `volume_progress` in series lists. See [Library](https://tsundoku-shelf.github.io/tsundoku/user/library/#marking-as-read).
- Volumes you are reading show their ribbon inside a series bundle too, on the spine and on the fanned cover.
- Official Android app: enter the address of your server on first start and Tsundoku opens fullscreen in the app's own web view (Android System WebView 111 or newer, no Chrome needed), with offline reading as in the browser. The system bars follow the theme at once. When updating from app 1.x, sign in again once and save offline books again. Get it from Google Play (soon) or as an APK from [tsundoku-android releases](https://github.com/tsundoku-shelf/tsundoku-android/releases). See [Android app](https://tsundoku-shelf.github.io/tsundoku/user/android-app/).
- The server accepts passkey sign-ins from the official Android app and from the apps listed in `TSUNDOKU_ANDROID_CERT_FINGERPRINTS`. Known problem: in app version 2.0.0 passkeys can still fail on the device; sign in with your password there until an app update fixes it.
- The server serves `/.well-known/assetlinks.json` so the Android app may use its passkeys (and Chrome shows app versions 1.x fullscreen). Forks and self-built apps can be added with `TSUNDOKU_ANDROID_CERT_FINGERPRINTS` and `TSUNDOKU_ANDROID_PACKAGE`. See [Android app](https://tsundoku-shelf.github.io/tsundoku/admin/android-app/).
- **Gaps**, a third view of the library next to Shelf and Authors: all missing volumes of all series in one place, with requests per series or per volume, for librarians and admins. See [Requests](https://tsundoku-shelf.github.io/tsundoku/user/requests/#all-missing-volumes-at-once).
- On Android phones, the install hint offers the Android app instead of the web app and can open it with your server filled in. Inside the app, the hints are hidden.
- Author spellings that differ only in word order, case or punctuation are merged into one author automatically, and each library has a setting for how names are shown (**Author names**: *First Last* or *Last, First*). See [Library](https://tsundoku-shelf.github.io/tsundoku/user/library/#authors).
- Similar spellings ("Marc-Uwe Kling" and "Mark-Uwe Kling"), missing middle names and small typos are suggested as possible duplicate authors.
- The home page has six new sections: Up next, More by an author, Almost complete, On the way, Coming soon and Your reading year. With **Customise** you choose which sections you see. See [Getting started](https://tsundoku-shelf.github.io/tsundoku/user/getting-started/#the-home-page).
- Separate app for older devices (Android 5 to 7) with its own browser engine, recognised by the web app like the normal Android app. On those devices Tsundoku offers this app instead of the normal one, and browsers too old to run Tsundoku show a notice with the download instead of a blank page. See [Android app](https://tsundoku-shelf.github.io/tsundoku/user/android-app/#older-devices-android-5-to-7).
- Android app: change the server or check for updates from the account settings, and use a different server from the sign-in page.
- Dictionaries that a new version builds differently (for example for better word hints) are reinstalled automatically in the background after an update, one at a time. The old dictionary stays usable meanwhile. Admins can turn this off with "Update automatically" under Dictionaries.
- Librarians can check a single series for new volumes from the "⋯" menu on its page, without a scan of the whole library. See [A series](https://tsundoku-shelf.github.io/tsundoku/user/library/#a-series).

### Changed

- Changing the series of a book offers every free volume of the series: missing, special, requested, announced and hidden ones, each labelled.
- On phones, all display settings of the book reader are in one sheet to scroll through; the "All settings" button is gone.
- On phones, the sections of **My account** are now books on the shelf at the top of the page, replacing the buttons below it.
- Requests prefer single volumes: collected editions (omnibus, box set, "Gesamtausgabe") are listed last in the search and are not grabbed automatically for a single volume, and packs of several volumes only when the volume is not available alone.
- On touch devices, press and hold on covers, links, buttons and pictures no longer opens the browser's menu. Text fields, text selection and the dictionary's press and hold work as before.
- The home page leads to the details of a book: a button on the **Continue reading** cards, the covers under **New on the shelf**, and the volumes under **New in your series**. The rest of a **Continue reading** card and the read buttons still open the reader. See [Getting started](https://tsundoku-shelf.github.io/tsundoku/user/getting-started/#the-home-page).
- The page count is read from the file and is no longer a metadata field: it cannot be edited, locked, picked or searched, and providers do not change it. EPUB, MOBI and AZW3 books now have one too, estimated ("about 350") where the file has no fixed pages. Books already in the library get theirs in the background after the update. A `page_count` sent to the metadata API is rejected. See [Scanning](https://tsundoku-shelf.github.io/tsundoku/scanning/#page-count).

### Removed

- The Thalia metadata provider, because thalia.de refuses requests from servers. Metadata already taken over stays; German data still comes from DNB and Bücherserien.de.

### Fixed

- Creating users, changing roles, resetting a password or second factor and creating app passwords failed with "current password is wrong", because the web app never asked for it. It does now.
- The reader stayed empty until a manual reload when the server had been updated while the page was open. The page now reloads by itself once.
- The Scroll view of books was white in dark mode, and scrolling stopped at the end of every chapter. The wheel and swipes now continue into the next or previous chapter.
- On phones, the lower settings in the half-open reader sheets could not be reached.
- After merging or renaming an author, moving or deleting a book, Back had to be pressed twice. Back also closed the edit sheet together with the match progress dialog.
- Two libraries changed at the same time could end up with overlapping folders, a library whose covers could not be listed left them behind when deleted, and a failed save of a volume list could leave it half saved. Lists cut short by a database error are now reported instead of shown incomplete.
- A failed passkey no longer says "The server cannot be reached": Tsundoku now says what went wrong on the device, with the technical name of the error.
- Release search: an author spelled differently in the release name (other word order, long vowels, written together, such as "Natsu Hyuuga" for "Hyuganatsu") no longer rejects the release. A manual search that finds nothing suitable with the author is repeated without the author. Large releases (over 40 MB) that name no format are never grabbed automatically for a book.
- Books read in the Scroll view are now marked as finished at the end: progress counts up to the end of the visible part, as with pages, and the position after a chapter change is saved correctly.
- Requests for a volume no longer download another one: numbers without "Vol." or "Band" (`Title 20`, `Einzelband 14`) are recognised, and a release that shows no number is not grabbed automatically unless it carries the volume's own title. The release list says when nothing fits yet.
- Identifying: a hit by the wrong author is now rated much lower, also in the manual Identify search and the field search with your own search text. Author names that only look alike no longer count as the same person, while initials, full names and pen names known as aliases do.
- Word hints in the reader came slowly or not at all on busy or slower servers (requests ran into the 60 s limit). The server now caches the difficulty of compound and derived words, runs at most two hint requests per dictionary at a time, and stops computing hints for a section once the reader has left it.
- When a metadata provider refuses or does not answer a manual search (Identify, cover, field and series picture search), Tsundoku now says which provider and why, and when it tries again, instead of "Nothing found" next to "Something went wrong on the server". A paused provider is no longer reported as not enabled, and the server log tells a block (HTTP 403, captcha) apart from a rate limit.
- **Mark as read** had no effect on a book an e-reader had reported as finished below 100 %.
- When a book series turns and fans out on hover, the covers of volumes with a shorter spine are no longer cropped and stretched.
- A volume requested from a series page no longer ends up in a second series of the same name. It is imported into the library (and library folder) of that series and put into it, and scans no longer create a second series when a series without a folder gets one, or the other way round.

## [0.2.0] - 2026-12-16

A security release with new tools for keeping series and authors tidy. Read **Upgrading** before you update: the Docker container no longer runs as root.

### Upgrading

- **The container runs as an unprivileged user.** It starts as root only to set the owner of `/data`, then runs Tsundoku as `PUID`:`PGID` (default `1000`:`1000`). On the first start of 0.2.0, `/data` is chowned to that user once (recursively, which can take a moment on large data folders). Library and download folders are never chowned: set `PUID`/`PGID` to the owner of your library folders so **managed** libraries stay writable. Docker's `user:` option works too; then make `/data` writable for that user yourself. Details: [Installation](https://tsundoku-shelf.github.io/tsundoku/admin/installation/#running-as-a-non-root-user).
- **Files that 0.1.0 created in your libraries belong to root.** Earlier versions ran as root, so folders, converted and renamed files, `series.nfo`, `author.nfo` and portraits that Tsundoku wrote into **managed** libraries are owned by root, some readable only by root. As `PUID`:`PGID` Tsundoku can no longer change, and in part not even read, them. Hand them over once before or right after the update, for example `sudo chown -R 1000:1000 /path/to/library` on the host, or `docker run --rm -v /path/to/library:/library alpine chown -R 1000:1000 /library` (use your `PUID`:`PGID`).
- **Optional hardening for your compose file:** the example now sets `no-new-privileges`, `cap_drop: ALL` and adds back only `CHOWN`, `DAC_OVERRIDE`, `FOWNER`, `SETUID` and `SETGID`. If you copy it, keep those five capabilities, or the start-up step cannot take over `/data`.
- **Database migrations 0038 to 0040** run on start. There are no down migrations: take a backup of the data folder before you update if you may want to go back to 0.1.0.
- **Download clients:** a client that redirects to another scheme, host or port (for example from `http://` to `https://`) is no longer followed; enter the final address. When you change the address of a saved client to another server, enter its password or API key again.
- **Imports:** without a path mapping, download folders that are, or contain, the data folder or a library folder are refused (`/data/downloads` is fine). If a request now fails with a path hint, configure a path mapping.
- **Single sign-on:** sessions created through the provider end after 24 hours (`TSUNDOKU_OIDC_SESSION_HOURS`); then the person signs in at the provider again.
- **Confirming with your password:** creating users, changing a role, resetting a password or second factor, and creating an app password now ask for your current password. A password reset by an admin revokes the person's app passwords (OPDS, Kobo); changing your own password does too, unless you untick the box.
- **Kobo:** earlier versions wrote the Kobo sync token into the access log. If you share or keep old logs, revoke the Kobo app password and create a new one.

### Added

- Volume editor for series ("Edit volumes" in the series menu): set the volume count, add, hide and renumber volumes, and edit the title, author and release date of each volume. Hand-kept values win over providers and survive metadata refreshes and rescans.
- Take metadata field by field: "Take this match" opens a comparison of current and new values with a checkbox per field, list fields can be replaced or extended, and locked fields can be unlocked in place. Each field in the edit sheet can search all providers for that one field. Taken and declined values are kept on refresh.
- Edit authors and merge duplicate spellings ("FURUDATE Haruichi", "Haruichi Furudate"). Old names are kept as aliases, so rescans and read-only libraries map to the merged author. The authors view suggests likely duplicates.
- The library overview has the Shelf / Authors switch too, listing the authors of all libraries you can see.
- Release picker for requests: clearer download errors, simpler filters and readable release titles.

### Changed

- The metadata review queue shows one entry per series or book with the candidates of all providers, instead of one entry per provider.
- Matches from another series (for example "Biser Strip #41: Asterix" for Asterix 41) are rated down. A different series name by the same authors still counts as a translation.
- Wikipedia volume lists are read in the language of the series; titles in another language are filled by the per-volume lookup.
- Requests for a missing volume use the author of that volume where providers know it, instead of the series author.
- Volume titles on the shelf no longer shrink to a bracket or nothing, and generic file-name titles ("Asterix - 041") are replaced by the title providers know.
- Plain title pages are no longer offered as a second cover in the duplicate cover check.
- Project website: wider docs layout, readable tables and code blocks, theme and language menus, new footer, and working guide screenshots.

### Fixed

- Dictionary lookups could hang forever ("Looking up ...") after several word hint requests at once.
- Metadata write-back failed for EPUB and CBZ files whose zip stores folder entries; those failed jobs are queued again after the update.
- Deleted books' ids were reused, so a new book could show the cached cover of a deleted one. Ids are never reused now, and book cover URLs change when the cover changes.
- A request cancelled while its download was being imported no longer ends up in the library.

### Security

This release fixes the findings of a security review in December 2026.

- Second factor: wrong codes are no longer forgotten after a correct password, so the account lock now also stops guessing of authenticator codes.
- Sign-in throttling is keyed by user name and address, so failures from one address cannot lock someone out everywhere; a looser per-account limit still slows distributed guessing. OPDS and Kobo only throttle failed attempts. The throttle's memory use is bounded.
- Sensitive admin actions and new app passwords require the current password; password changes revoke app passwords (see Upgrading).
- Single sign-on sessions have a maximum lifetime, so revoking a person at the provider takes effect. Skipping Tsundoku's own second factor for SSO sign-ins is intended and now documented.
- Images with more than 100 megapixels are rejected before decoding, so a crafted cover cannot exhaust memory during a scan.
- Comic archives (CBR, CB7) are read in bounded batches, with limits per page, per archive and for the reader's page cache.
- PDF rendering and covers are bounded: PDFs with more than 10000 pages are refused, pages are rendered in chunks of 50 with a 2 GiB disk budget and width and height limits, and the output of `mutool show` is capped.
- Imports stream archive entries to disk with a 4 GiB limit instead of holding them in memory, and only read from the download folder of the path mapping (symlinks are not followed).
- Stored download client passwords and API keys are only sent to the same scheme, host and port, and cross-host redirects are refused.
- Cover and banner downloads in the background go through the guarded image fetcher, which blocks internal and special-purpose addresses. The cover proxy only fetches addresses the server signed itself.
- EPUB content is sanitized before it reaches the reader: scripts, frames, event handlers and active URLs are removed, in addition to the Content Security Policy.
- The Kobo sync token and query values are redacted from the access log.
- Librarians limited to some libraries can no longer rename, merge or change the portrait of an author who also appears in libraries they cannot access.
- Docker: the container runs Tsundoku as an unprivileged user; Calibre, MuPDF and the archive tools get a minimal environment (no `TSUNDOKU_*` settings or secrets) and, where `prlimit` is available, limits for file size, CPU time and (not for Calibre) address space. A `.dockerignore` keeps local `data/` and `secret.key` out of image layers.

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

[Unreleased]: https://github.com/tsundoku-shelf/tsundoku/compare/v0.4.0...HEAD
[0.4.0]: https://github.com/tsundoku-shelf/tsundoku/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/tsundoku-shelf/tsundoku/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/tsundoku-shelf/tsundoku/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/tsundoku-shelf/tsundoku/releases/tag/v0.1.0
