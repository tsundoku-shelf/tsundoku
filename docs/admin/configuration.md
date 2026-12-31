# Configuration

Tsundoku is configured with environment variables, read once at start. Change them in your `docker-compose.yml` (under `environment:`) and run `docker compose up -d` again. A value that cannot be understood stops the server at start with a message that names the variable, so check `docker logs tsundoku` after a change.

Everything else (libraries, users, metadata providers, download clients) is set in the web app, see [below](#settings-in-the-web-app).

## Server

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_ADDR` | `:8080` | HTTP listen address. In the image you normally keep it and change the published port instead (`"9090:8080"`). The built-in health check reads it too. |
| `TSUNDOKU_DATA_DIR` | `./data` (`/data` in the image) | Database, `secret.key`, covers and caches. See [what lives in `/data`](installation.md#what-lives-in-data). |
| `TSUNDOKU_PUBLIC_URL` | none | The address users open, for example `https://books.example.com` (must be an `http` or `https` URL with a host). Passkeys are bound to its host name; it fixes the single sign-on redirect address and the addresses handed to Kobo devices. |
| `TSUNDOKU_TRUSTED_PROXIES` | none | Comma separated addresses or networks (CIDR) of reverse proxies whose `X-Forwarded-For` is believed, for example `172.16.0.0/12`. See [Reverse proxy and HTTPS](reverse-proxy.md). |
| `TSUNDOKU_ANDROID_CERT_FINGERPRINTS` | none | Comma separated SHA-256 signing-certificate fingerprints (`AA:BB:...`, 32 bytes) of a self-built or forked [Android app](android-app.md). They are added to the official ones in `/.well-known/assetlinks.json`, and passkey sign-ins from apps signed with them are accepted. |
| `TSUNDOKU_ANDROID_PACKAGE` | none | Package name of a forked [Android app](android-app.md), for example `com.example.tsundoku`. It gets its own entry in `/.well-known/assetlinks.json` next to the official app. |

## Scanning and metadata

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_SCAN_INTERVAL` | `1h` | How often all libraries are rescanned, for example `30m` or `6h`. `0` means only at startup and on request. One setting for all libraries, not per library. |
| `TSUNDOKU_METADATA_REFRESH_INTERVAL` | `168h` (7 days) | How old fetched metadata gets before it is refreshed. Accepts `24h` and whole days like `7d`. `0` turns the periodic refresh off. See [Metadata](metadata.md). |

## Conversion

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_CONVERT_WORKERS` | `1` | Conversions that run at the same time, 1 to 32. They use a lot of CPU and memory, so raise it with care. |
| `TSUNDOKU_CONVERT_TIMEOUT` | `10m` | Longest run of one external conversion tool, for example `30m` or `1h`. Large PDFs can need more. |

See [Conversion and naming](conversion.md).

## Devices

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_KOBO_STORE_PROXY` | `true` | Pass a Kobo e-reader's store requests on to the real Kobo store. `false` or `0` means Tsundoku never contacts Kobo. See [Devices](devices.md). |

## Read aloud

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_VOICE_URL` | none (off) | Address of the optional voice service, for example `http://voice:8000`. |
| `TSUNDOKU_VOICE_KEY` | none | Token of the voice service (its `VOICE_API_KEY`). |
| `TSUNDOKU_VOICE_CACHE_MB` | `2048` | Size limit of the cached audio in MB. `0` keeps nothing. |

See [Read aloud with server voices](read-aloud.md).

## Reader dictionaries

Only needed if you host the dictionary files yourself, for example for an offline server. The languages are `DE` and `EN`.

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_DICTIONARY_URL_DE`, `TSUNDOKU_DICTIONARY_URL_EN` | kaikki.org dumps | Where the dictionary of that language is downloaded from: an `http(s)://` address or a `file://` path. |
| `TSUNDOKU_WORDFREQ_URL_DE`, `TSUNDOKU_WORDFREQ_URL_EN` | wordfreq lists on GitHub | Where the word frequency list for the reader's word hints is downloaded from while a dictionary is installed. Same formats. |
| `TSUNDOKU_HINTS_URL_DE`, `TSUNDOKU_HINTS_URL_EN` | files of `tsundoku-dictionaries` on GitHub | Where the word hint annotations (difficulty level and short explanation per meaning) are downloaded from while a dictionary is installed. `http(s)://` or `file://`, a JSONL file, gzipped or not. |

Details in the [dictionary reference](../dictionary.md).

## Single sign-on (OpenID Connect)

Setting `TSUNDOKU_OIDC_ISSUER` turns single sign-on on. Then `TSUNDOKU_OIDC_CLIENT_ID` is required, otherwise the server does not start. The setup is explained in [Sign-in and security](sign-in.md#single-sign-on-openid-connect).

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_OIDC_ISSUER` | none | Issuer URL of your provider. |
| `TSUNDOKU_OIDC_CLIENT_ID` | none | Client ID registered at the provider. Required with the issuer. |
| `TSUNDOKU_OIDC_CLIENT_SECRET` | none | Client secret. Leave empty for a public client; PKCE is always used. |
| `TSUNDOKU_OIDC_NAME` | `SSO` | Name on the sign-in button ("Sign in with ..."). |
| `TSUNDOKU_OIDC_SCOPES` | `openid profile email groups` | Requested scopes, separated by spaces or commas. |
| `TSUNDOKU_OIDC_AUTO_REGISTER` | `true` | Create an account on a person's first sign-in. `false`: an admin creates accounts first. |
| `TSUNDOKU_OIDC_GROUPS_CLAIM` | `groups` | Name of the claim that lists a person's groups. |
| `TSUNDOKU_OIDC_ADMIN_GROUP` | none | Members of this group become admins. |
| `TSUNDOKU_OIDC_LIBRARIAN_GROUP` | none | Members of this group become librarians. |
| `TSUNDOKU_OIDC_PASSWORD_LOGIN` | `true` | `false` hides and refuses password sign-in (single sign-on and passkeys only). |
| `TSUNDOKU_OIDC_SESSION_HOURS` | `24` | Maximum lifetime in hours of sessions created through single sign-on (positive whole number). Afterwards the person signs in at the provider again. |

Boolean variables accept `true`/`false` (and `1`/`0`, `t`/`f`).

## Variables you do not need to touch

| Variable | In the image | Meaning |
|---|---|---|
| `QT_QPA_PLATFORM` | `offscreen` | Tells Calibre there is no display. Tsundoku sets it for Calibre itself if it is empty. |

There is no variable for the log level, see [Troubleshooting](troubleshooting.md#reading-the-logs).

## Settings in the web app

Open them from the avatar menu (**Account menu**), as an admin under **Administration**:

| Where | What you set there |
|---|---|
| **Account menu › Administration › Users** | accounts, roles, library access, age limits, request approval ([Users](users.md)) |
| **Account menu › Administration › Libraries** | folders, content type, mode, format, naming ([First steps](first-steps.md), [Conversion](conversion.md)) |
| **Account menu › Administration › Metadata** | providers, API keys, order, review queue, write-back ([Metadata](metadata.md)) |
| **Account menu › Administration › Dictionaries** | installing the offline dictionaries |
| **Account menu › Administration › Downloads** | Prowlarr, download clients, where imports go ([Requests](requests.md)) |
| **Account menu › My account** | your own password, passkeys, authenticator app, devices and app passwords ([Sign-in](sign-in.md), [Devices](devices.md)) |
| **Account menu › Conversions** | the conversion history (librarians and admins) |
