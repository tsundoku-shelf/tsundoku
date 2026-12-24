# Authentication and permissions

## First start

While no account exists, Tsundoku prints a one-time **setup token** to its log:

```
level=WARN msg="no accounts yet: open Tsundoku in the browser and create the admin account with this setup token" token=C7QZM-KFR7H-4IFJZ-VTIYT
```

Open Tsundoku in the browser and enter the token together with the admin's username and password
(`docker logs tsundoku` shows the log). The token makes sure that only whoever runs the server can
claim the admin account, even if the server is reachable before setup is done. A new token is
generated on every start until setup is complete.

## Two-step sign-in

Under *Account → Sign-in and security*, everyone can add:

- **Passkeys** (WebAuthn): sign in with fingerprint, face, device PIN or a security key. A passkey
  works on its own (the login page offers it in the username field and as a button), or as the
  second step after a password. Passkeys are bound to the server's host name and cannot be phished.
- **An authenticator app** (TOTP, RFC 6238: SHA-1, 6 digits, 30 s), set up by scanning a QR code.
- **Recovery codes**: 10 single-use codes, created with the first second factor and shown once.

Once a user has a passkey or an authenticator app, a password alone no longer signs them in: after
the password, Tsundoku asks for a code, a passkey or a recovery code. Adding or removing a factor
and creating new recovery codes need the current password, so a borrowed unlocked device or a
stolen session cannot change them.

Passkeys need a secure context: **HTTPS**, or `http://localhost`. Set `TSUNDOKU_PUBLIC_URL`
(e.g. `https://books.example.com`) so passkeys are always bound to that address; otherwise the host
of each request is used. Passkeys created under one host name do not work under another.

The [Android app](admin/android-app.md) runs ceremonies in its own web view, where the origin in the client
data is the app, not the web page: `android:apk-key-hash:` followed by the unpadded base64url SHA-256 digest of
the signing certificate. Besides the web origin, the server accepts exactly the origins of the certificates it
lists in `/.well-known/assetlinks.json` (the official app and `TSUNDOKU_ANDROID_CERT_FINGERPRINTS`).

### Lost second factor

An admin can reset a user's second factors (*Users → Edit → Reset two-step sign-in*), or on the
server:

```sh
docker exec tsundoku tsundoku reset-mfa <username>
```

## Single sign-on (OpenID Connect)

Tsundoku can sign users in through an OpenID Connect provider such as Authelia, Authentik,
Keycloak, Pocket ID, Zitadel or Kanidm. The login page then shows a "Sign in with …" button.

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_OIDC_ISSUER` | | issuer URL; setting it turns SSO on |
| `TSUNDOKU_OIDC_CLIENT_ID` | | client ID registered at the provider |
| `TSUNDOKU_OIDC_CLIENT_SECRET` | | client secret (leave empty for a public client; PKCE is always used) |
| `TSUNDOKU_OIDC_NAME` | `SSO` | name on the button, e.g. `Authelia` |
| `TSUNDOKU_OIDC_SCOPES` | `openid profile email groups` | requested scopes |
| `TSUNDOKU_OIDC_AUTO_REGISTER` | `true` | create a Tsundoku account on a user's first sign-in |
| `TSUNDOKU_OIDC_GROUPS_CLAIM` | `groups` | claim with the user's groups (ID token or userinfo) |
| `TSUNDOKU_OIDC_ADMIN_GROUP` | | members become admins |
| `TSUNDOKU_OIDC_LIBRARIAN_GROUP` | | members become librarians |
| `TSUNDOKU_OIDC_PASSWORD_LOGIN` | `true` | `false` hides and refuses password sign-in (SSO and passkeys only) |
| `TSUNDOKU_OIDC_SESSION_HOURS` | `24` | maximum lifetime in hours (positive whole number) of sessions created through SSO |

Register Tsundoku at the provider as a confidential client using the authorization code flow, with
the redirect URI `https://<your Tsundoku>/api/v1/auth/oidc/callback` and PKCE (S256). Set
`TSUNDOKU_PUBLIC_URL` so the redirect URI does not depend on the request's host.

How accounts are matched:

- A provider account is identified by issuer and `sub`. E-mail addresses and usernames are never
  used to match, so nobody can take over an account by choosing a matching name or address at
  the provider.
