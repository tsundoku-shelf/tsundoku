# Installation

This page gets Tsundoku running with Docker. Plan on a few minutes.

## Docker Compose

Create a `docker-compose.yml`:

```yaml
services:
  tsundoku:
    image: ghcr.io/tsundoku-shelf/tsundoku:latest
    container_name: tsundoku
    ports:
      - "8080:8080"
    volumes:
      - ./data:/data                  # database, secret.key, covers, cache (back up together)
      - /path/to/library:/library     # your books, manga and comics
      - /path/to/downloads:/downloads # where your download client puts finished files
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL
    cap_add:           # only what the start-up step needs, see "Running as a non-root user"
      - CHOWN
      - DAC_OVERRIDE
      - FOWNER
      - SETUID
      - SETGID
    # environment:
    #   # Run as the owner of your library folders (find it with: id -u && id -g).
    #   PUID: 1000
    #   PGID: 1000
    #   # The address you open Tsundoku at; passkeys are bound to it (needs HTTPS).
    #   TSUNDOKU_PUBLIC_URL: https://books.example.com
    #   # Behind a reverse proxy: its address or network.
    #   TSUNDOKU_TRUSTED_PROXIES: 172.16.0.0/12
    restart: unless-stopped
```

Adjust the two paths, then start it:

```sh
docker compose up -d
docker logs tsundoku        # shows the setup token
```

## Running as a non-root user

The container starts as root only for a moment: it sets the owner of `/data`, then drops to an unprivileged user and runs Tsundoku as that user. Calibre, MuPDF and the archive tools, which read untrusted files, therefore never run as root. They also get a minimal environment (none of your `TSUNDOKU_*` settings or secrets) and limits for file size, CPU time and, for the light tools, memory.

- `PUID` / `PGID` (default `1000` / `1000`) choose the user and group. Set them to the owner of your library folders, because Tsundoku writes to **managed** libraries. Find your ids with `id -u` and `id -g`.
- **Upgrading:** if the owner of `/data` differs from `PUID:PGID`, it is changed once on the first start (recursively). Library and download folders are never changed by Tsundoku, so check that the user can write to managed libraries. Files that an earlier version (running as root) created there belong to root: change their owner once, see the [release notes](release-notes.md#020-december-2026).
- Alternatively use Docker's `user: "1000:1000"`. Then the container does not start as root, `PUID`/`PGID` are ignored and you must make `/data` writable for that user yourself; `cap_add` is not needed.
- `no-new-privileges` and `cap_drop: ALL` stop the process from gaining more rights. The five capabilities are needed only for the start-up step: `CHOWN`, `DAC_OVERRIDE` and `FOWNER` to take over `/data`, `SETUID` and `SETGID` to switch the user.

## Plain `docker run`

```sh
docker run -d --name tsundoku -p 8080:8080 \
  -v "$PWD/data":/data \
  -v /path/to/library:/library \
  -v /path/to/downloads:/downloads \
  --restart unless-stopped \
  ghcr.io/tsundoku-shelf/tsundoku:latest
```

## Volumes

| Mount | Needed | What it is |
|---|---|---|
| `/data` | yes | Everything Tsundoku owns, see below. |
| `/library` | yes | Your books, manga and comics. You can mount several folders and pick them when you add libraries. Libraries in mode *Managed* are renamed, converted and written to, so the mount must be writable for them. A library in mode *Read only* never changes a file. |
| `/downloads` | only for [requests](requests.md) | The folder your download client writes finished downloads to. |

The paths inside the container (`/library`, `/downloads`) are only suggestions from the example. In the web app you browse the container's file system when you choose a library folder, so any mounted path works.

### What lives in `/data`

`TSUNDOKU_DATA_DIR` is `/data` in the image.

| Path | Content |
|---|---|
| `tsundoku.db` (and `tsundoku.db-wal`, `tsundoku.db-shm` while running) | The SQLite database: libraries, users, progress, metadata. |
| `secret.key` | 32-byte key (mode 0600), created on first start. It encrypts stored secrets: provider and download client credentials, passkey and TOTP secrets. |
| `covers/` | Cover, series and author pictures, including uploaded and original-resolution covers. |
| `avatars/` | Profile pictures. |
| `dictionaries/` | Offline dictionaries installed for the reader. |
| `originals/` | Originals of converted files, kept as long as the library says. |
| `trash/` | Files deleted from *Managed* libraries. |
| `cache/` | Rebuildable caches: `kepub/` (Kobo files), `pages/` (comic pages) and `speech/` ([read aloud](read-aloud.md)), each limited to 2 GB. |
| `narrations/` | The audio of [narrated books](read-aloud.md#narrating-whole-books), one MP3 per book, about 36 MB per hour. Not limited; deleted on the page of the book. |

Keep `tsundoku.db` and `secret.key` together, see [Backup and updates](backup-and-updates.md).

## Image tags

| Tag | Contents |
|---|---|
| `latest` | the newest release |
| `x.y.z` (for example `0.1.0`) | that exact release, pinned |
| `edge` | the current `main` branch, may contain unfinished work |

Images are published for `linux/amd64` and `linux/arm64`; Docker picks the right one. Pin a version tag if you prefer to update on your own schedule.

## First start

1. Open the log: `docker logs tsundoku`.
2. While no account exists, Tsundoku prints a one-time **setup token** as a warning:

   ```
   level=WARN msg="no accounts yet: open Tsundoku in the browser and create the admin account with this setup token" token=C7QZM-KFR7H-4IFJZ-VTIYT
   ```

3. Open <http://localhost:8080> (or your server's address) and continue with [First steps](first-steps.md).

A new token is generated on every start until the admin exists. If you lost it, restart the container and read the log again.

Next, put Tsundoku behind a reverse proxy if it is reachable from outside your home network: [Reverse proxy and HTTPS](reverse-proxy.md).

## Building from source

You need Go 1.26 or newer and Node.js 22 or newer.

```sh
make build        # builds the web app and the Go binary into bin/tsundoku
./bin/tsundoku    # starts on http://localhost:8080
```

Without Docker the data folder defaults to `./data`. The binary does not contain Calibre or MuPDF: install them yourself if you want conversions and PDF support (without them, the affected conversions fail with a clear message).

To build the container image instead, run `docker build -t tsundoku .` in the repository, or remove `image` from the compose file and use `build: .`.
