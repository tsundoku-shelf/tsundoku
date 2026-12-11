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
    # environment:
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
| `cache/` | Rebuildable caches: `kepub/` (Kobo files) and `pages/` (comic pages), each limited to 2 GB. |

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