- New users get an account without password (their username comes from `preferred_username`,
  with a suffix if it is taken) and, unless groups say otherwise, the reader role. Admins still
  assign libraries. With `TSUNDOKU_OIDC_AUTO_REGISTER=false`, an admin creates the account and the
  user links it under *Account* after signing in.
- Existing users link a provider account under *Account* (current password needed).
- If an admin or librarian group is set, the role follows the groups on every sign-in (the last
  admin is never demoted). Without groups, roles are managed in Tsundoku.
- Sign-ins through SSO skip Tsundoku's own second factor (TOTP, passkey) on purpose; the provider
  is responsible for MFA. Configure it there.
- Sessions created through SSO last at most `TSUNDOKU_OIDC_SESSION_HOURS` (default 24 hours) in
  total, regardless of "Stay signed in" and of use. Then the user has to sign in at the provider
  again, which re-checks whether the account is still enabled and, with groups configured, the
  role. The same cap applies when an account without a password that is linked to SSO signs in
  with a passkey, so a passkey cannot outlive revocation at the provider. Accounts that also have
  a local password keep the normal session lifetime when signing in with it.
- Revocation at the provider (disabled, removed, demoted) therefore takes effect at the latest
  after this period; to cut off access immediately, also disable the user in Tsundoku (that ends
  their sessions). Passkeys created in Tsundoku and app passwords (OPDS, Kobo) are not controlled
  by the provider. A disabled Tsundoku account cannot use app passwords; otherwise revoke them
  under *Account* or as an admin.
- Accounts without a password confirm sensitive changes with a recent sign-in (10 minutes) instead
  of the password, and can set a password under *Account*.
- Single sign-on cannot create the first account; that still needs the setup token.

Technically: authorization code flow with PKCE, `state` bound to an HttpOnly cookie of the
browser that started the sign-in (10 minutes), `nonce` checked in the ID token, ID token signature,
issuer, audience and expiry verified against the provider's published keys. Groups and profile
claims missing from the ID token are read from the userinfo endpoint.

If password sign-in is turned off and the provider is down, set
`TSUNDOKU_OIDC_PASSWORD_LOGIN=true` for the time being.

### Authelia

```yaml
identity_providers:
  oidc:
    clients:
      - client_id: tsundoku
        client_name: Tsundoku
        client_secret: '$pbkdf2-sha512$...'   # hash of TSUNDOKU_OIDC_CLIENT_SECRET
        authorization_policy: two_factor
        require_pkce: true
        pkce_challenge_method: S256
        redirect_uris: [https://books.example.com/api/v1/auth/oidc/callback]
        scopes: [openid, profile, email, groups]
        token_endpoint_auth_method: client_secret_basic
```

`TSUNDOKU_OIDC_ISSUER=https://auth.example.com`, `TSUNDOKU_OIDC_NAME=Authelia`.

### Authentik

Create an *OAuth2/OpenID Provider* (confidential, redirect URI as above, signing key set) and an
application with the slug `tsundoku`. Add the scope mapping for groups if you use group roles.
`TSUNDOKU_OIDC_ISSUER=https://authentik.example.com/application/o/tsundoku`.

### Keycloak

Create an OpenID Connect client `tsundoku` with *Client authentication* on, *Standard flow* only,
the redirect URI as above, and *PKCE method* S256 under advanced settings. For group roles, add a
*Group Membership* mapper with the token claim name `groups` and *Full group path* off.
`TSUNDOKU_OIDC_ISSUER=https://keycloak.example.com/realms/<realm>`.

## App passwords

E-readers and reading apps cannot do passkeys, TOTP or single sign-on. For them, each user creates
a separate secret per device (an app password) in their account settings.

- Two kinds: `opds` for OPDS readers and `kobo` for Kobo devices. A Kobo app password can be
  limited to some of the libraries you may see.
- The secret is shown once, when you create it. Only a hash is stored, so a lost secret cannot be
  recovered: revoke it and create a new one. The list shows the name, the last four characters,
  and when and from where it was last used.
- Revoking one stops only that device. App passwords have the same rights as their owner (library
  access, age limit) and stop working when the account is disabled or deleted.
