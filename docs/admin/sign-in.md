# Sign-in and security

This page covers what you, as the admin, need to know about passkeys, two-step sign-in, single sign-on (OpenID Connect) and app passwords. The full technical description is in the [authentication reference](../authentication.md).

## Passwords

Every password (also the one you set for someone else) needs at least 12 characters, must not equal the username or contain "tsundoku", and needs at least four different characters. There are no other composition rules. After repeated wrong passwords Tsundoku makes the sign-in wait, longer with each failure (it never locks an account for good). Sessions last 30 days without use (12 hours if "Stay signed in on this device" was off).

## Passkeys and two-step sign-in

Each person sets these up for themselves under **Account menu › My account › Security** (**Sign-in and security**). You do not manage them, but you should know how they behave:

- **Passkeys** sign in with fingerprint, face, device PIN or a security key. They work alone or as the second step after a password.
- **Authenticator app** (TOTP, 6 digits) via QR code.
- **Recovery codes**: 10 single-use codes, created with the first second factor and shown once.
- Once a person has a passkey or an authenticator app, a password alone no longer signs them in. Changing these factors needs the current password.

What you must provide:

1. **HTTPS.** Passkeys only work on `https://` addresses (and `http://localhost`). See [Reverse proxy and HTTPS](reverse-proxy.md).
2. **A fixed address.** Set `TSUNDOKU_PUBLIC_URL` (for example `https://books.example.com`). Passkeys are bound to the host name: a passkey created under one host name does not work under another, and changing the host name later makes all existing passkeys useless. People who relied on a passkey then need a recovery code or an admin reset.

When someone is locked out, see [Users and permissions](users.md#lost-second-factor) for the reset.

For passkeys in the [Android app](android-app.md), `/.well-known/assetlinks.json` must also reach Tsundoku.

## Single sign-on (OpenID Connect)

Tsundoku can sign people in through an OpenID Connect provider such as Authelia, Authentik, Keycloak, Pocket ID, Zitadel or Kanidm. The login page then shows a **Sign in with ...** button next to the password form.

### Step by step with any provider

1. Set `TSUNDOKU_PUBLIC_URL` to your public address first. It fixes the redirect address Tsundoku sends to the provider.
2. At the provider, register Tsundoku as a **confidential client** with the **authorization code flow** and **PKCE (S256)**.
3. As the redirect URI enter your address followed by `/api/v1/auth/oidc/callback`, for example:

   ```
   https://books.example.com/api/v1/auth/oidc/callback
   ```

4. Allow the scopes `openid profile email groups` (the `groups` scope is only needed for group roles).
5. Note the **issuer URL**, the **client ID** and the **client secret**.
6. Add them to the compose file and recreate the container:

   ```yaml
   environment:
     TSUNDOKU_PUBLIC_URL: https://books.example.com
     TSUNDOKU_OIDC_ISSUER: https://auth.example.com
     TSUNDOKU_OIDC_CLIENT_ID: tsundoku
     TSUNDOKU_OIDC_CLIENT_SECRET: change-me
     TSUNDOKU_OIDC_NAME: Authelia        # label on the button
   ```

7. Open the login page: the button appears. The first sign-in of a person creates a reader account (unless you turned `TSUNDOKU_OIDC_AUTO_REGISTER` off). Assign their libraries under [Users](users.md).

All variables are listed in [Configuration](configuration.md#single-sign-on-openid-connect).

### How accounts are matched

- A provider account is identified by issuer and `sub`, never by e-mail address or name, so nobody can take over an account by choosing a matching name at the provider.
- **Existing users** link their provider account under **Account menu › My account** (**Linked accounts**, **Link ... account**). They need their current password for that.
- With `TSUNDOKU_OIDC_AUTO_REGISTER=false` you create the account first (see [Users](users.md)); the person then signs in normally and links the provider account.
- Roles: set `TSUNDOKU_OIDC_ADMIN_GROUP` and/or `TSUNDOKU_OIDC_LIBRARIAN_GROUP` and the role follows the provider's groups on every sign-in (the last admin is never demoted). Without them, you manage roles in Tsundoku.
- Sign-ins through the provider skip Tsundoku's own second factor on purpose; the provider is responsible for it (set up MFA there).
- Sessions created through the provider last at most `TSUNDOKU_OIDC_SESSION_HOURS` hours (default 24), whatever "Stay signed in" says. Then the person has to sign in at the provider again, which re-checks whether the account is still enabled and, with groups, the role. The same limit applies to passkey sign-ins of accounts that have no password and are linked to the provider, so a passkey cannot outlive revocation at the provider.
- Revoking someone at the provider therefore takes effect after at most that period. To cut access off at once, also disable the user in Tsundoku; that ends their sessions and blocks their app passwords. App passwords (OPDS, Kobo) and passkeys created in Tsundoku are not controlled by the provider; for a user who stays enabled, revoke them in Tsundoku.
- Accounts without a password can set one under **My account**, which is a good fallback.
- Single sign-on cannot create the **first** account; that needs the [setup token](first-steps.md).

> **Warning:** `TSUNDOKU_OIDC_PASSWORD_LOGIN=false` hides and refuses password sign-in. If the provider is down, nobody can sign in. Keep it `true` until single sign-on works, and set it back to `true` if you are locked out.

### Authelia

Register a client in Authelia's configuration (hash the secret as Authelia requires):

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

Issuer: `https://auth.example.com`.

### Authentik

Create an *OAuth2/OpenID Provider* (confidential, redirect URI as above, signing key set) and an application with the slug `tsundoku`. For group roles add the scope mapping for groups. Issuer: `https://authentik.example.com/application/o/tsundoku`.

### Keycloak

Create an OpenID Connect client `tsundoku` with *Client authentication* on, *Standard flow* only, the redirect URI as above and *PKCE method* S256 under advanced settings. For group roles add a *Group Membership* mapper with the token claim name `groups` and *Full group path* off. Issuer: `https://keycloak.example.com/realms/<realm>`.

## App passwords for OPDS and Kobo

E-readers and reading apps cannot do passkeys, two-step codes or single sign-on. Each person creates a separate password per device:

1. **Account menu › My account › Devices** (**Reader apps and e-readers**), then **Add device**.
2. Choose the type (**Reading app (OPDS)** or **Kobo e-reader**), give it a name and, for a Kobo, optionally limit the libraries.
3. **Create**, then copy the password. It is shown only once; only a hash is stored. A lost password cannot be recovered: revoke it and create a new one.

For you as admin:

- App passwords work only for OPDS or Kobo sync and never to sign in to the web app. They have the same rights as their owner (libraries, age limit).
- You cannot list or revoke other people's app passwords. Disabling or deleting the account stops them (see [Users](users.md)).
- Failed attempts are throttled like password sign-in. Each person can have at most 50.
- Always use HTTPS: OPDS sends the credentials with every request and a Kobo password is part of the address.

Server-side setup of both is described in [Devices](devices.md).
