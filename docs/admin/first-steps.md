# First steps

You installed Tsundoku and read the setup token from the log ([Installation](installation.md#first-start)). Now you create the admin account and add your first library.

## Create the admin account

1. Open Tsundoku in the browser. A **Welcome to Tsundoku** page asks for the **Setup token** (step 1 of 2).
2. Paste the token from `docker logs tsundoku` and choose **Next**. Dashes, spaces and capitalisation do not matter.
3. Choose a **Username**, optionally a **Display name**, and a password (step 2 of 2: **Your admin account**).
4. Choose **Create admin account**. You are signed in right away.

The token proves that you run the server. It stops working once the account exists. Passwords need at least 12 characters, must not contain "tsundoku" or equal the username, and need some variety (at least four different characters). A passphrase of a few words is fine.

> **Note:** Single sign-on cannot create the first account. Setting up the admin always needs the token.

## Add a library

A library is one or more folders with one kind of content. Open **Account menu › Administration › Libraries** (German: **Kontomenü › Verwaltung › Bibliotheken**) and choose **Create your first library** (later: **Create library**).

| Setting | What to choose |
|---|---|
| **Name** | Anything, for example "Manga". |
| **Content** | **Books** (novels and non-fiction as EPUB, PDF, MOBI or AZW3), **Manga** (Japanese comics in volumes, as CBZ, CBR, CB7, PDF or EPUB) or **Comics** (Western comics and issues, as CBZ, CBR, CB7 or PDF). It decides how folders are read, which metadata providers are used and how the reader starts. It cannot be changed afterwards. |
| **Folders** | One or more folders from the server's file system, picked with **Choose folder** (for example `/library/books`). Several folders appear as one library. The folders of two libraries must not be nested. |
| **Files** | The mode, see below. |

### Mode: Read only or Managed

| Mode | What Tsundoku does |
|---|---|
| **Read only** (*Nur lesen*) | Changes no files. Metadata stays in the database. This is the default and the safe way to start. |
| **Managed** (*Verwalten*) | Renames, sorts, converts and writes metadata into the files (OPF in EPUBs, `ComicInfo.xml` in comic archives, plus `series.nfo` and `author.nfo`). Imported downloads need a managed library. |

For a managed library you also choose the **Library format** (EPUB, KEPUB for Kobo, CBZ, or **Keep original**), the naming scheme and whether metadata is written to the files. Nothing changes on its own: files are only converted and renamed when they are new, or when you run **Organise** and approve its preview. All of this is explained in [Conversion and naming](conversion.md). You can switch a library from read only to managed later.

Choose **Create and scan**. Changes you make to a library later apply from the next scan.

### How folders become series

The folder layout decides which series a file belongs to; the file's own metadata fills in the details. These layouts are recognised:

| Content | Layout |
|---|---|
| Books | `Author/Series/01 - Title.epub` or `Author/Title (Year).epub` (loose files work too) |
| Manga | `Series/Series v01.cbz`; the number comes from `v01`, `Vol. 1`, `Band 1` or a trailing number |
| Comics | `Publisher/Series (Year)/Series #001 (Year).cbz` |

`ComicInfo.xml` takes precedence over the file name. Hidden folders (starting with a dot) and folders such as `@eaDir`, `#recycle` and `$RECYCLE.BIN` are ignored. Details: [scanning reference](../scanning.md).

## What happens on the first scan

Tsundoku starts reading as soon as you create the library. The library card shows the progress ("Looking for files...", "N of M files read", "Looking up metadata...").

- Only new and changed files are opened later, so rescans are cheap.
- Moved or renamed files keep their reading progress.
- Unreadable files (corrupt or DRM-protected) are listed anyway, with an error.
- **Safety net:** if a library folder is missing, or empty while the database still has books for it (an unmounted drive), the scan stops without changing anything.
- The first scan does not queue conversions: the collection that was there counts as existing. Conversions only happen for books added later, or when you run **Organise**.
- Metadata is looked up in the background if you have switched on providers, see [Metadata](metadata.md). Some providers that need no key are on from the start (for example Open Library and the Deutsche Nationalbibliothek).

## Scanning later

- Libraries are rescanned at startup and then every hour. Change that with `TSUNDOKU_SCAN_INTERVAL` ([Configuration](configuration.md)); it is one interval for all libraries.
- **Scan** on the library card scans right now. **Rescan** (under **Rescan everything**) also rereads unchanged files, for example after an update.
- Removing a library deletes its reading progress, bookmarks and edited metadata from Tsundoku, but never the files.

## Next

- [Add people](users.md) and decide who sees which library.
- [Switch on metadata providers](metadata.md).
- [Put HTTPS in front](reverse-proxy.md) before you share the address.