- OPDS readers sign in with HTTP Basic auth: your username and the app password, never your
  account password. The secret looks like `abcd-efgh-...` and may be typed in any case, with or
  without the dashes. Kobo devices carry the secret in their device URL.
- App passwords are long random secrets, so the secret is checked first: a valid one always
  works, even while somebody else is failing from the same username. Only failed attempts are
  throttled, per username and client address for OPDS and per client address for Kobo (5 failures,
  then 30 s waiting time doubling up to 15 min, plus the per-address budget below). A successful
  request clears the failures.
- At most 50 app passwords per user.
- Creating one needs your current password (accounts without a password: a sign-in within the last 10 minutes).
- Changing the password under *Account* revokes all app passwords by default; untick the box (`revoke_app_passwords: false`) to keep them. An admin resetting someone's password always revokes them.

## Confirming sensitive actions

Actions that a stolen session could abuse need the acting user's own current password in the
`current_password` field of the JSON body (also for `DELETE`): creating a user, changing a user's
role, resetting another user's password, removing a user's second factors, and creating an app
password. A wrong password answers `403` with code `wrong_password`; attempts are throttled like
sign-in (`429`). Accounts without a password (created through SSO) pass with a session signed in
within the last 10 minutes; older sessions get `403` with code `reauth_required` and must sign in
again.

## Lost admin password

```sh
docker exec tsundoku tsundoku reset-password <username>
```

prints a new random password and signs the user out everywhere.

## Roles

| Role | Can |
|---|---|
| Admin | everything, including users, settings and libraries; sees all libraries and content |
| Librarian | edit metadata, approve requests, start scans and conversions in their libraries |
| Reader | read and file requests in their libraries |

Per user, admins choose the **visible libraries**, an optional **age limit**, whether content
without an age rating is shown under that limit (hidden by default), and whether the user's
requests need approval. Content a user may not see answers `404`, as if it did not exist; server
paths are only shown to librarians (file paths) and admins (library folders).

### Age ratings

`age_rating` comes from ComicInfo.xml, OPF metadata or `series.nfo` and is free text. Tsundoku
reads the minimum age from it: a number anywhere after leading letters (`16`, `16+`, `FSK 16`,
`PEGI 12`, `MA15+`, `Mature 17+`, `Adults Only 18+`), or a known word (`Everyone`/`G` = 0,
`PG` = 8, `Teen` = 13, `M`/`Mature` = 17, `Adult`/`R`/`X` = 18). A series without a rating of its
own takes the highest rating of its volumes; a volume without one takes its series' rating.

## How it works

