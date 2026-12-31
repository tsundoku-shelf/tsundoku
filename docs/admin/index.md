# Admin guide

This guide is for the person who runs a Tsundoku server: installing it, connecting it to your files, adding people and keeping it healthy. It is task oriented ("how do I...?"). For the details behind a feature it links to the technical [reference](../library.md) pages instead of repeating them. If you only want to read, see the [user guide](../user/index.md).

## What an admin does

- Install and update the container, and put it behind HTTPS.
- Add libraries (the folders with your books, manga and comics) and decide whether Tsundoku may change the files in them.
- Create accounts and decide who sees which library.
- Switch on metadata providers, and optionally conversion, requests, Kobo sync and single sign-on.
- Back the server up.

Most day-to-day settings live in the web app under **Account menu › Administration**. Settings that belong to the server itself (addresses, intervals, single sign-on) are environment variables, see [Configuration](configuration.md).

## The path through this guide

| Step | Page |
|---|---|
| 1. Get it running | [Installation](installation.md) |
| 2. Make it reachable over HTTPS | [Reverse proxy and HTTPS](reverse-proxy.md) |
| 3. Look up a setting | [Configuration](configuration.md) |
| 4. Create the admin and the first libraries | [First steps](first-steps.md) |
| 5. Add people | [Users and permissions](users.md) |
| 6. Passkeys, two-step sign-in, single sign-on | [Sign-in and security](sign-in.md) |
| 7. Covers, summaries, series | [Metadata](metadata.md) |
| 8. One format, tidy names | [Conversion and naming](conversion.md) |
| 9. Let users ask for titles | [Requests and downloads](requests.md) |
| 10. E-readers and reading apps | [Devices: Kobo and OPDS](devices.md) |
| Optional: natural voices that read books aloud | [Read aloud with server voices](read-aloud.md) |
| 11. Stay safe | [Backup and updates](backup-and-updates.md) |
| What changed in a version | [Release notes](release-notes.md) |
| When something is wrong | [Troubleshooting](troubleshooting.md) |

## Requirements

- **Docker** with Compose, on `linux/amd64` or `linux/arm64` (Raspberry Pi 4/5 and Apple silicon hosts work). Without Docker you can [build from source](installation.md#building-from-source).
- **Disk space** for the data folder (database, covers and caches) and for your library. Some caches are capped at 2 GB each (Kobo `kepub` files, comic pages and, with the [voice service](read-aloud.md), spoken audio). If you convert files, the originals are kept for a while by default, see [Conversion and naming](conversion.md#keeping-the-originals).
- **CPU and memory** matter mostly for conversions, which are the heavy part. Tsundoku runs one conversion at a time unless you raise `TSUNDOKU_CONVERT_WORKERS`.
- **A modern browser.** Passkeys and the installable app need HTTPS (`localhost` is the exception).

### What is in the image

One Go binary with the web app inside, plus these programs from the Debian base image:

| Tool | Used for |
|---|---|
| Calibre (`ebook-convert`) | converting MOBI, AZW3 and PDF books to EPUB |
| MuPDF (`mutool`) | PDF covers and page counts, rendering PDFs to CBZ |
| `tini` | the init process of the container |
| `7z` (p7zip) and `unar` | installed, but Tsundoku itself reads RAR and 7z archives in pure Go and does not call them |

The conversion to Kobo's KEPUB format ([kepubify](https://github.com/pgaskin/kepubify)) is built into the binary. A health check (`tsundoku healthcheck`) is part of the image, so `docker ps` shows whether the server answers.
