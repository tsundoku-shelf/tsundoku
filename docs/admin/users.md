# Users and permissions

Admins manage accounts under **Account menu › Administration › Users** (German: **Kontomenü › Verwaltung › Benutzer**). The page lists every account with its role, last sign-in and badges for disabled accounts and accounts with two-step sign-in (**2FA**).

## Roles

| Role | Can |
|---|---|
| **Admin** | Everything, including users, settings and libraries. Sees all libraries and all content, and the server paths. |
| **Librarian** (*Bibliothekar*) | Edit metadata, review matches, approve and deny requests, start scans, conversions and **Organise**, and manage books, in the libraries assigned to them. Sees file paths. |
| **Reader** (*Leser*) | Read, track progress, and file requests, in the libraries assigned to them. |

Only admins can create and remove libraries, switch metadata providers on and off, set up Prowlarr and download clients, and manage users. Whatever a user may not see answers "not found", as if it did not exist.

## Add a user

There are no invitations or sign-up links: you create the account and hand over the password.

1. Choose **Add user**.
2. Enter **Username**, optionally **Display name**, **Password** (at least 12 characters) and a **Role**.
3. Under **Libraries**, tick the libraries this person may see. A new account sees no library until you assign one. (Admins always see everything.)
4. Optionally set an age limit, request approval and so on (below), then **Save**.

Tell the person to change the password under **Account menu › My account**. They can add a passkey or an authenticator app there too, see [Sign-in and security](sign-in.md).

With single sign-on, accounts can be created automatically on a person's first sign-in (role reader, no libraries); you still assign libraries, see [Sign-in and security](sign-in.md#single-sign-on-openid-connect).

## Per-user settings

Choose **Edit** next to a user.

| Setting | Meaning |
|---|---|
| **Libraries** | The libraries the user may see. This applies everywhere: the shelves, search, OPDS, Kobo sync and requests. |
| **Age limit** | Switch on **Only show content up to an age rating** and set the **Maximum age rating** (0 to 21). Content above it is hidden. |
| **Also show content without an age rating** | Off by default: unrated content is hidden for a user with an age limit. |
| **Requests need no approval** | With it, this user's requests go straight to searching. Without it, a librarian or admin must approve them first. Librarians and admins never need approval. See [Requests and downloads](requests.md). |
| **Account disabled (cannot sign in)** | Blocks the account, ends its sessions and stops its app passwords. You cannot disable your own account. |

### Where age ratings come from

The rating is read from `ComicInfo.xml`, OPF metadata or `series.nfo` and is free text. Tsundoku takes the minimum age from a number in it (`16`, `16+`, `FSK 16`, `PEGI 12`, `Mature 17+`) or from words such as `Everyone`, `Teen`, `Mature`, `Adult`. A series without a rating takes the highest of its volumes. Details: [authentication reference](../authentication.md#age-ratings).

## Forgotten password

In the user's **Edit** sheet, enter a **New password** and choose **Set password**. The user is signed out everywhere.

If the admin lost the only admin password, use the command line on the server:

```sh
docker exec tsundoku tsundoku reset-password <username>
```

It prints a new random password and ends all sessions of that user. Change it after signing in.

## Lost second factor

If someone lost their passkeys and authenticator app and has no recovery codes, open their **Edit** sheet and choose **Reset two-step sign-in**. It removes all passkeys, the authenticator app and the recovery codes, so the password alone works again. Or, on the server:

```sh
docker exec tsundoku tsundoku reset-mfa <username>
```

A reset in the web app is written to the server log.

## Delete a user

**Delete user** in the edit sheet removes the account with its reading progress and settings. This cannot be undone. You cannot delete your own account. Consider **Account disabled** first if you only want to lock someone out.