| Topic | Implementation |
|---|---|
| Passwords | Argon2id (64 MiB, 3 passes, 4 lanes, RFC 9106), PHC string format. Older parameters are upgraded at the next login. At least 12 characters, no composition rules (NIST SP 800-63B), must not equal the username. |
| Sessions | Server-side. The cookie holds 256 random bits; the database only stores their SHA-256. Sessions end after 30 days without use (12 hours without "stay signed in") and after 180 days at most. Users see and end their sessions under *Account*. |
| Cookie | `HttpOnly`, `SameSite=Lax`, `Path=/`. Over HTTPS: `Secure` and the `__Host-` prefix. |
| CSRF | State-changing requests from other sites are rejected based on `Sec-Fetch-Site` / `Origin` (Go's `http.CrossOriginProtection`), on top of `SameSite` cookies. |
| Brute force | Per username and client address: 5 failures, then 30 s waiting time doubling up to 15 min (the account is never locked for good), so someone at another address cannot lock a user out. Per username over all addresses: 20 failures, then the same backoff, against guessing from many addresses; addresses where the user signed in successfully within the last 30 days (the last 8 are remembered) are exempt. Failures are only cleared by a complete sign-in, after the second factor. Per client address: bursts of 10, then 1 attempt per 6 s. IPv6 addresses count by their /64 prefix; usernames are cut at 128 bytes for this; the in-memory tables are capped at 50,000 entries each. Unknown usernames are throttled and hashed like real ones, so neither timing nor throttling reveals which accounts exist. |
| Session changes | A new session on every login. Changing or resetting a password, and disabling a user, ends the user's other sessions. |
| Headers | Content-Security-Policy, `X-Frame-Options: DENY`, `nosniff`, `Referrer-Policy`, COOP/CORP, HSTS over HTTPS. API responses are `no-store`. |
| Errors | Internal errors are logged, clients only get "internal server error". |
| Second factor | After a correct password, the pending login lives on the server for 5 minutes (HttpOnly, SameSite=Strict cookie with its id); 5 wrong codes end it. Wrong codes count towards the username's backoff. TOTP codes are accepted ±1 step and only once (the last used step is stored). |
| Passkeys | go-webauthn. Discoverable credentials (resident keys); user verification required for passwordless sign-in, preferred as second factor. Credential records are updated after each use (sign counter, backup state); a counter going backwards is rejected. Random 64-byte user handle, not the user id. |
| Secrets at rest | Passkey records and TOTP secrets are encrypted with AES-256-GCM using `secret.key` in the data folder (created on first start, mode 0600). A database copy alone reveals neither. Keep `secret.key` in your backups together with the database. Recovery codes (80 bits each) are stored as SHA-256. |

## Behind a reverse proxy

Set `TSUNDOKU_TRUSTED_PROXIES` to the proxy's address or network, e.g.
`TSUNDOKU_TRUSTED_PROXIES=172.16.0.0/12` for a proxy in a Docker network. Only then does Tsundoku
believe the `X-Forwarded-For` header, which login throttling and the session list rely on.
Otherwise anyone could pick their own address per request. The proxy should pass
`X-Forwarded-Proto: https` so cookies get the `Secure` flag.

## API

| Endpoint | Who |
|---|---|
| `GET /api/v1/health` | anyone |
| `GET /api/v1/auth/status` | anyone: `setup_required`, the signed-in `user` or `null` |
| `POST /api/v1/auth/setup` `{token, username, password, display_name}` | anyone, once |
| `POST /api/v1/auth/login` `{username, password, remember}` | anyone |
| `POST /api/v1/auth/logout` | anyone |
| `GET/PATCH /api/v1/auth/me`, `POST /api/v1/auth/password` `{current_password, new_password, revoke_app_passwords?}` | signed in |
| `GET/DELETE /api/v1/auth/sessions`, `DELETE /api/v1/auth/sessions/{id}` | signed in (own sessions) |
| `GET/POST /api/v1/auth/app-passwords` `{kind, name, libraries?, current_password}`, `DELETE /api/v1/auth/app-passwords/{id}` | signed in (own app passwords; the secret is only in the `POST` answer) |
| `POST /api/v1/auth/login/mfa` `{method: totp\|recovery, code}`, `POST /api/v1/auth/login/mfa/passkey/{begin,finish}` | after a correct password |
| `POST /api/v1/auth/passkey/{begin,finish}` | anyone: sign-in with a passkey alone |
| `GET /api/v1/auth/mfa`, `GET /api/v1/auth/passkeys`, `PATCH /api/v1/auth/passkeys/{id}` | signed in |
| `POST /api/v1/auth/passkeys/{begin,finish}`, `DELETE /api/v1/auth/passkeys/{id}`, `POST/DELETE /api/v1/auth/totp`, `POST /api/v1/auth/totp/confirm`, `POST /api/v1/auth/recovery-codes` | signed in, with `current_password` where it changes sign-in methods |
| `DELETE /api/v1/users/{id}/mfa` | admin |
| `GET /api/v1/auth/oidc/login`, `GET /api/v1/auth/oidc/callback` | anyone, with SSO configured |
| `POST /api/v1/auth/oidc/link`, `GET /api/v1/auth/identities`, `DELETE /api/v1/auth/identities/{id}` | signed in |
| `GET /api/v1/libraries…`, `/series/…`, `/books/…` | signed in, filtered by library access and age limit |
| `POST /api/v1/libraries/{id}/scan` | librarian |
| `POST /api/v1/libraries`, `DELETE /api/v1/libraries/{id}` | admin |
| `GET/POST /api/v1/users`, `GET/PUT/DELETE /api/v1/users/{id}`, `POST /api/v1/users/{id}/password`, `DELETE /api/v1/users/{id}/mfa` | admin (user create, role change, password reset and MFA reset need the admin's `current_password`) |
