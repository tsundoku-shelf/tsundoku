# Troubleshooting

## Reading the logs

Tsundoku writes its log to standard output, one event per line as `key=value` text, plus a line for every HTTP request. With Docker:

```sh
docker logs tsundoku              # everything since the container started
docker logs --tail 200 -f tsundoku   # follow the end
```

Important events are marked `level=WARN` or `level=ERROR`: the setup token, failed and throttled sign-ins, failed scans and conversions, and errors that stop the server (`tsundoku stopped`). There is no environment variable for the log level.

When you ask for help, include the version (`docker exec tsundoku tsundoku version`) and the relevant log lines.

## The server does not start

The first lines of `docker logs tsundoku` name the problem. Typical causes:

- An environment variable has a wrong value, for example `TSUNDOKU_SCAN_INTERVAL: invalid duration` or `TSUNDOKU_PUBLIC_URL: want an http(s) URL like https://books.example.com`. Fix the value, see [Configuration](configuration.md).
- `TSUNDOKU_OIDC_ISSUER` is set without `TSUNDOKU_OIDC_CLIENT_ID`.
- The data folder is not writable (see [permissions](#file-permissions)).
- The port is already in use: change the published port in the compose file.

## I lost the setup token

It is printed at every start while no account exists. Restart the container (`docker compose restart tsundoku`) and read the log again. If an admin account already exists, there is no token any more; use the commands below instead.

## I lost a password or second factor

On the server, with the person's username:

```sh
docker exec tsundoku tsundoku reset-password <username>   # prints a new random password
docker exec tsundoku tsundoku reset-mfa <username>        # removes passkeys, authenticator app, recovery codes
```

Other admins can do the same in the web app, see [Users and permissions](users.md#forgotten-password).

If you set `TSUNDOKU_OIDC_PASSWORD_LOGIN=false` and your provider is down, set it to `true` again and recreate the container.

## Passkeys do not work

- **No HTTPS.** Browsers only offer passkeys on `https://` addresses and on `http://localhost`. Fix the proxy: [Reverse proxy and HTTPS](reverse-proxy.md).
- **Address changed.** Passkeys are bound to the host name. Set `TSUNDOKU_PUBLIC_URL` to the address people actually open (without it, the `Host` header of each request is used) and keep it stable. After a host name change, old passkeys do not work; use a password with a recovery code, or an admin reset.
- **Proxy hides the scheme.** Make sure the proxy sends `X-Forwarded-Proto: https`, otherwise Tsundoku believes it is on plain HTTP.

## Sign-in is throttled, or everyone looks like one user

After wrong passwords Tsundoku makes the sign-in wait; it never locks an account for good. If it happens to everyone at once, or the list of signed-in devices only shows your proxy's address, `TSUNDOKU_TRUSTED_PROXIES` is missing or wrong. Set it to the proxy's address or network and restart.

## File permissions

Tsundoku runs as an unprivileged user inside the container (`PUID`/`PGID`, default `1000`/`1000`, see [Installation](installation.md#running-as-a-non-root-user)). Consequences:

- Files that Tsundoku creates or moves in **managed** libraries (conversions, renames, the `.tsundoku-tmp` folder) belong to `PUID:PGID`. Set both to the owner of your library folders. When it rewrites an existing file (metadata write-back) it keeps that file's permissions and owner.
- `/data` is chowned to `PUID:PGID` automatically on the first start. Library and download folders are never chowned; if "permission denied" shows up there, fix the owner on the host or change `PUID`/`PGID`. After an update from 0.1.0, files that Tsundoku wrote as root are the usual cause ([release notes](release-notes.md#020-december-2026)).
- With Docker's `user:` option the entrypoint does not run as root: make sure that user can write to `/data` and to the folders of managed libraries.
- **Read only** libraries only need read access.
- Permission errors show up in the log and, for imports, as "No permission to read ..." on the request.

## Scans do not pick up files

1. Is the folder really mounted in the container? The library's folder picker browses the container's file system; if your folder is missing there, the volume mapping is wrong.
2. Check the library card: **Last scanned** and any message such as "The last scan failed". If a library folder is missing, or empty while Tsundoku still knows books for it (an unmounted drive), the scan stops without changing anything on purpose.
3. Hidden folders (starting with `.`) and folders such as `@eaDir`, `#recycle`, `$RECYCLE.BIN` and `__MACOSX` are skipped.
4. Supported are EPUB, PDF, MOBI/AZW/AZW3, CBZ, CBR and CB7. Corrupt or DRM-protected files are listed with an error instead of a cover.
5. The folder layout decides the series, see [First steps](first-steps.md#how-folders-become-series). Odd names can put a book in an unexpected series; check the reference for [the rules](../scanning.md#from-folders-to-series).
6. Folders of two libraries must not be nested.
7. Run **Scan** on the library card, or **Rescan** to reread unchanged files. By default libraries are rescanned every hour (`TSUNDOKU_SCAN_INTERVAL`). For new volumes of one series, **⋯ > Check for new volumes** on its page is quicker.
8. In a read-only library, a book you deleted stays hidden: Tsundoku remembers the path instead of touching the file.

## A file is in the folder but cannot be opened

The volume does not appear, and **Check for new volumes** may say that a file cannot be opened. Look for `scan: skipping unreadable file` or `file is listed but cannot be read` in the log; the line names the path. On Docker Desktop the folder mount can be the cause: the folder lists the file, but opening it fails. This can go away by itself after a while, and the next scan then adds the volume. If it does not, restarting the container may help. Also check the file's [permissions](#file-permissions).

## Metadata does not arrive

- Is a provider switched on for that media type? **Account menu › Administration › Metadata**. Providers that need a key stay off until it is set.
- Google Books without a key usually hits its shared daily quota.
- Amazon and other web-page providers can be blocked by the shop for hours.
- Unclear matches wait in the **Review queue** instead of being applied.
- The **Background work** box on the Metadata page shows queued, retrying and failed jobs.

## Conversions fail

Open **Account menu › Conversions**, filter by **Failed** and open **Details**: the end of the tool's output is shown. The original is always untouched on failure. Common causes: a very large PDF that needs more than `TSUNDOKU_CONVERT_TIMEOUT` (default 10 minutes), a read-only library (conversions never run there), or a target file that already exists. After fixing the cause use **Try again**.

## Downloads and imports fail

- "The downloaded files are not at ...": the path mapping between the client and Tsundoku is wrong, see [Requests and downloads](requests.md#3-path-mapping-the-downloads-volume). Compare the path in the message with what the **client** reports and with what the Tsundoku container sees (`docker exec tsundoku ls /downloads`).
- "No permission to read ...": the download folder is not readable for Tsundoku.
- "No managed library to import into": create or choose a **Managed** library of that kind under **Downloads**, **Import into**.
- Prowlarr or the client "does not answer": use **Test connection**, check the addresses from inside the Tsundoku container and any firewall.

## Kobo or OPDS cannot connect

- Check that the address works from the device's network and that it is HTTPS if it is outside your home network.
- "400 Request Header Or Cookie Too Large" or a 502 on a Kobo: raise your proxy's header buffers ([nginx](reverse-proxy.md#nginx)).
- OPDS needs the **app password**, not the account password.
- A device sees only the libraries and age limit of its owner.

## Maintenance commands

| Command | Purpose |
|---|---|
| `tsundoku reset-password <username>` | new random password, signs the user out everywhere |
| `tsundoku reset-mfa <username>` | removes passkeys, authenticator app and recovery codes |
| `tsundoku healthcheck` | exits 0 if the server answers its health endpoint (used by Docker) |
| `tsundoku version` | prints the version |
| `tsundoku export-match-corpus [file]` | writes decided metadata matches as JSON, for developers ([details](../metadata.md#match-corpus-export-and-replay)) |

Run them with `docker exec tsundoku tsundoku <command>`.
