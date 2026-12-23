# Requests and downloads

With requests, people ask for a title they miss. Tsundoku searches your indexers through **Prowlarr**, hands the best release to a **download client** and imports the finished download into the right library. It is optional; without it the **Requests** page can still be opened but nothing can be searched.

You need:

1. a running **Prowlarr** with your indexers,
2. at least one **download client** (qBittorrent, Transmission, Deluge, SABnzbd or NZBGet),
3. a **managed** library of each kind you want to import into,
4. a folder that both the download client and Tsundoku can reach (the `/downloads` volume).

All settings are under **Account menu › Administration › Downloads** (German: **Kontomenü › Verwaltung › Downloads**).

## 1. Connect Prowlarr

1. In Prowlarr, copy the API key from **Settings, General, API Key**.
2. In Tsundoku, in the Prowlarr card, enter the **Address** (for example `http://prowlarr:9696` if both run in the same Docker network) and the **API key**.
3. Choose **Test connection**. You should see "Connected, version ...".
4. Under **Search categories** pick the indexer categories to search for each kind (books default to `7020`, manga and comics to `7030`). **Reload from Prowlarr** loads your Prowlarr's own category list. Empty means all categories.
5. Switch on **Use Prowlarr** and save.

Keys and passwords are stored encrypted and never shown again; leave a secret field empty to keep the stored one.

## 2. Add a download client

Choose **Add client** and fill in:

| Kind | Protocol | Address and login |
|---|---|---|
| qBittorrent | torrent | web UI address, user name and password (qBittorrent 4.1 or newer) |
| Transmission | torrent | web address (`/transmission/rpc` is added for you), optional login |
| Deluge | torrent | web UI address and its password; labels need Deluge's Label plugin |
| SABnzbd | usenet | address and API key (SABnzbd: **Config, General, API Key**) |
| NZBGet | usenet | address, user name and password of the web interface |

Other fields:

- **Category** (a **Label** for Deluge and Transmission): Tsundoku adds its downloads under this name and only looks at downloads under it.
- **Priority**: if several clients are enabled for a protocol, the lowest number is used first; if one refuses, the next is tried.
- **Use this client**: the on/off switch.
- **Remove after import**: on by default for usenet (files are moved into the library), off for torrents (the torrent keeps seeding; the library gets a hard link or a copy).

Use **Test connection** before you save. Under **Preferred protocol** (**Usenet**, **Torrent** or **Either**) choose which one wins when two releases are otherwise equal; a better format or the right language still counts more.

## 3. Path mapping: the `/downloads` volume

Tsundoku finds a finished download by the path the client reports. If the client runs in another container or on another machine, it reports its own folder names, which Tsundoku may not have.

The simplest setup is to mount the **same host folder at the same path** in both containers (for example `/downloads`); then no mapping is needed. Otherwise open **Advanced** in the client and fill in the mapping:

| Field | Example | Meaning |
|---|---|---|
| **Path in the client** | `/data/torrents` | how the client sees the folder |
| **Same folder in Tsundoku** | `/downloads` | the same folder as seen by Tsundoku |

The prefix reported by the client is replaced by the local one. Both fields must be set (or both empty), and the local path must be absolute. Windows paths such as `C:\Downloads` work on the client side.

```yaml
services:
  tsundoku:
    volumes:
      - /srv/downloads:/downloads        # Tsundoku sees /downloads
  qbittorrent:
    volumes:
      - /srv/downloads:/data/torrents    # the client sees /data/torrents
# mapping: /data/torrents -> /downloads
```

If the client reports a path Tsundoku cannot read, the request fails with "The downloaded files are not at ... Check the path mapping of the download client."

> **Note:** Prowlarr hands the client a download address that points to Prowlarr itself. The client must be able to reach Prowlarr under the address you entered in Tsundoku.

## 4. Choose where imports go

In the **Import into** card choose one library for each kind (books, manga, comics). **Automatic** works if there is exactly one managed library of that kind. Libraries in mode **Read only** are never targets: without a managed library, imports fail.

A request made from a series page is imported into the library of that series and added to that series, even if another library is chosen here. This applies to managed libraries only; for a series in a **Read only** library the chosen library is used.

The importer picks the best file (books: EPUB, AZW3, MOBI, PDF; comics: CBZ, CBR, CB7, PDF, EPUB), names it by the library's [naming scheme](conversion.md#naming-scheme), places it, scans the library, queues the metadata lookup and marks the request as available. Torrents are hard-linked (or copied if the folders are on different file systems), usenet downloads are moved. A file never replaces an existing one; if the volume is already in the library, the request ends as "already in library".

## Who may request, who approves

- Every signed-in person can search and file requests (readers, librarians and admins).
- A request from a reader starts as **waiting for approval** unless that user has **Requests need no approval** set in [Users](users.md). Requests from librarians and admins are approved at once.
- Librarians and admins see all requests on the **Requests** page (tab **Needs approval**), and can approve, deny, pick a release by hand, pause, retry or cancel. Readers see only their own and cannot see server paths.
- Search looks at the metadata providers you switched on, so enable at least one ([Metadata](metadata.md)).

## When something fails

The request shows a short reason. The common ones:

| Message | What to check |
|---|---|
| Prowlarr is not set up yet / Prowlarr does not answer | step 1, and that Prowlarr is reachable from the container |
| No download client is set up for this kind of release | a client of the right protocol (torrent or usenet) is switched on |
| The downloaded files are not at ... | path mapping, see above |
| No permission to read ... | permissions of the download folder for Tsundoku |
| No managed library to import into | step 4, and a **Managed** library of that kind exists |

Librarians can retry an import from the request after fixing the cause. Details of the whole flow, scoring and watched series: [requests reference](../requests.md).
