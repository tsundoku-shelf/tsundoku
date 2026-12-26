# Release notes

What changed for you in each version, and what to do when you update. The complete list of changes is in the [changelog](../../CHANGELOG.md). How to update and roll back is described in [Backup and updates](backup-and-updates.md).

## 0.3.0 (December 2026)

Bookmarks and notes, whole series from the request search, a view of all missing volumes, a richer home page and an official Android app.

### Before you update

- **Take a backup** of the data folder. The update runs database migrations, and an older version cannot read the migrated database. Rolling back to 0.2.0 needs that backup.
- Authors listed twice are **merged on the first start** when their names differ only in word order, case or punctuation, such as "King, Stephen" and "Stephen King". Your files are not changed for this, but the merge has no undo.
- There are no new required settings. Coming from 0.1.0, also read the notes for 0.2.0 below.

### What may behave differently

- **Dictionaries** you have installed are downloaded and built again in the background, one at a time, for the better word hints. The old one stays usable meanwhile. **Update automatically** under Dictionaries turns this off for later updates.
- **Author names:** each library has a setting for how names are shown (*First Last* or *Last, First*), now also for manga and comics. In managed libraries it decides how author folders and file names are written too.
- **Requests** are more careful: a release with another volume number, or with none, is no longer grabbed automatically, and single volumes go before packs and collected editions. If nothing fits yet, the release list says so and you can still pick one by hand.
- **Page counts** come from the files and can no longer be edited. Books already in the library get theirs in the background.
- **Thalia** is no longer a metadata provider, because the shop refuses requests from servers. Metadata already taken over stays.
- **Reverse proxy:** if yours answers `/.well-known/` itself, pass `/.well-known/assetlinks.json` on to Tsundoku for the Android app. See [Android app](android-app.md).

### New

- **Bookmarks and notes** in books, comics and PDFs, private to each user, synced between devices and usable offline. See [Reading](../user/reading.md#bookmarks-and-notes).
- **Add a whole series** from the request search and choose the volumes you want. See [Requests](../user/requests.md#add-a-whole-series).
- **Gaps**, a view of all missing volumes of all series, for librarians and admins. See [Requests](../user/requests.md#all-missing-volumes-at-once).
- **Home page** with six new sections, among them Up next, Coming soon and Your reading year. **Customise** chooses which ones you see.
- **Android app**, with a separate one for old devices (Android 5 to 7). See [Android app](../user/android-app.md). Known problem: passkeys can still fail in app version 2.0.0; sign in with your password there until an app update fixes it.
- **Read or unread in one tap** on the shelf, for books and whole series, with undo. See [Library](../user/library.md#marking-as-read).
- **Full screen** in the reader, and a progress bar below scrolled books.
- **Better word hints:** each meaning of a word has its own level and short explanation. See [Dictionary](../user/dictionary.md).
- Librarians can **check one series for new volumes** and **delete a second cover** from inside the reader.

### Improved and fixed

- Creating users, changing roles, resetting passwords and creating app passwords works again. In 0.2.0 the web app did not ask for your current password, so all of them failed.
- The reader no longer stays empty after a server update.
- The Scroll view of books is dark in dark mode and continues into the next chapter.
- Word hints are fast again.
- Requested volumes land in the series they were requested from.
- Identifying books rates hits by the wrong author much lower, and says which provider did not answer and why.
- The complete list is in the [changelog](../../CHANGELOG.md).

## 0.2.0 (December 2026)

A security release with new tools for keeping series and authors tidy.

### Before you update

- **Take a backup** of the data folder. The update runs database migrations, and an older version cannot read the migrated database. Rolling back to 0.1.0 needs that backup.
- **The container no longer runs as root.** It sets the owner of `/data` and then runs Tsundoku as `PUID`:`PGID` (default `1000`:`1000`). On the first start `/data` is handed over to that user once; on a large data folder this can take a moment. Your library and download folders are not changed: set `PUID` and `PGID` to the owner of your library folders (`id -u`, `id -g`), so that Tsundoku can still write to **managed** libraries. See [Running as a non-root user](installation.md#running-as-a-non-root-user).
- **Hand your managed libraries over to that user.** Version 0.1.0 ran as root, so the folders and files it created in managed libraries (conversions, renames, `series.nfo`, `author.nfo`, portraits) belong to root, and some can only be read by root. Change their owner once, for example on the host:

  ```sh
  sudo chown -R 1000:1000 /path/to/library
  ```

  or, without access to the host's shell, with a throwaway container:

  ```sh
  docker run --rm -v /path/to/library:/library alpine chown -R 1000:1000 /library
  ```

  Use your `PUID`:`PGID` instead of `1000:1000`. Read-only libraries that Tsundoku never wrote to need nothing.
- If you copy the new hardening from the example compose file (`no-new-privileges`, `cap_drop: ALL`), also copy the five `cap_add` entries. Without them the start-up step cannot take over `/data`.

### What may behave differently

- **Download clients:** redirects to another address are no longer followed. If your client redirects from `http://` to `https://`, enter the `https://` address. When you move a saved client to another server, enter its password or API key again.
- **Imports:** without a path mapping, a download folder that is (or contains) the data folder or a library folder is refused. `/data/downloads` is fine. If a request fails with a hint about the path mapping, set one up in [Requests and downloads](requests.md).
- **Single sign-on:** sessions started through your provider end after 24 hours (`TSUNDOKU_OIDC_SESSION_HOURS`).
- **Your password as confirmation:** creating users, changing roles, resetting someone's password or second factor and creating app passwords ask for your current password. An admin's password reset revokes that person's app passwords; when you change your own password, a box (ticked by default) does the same. Kobo and OPDS devices then need a new app password.
- **Librarians** who only see some libraries can no longer edit or merge an author who also appears in other libraries.
- **Very large files** are refused: images over 100 megapixels and PDFs over 10,000 pages. Comic archives that unpack to more than 10,000 pages or 8 GiB are not converted.
- **Kobo:** older versions wrote the Kobo sync token into the server log. If you keep or share old logs, revoke the Kobo app password and create a new one.

### New

- **Edit volumes** of a series by hand: volume count, titles, authors and release dates, add or hide volumes. Your values win over the providers and survive every refresh. See [Library](../user/library.md#a-series).
- **Take metadata field by field:** compare current and new values and tick what you want, or search all providers for a single field.
- **Edit and merge authors:** fix a name and merge different spellings of the same person. The authors view points out likely duplicates.
- The **library overview** has the Shelf / Authors switch too.
- Tidier **release picker** with clear download errors.

### Improved and fixed

- The metadata review queue shows each series or book once.
- Fewer wrong matches from other series; Wikipedia volume lists in the language of the series; requests for a missing volume use that volume's author.
- Volume titles on the shelf are shown in full when shortening would leave only a bracket.
- Dictionary look-ups no longer hang.
- Writing metadata into some EPUB and CBZ files failed; those jobs run again after the update.
- A deleted book's cover no longer shows up on a new book.
- A request cancelled during its import no longer lands in the library.
- Many security fixes, listed in the [changelog](../../CHANGELOG.md).

## 0.1.0 (December 2026)

The first public release. See the [changelog](../../CHANGELOG.md) for everything it includes.
