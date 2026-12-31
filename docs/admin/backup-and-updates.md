# Backup and updates

## What to back up

| What | Why |
|---|---|
| **The whole data folder** (`./data`, `/data` in the container) | It holds the database, `secret.key`, covers, avatars, dictionaries, originals and trash. |
| **`secret.key`** (inside the data folder) | It encrypts stored secrets: provider and download client credentials, passkey and TOTP secrets. A database without its `secret.key` cannot be fully restored: you would have to enter keys and passwords again, and passkeys and authenticator apps stop working. Keep the key together with the database in every backup. |
| **Your library folders** | The files themselves. Back them up like any other media. Metadata is also stored next to them ([NFO files](../nfo.md), and inside the files of managed libraries with write-back). |

You can leave out `cache/` in the data folder: it holds rebuildable caches (Kobo files, comic pages and spoken audio). `narrations/` holds the audio of [narrated books](read-aloud.md#narrating-whole-books): it can be large and can be made again, but that takes hours. `originals/` and `trash/` are copies of files you may want to keep, see [Keeping the originals](conversion.md#keeping-the-originals).

## Take a consistent backup

The database runs in SQLite's WAL mode: recent changes are in `tsundoku.db-wal` next to `tsundoku.db`. Copying only `tsundoku.db` while the server runs can miss them or capture an inconsistent state. Use one of these:

**Stop the container, then copy the folder.** Simple and safe:

```sh
docker compose stop tsundoku
tar czf tsundoku-data-$(date +%F).tar.gz data/
docker compose start tsundoku
```

**Or take a snapshot of the file system** (LVM, ZFS, Btrfs) that includes the whole data folder.

**Or back up the live database with SQLite's own tool**, if `sqlite3` is installed on the host (it is not in the image):

```sh
sqlite3 data/tsundoku.db ".backup 'backup/tsundoku.db'"
cp data/secret.key backup/
```

and copy the other folders (`covers/`, `avatars/`, ...) as usual. This is standard SQLite practice, not a Tsundoku feature.

Test a restore once: start a second container with the restored folder on another port and sign in.

## Restore

1. Stop the container and put the folder back (database files and `secret.key` from the same backup).
2. Start it again. If you restore a plain `.backup` copy, delete a leftover `tsundoku.db-wal` and `tsundoku.db-shm` first.
3. Run a scan if your library files changed since the backup.

## Update the container

```sh
docker compose pull
docker compose up -d
```

Database migrations run automatically at start. Read the [release notes](release-notes.md) before you update; the complete list is in [CHANGELOG.md](../../CHANGELOG.md). Tags: `latest` follows the newest release, `x.y.z` pins one, `edge` is the development branch ([Installation](installation.md#image-tags)). If you prefer to update on your own schedule, pin a version tag in the compose file.

Take a backup before you update. Your data folder is read by the new version and migrated forward as soon as it starts.

## Roll back

Migrations only go forward: there are no down migrations, so an older version cannot be guaranteed to read a database that a newer version has already migrated. To roll back:

1. Stop the container.
2. Restore the data folder from the backup you took before the update.
3. Set the older version tag in the compose file (for example `ghcr.io/tsundoku-shelf/tsundoku:0.1.0`) and run `docker compose up -d`.

Without a backup, rolling back is a gamble; this is the reason to take one.

## Check that it is running

The image has a health check, so `docker ps` shows `healthy`. You can also run it by hand:

```sh
docker exec tsundoku tsundoku healthcheck && echo ok
docker exec tsundoku tsundoku version
```
