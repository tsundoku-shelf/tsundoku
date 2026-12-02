# Themes

The web UI has one layout; a theme is only a set of design tokens (CSS custom properties).
Each user picks a theme under **Account → Appearance**; it is stored on the server
(`users.theme`, changed with `PATCH /api/v1/auth/me {"theme": "<id>"}`) and cached in the browser so
the login page and first paint match.

Built-in themes:

| Id | Name | Look |
|---|---|---|
| `papier` | Paper | light, serif headings, wooden shelf |
| `tusche` | Ink | black and white with an orange signal colour, comic-shop shelf |

## Login and setup tokens

The login and setup pages (`web/src/pages/AuthLayout.tsx`, `auth.css`) reuse the general tokens
(`--bg`, `--accent`, `--spine-N-*`, `--board*`, fonts, `--btn-*`, `--input-bg`) and add a group of
`--auth-*` tokens at the end of each theme file: scene panel (`--auth-scene-bg`, `-pattern`, `-radius`,
`-border`, `-shadow`), phone sheet (`--auth-sheet-*`, `--auth-grip-display`), fields and buttons
(`--auth-field-*`, `--auth-btn-*`, `--auth-btn2-shadow`), tagline and its highlight box
(`--auth-tag-*`, `--auth-hl-*`, `--auth-rot-lh`, `--auth-rot-st`), logo kanji box (`--auth-kanji-*`),
progress, strength and switch colours (`--auth-bar-*`, `--auth-step-*`, `--auth-meter-*`), code chip
(`--auth-chip-*`), the paste button (`--auth-affix-*`) and `--auth-spine-lift-shadow`, `--auth-or-line`.
A new theme must define them all; the spine ornaments and the switch knob shape are the only
per-theme selectors left in `auth.css`.

## Account page, avatar and menu tokens

The account page (`web/src/pages/account.css`), the avatar menu (`components/accountmenu.css`) and the
avatar picker reuse the general tokens (`--surface`, `--surface-2`, `--fg`, `--muted`, `--border`,
`--accent`, `--card-*`, `--btn-*`, `--seg-*`, `--chip-*`, `--menu-*`, `--pill-*`, `--auth-scene-*` for the
hero) and add two groups at the end of each theme file:

- `--avatar-*` (`components/avatar.css`): `-radius` (circle or square), `-img-border`, `-initials-bg`/`-fg`,
  `-ring` (the ring around the header button on the account page), `-hero-border`/`-hero-shadow`.
  Built-in motifs have no tokens of their own: motif N is drawn with spine colour pair
  `--spine-((N-1) mod 8 + 1)-bg/-fg`, so a theme re-colours the whole collection through its spines.
- `--account-*`: card, tile, tab, label, button, link, status pill (`-on-`/`-off-`), banner (`-banner-ok-`/
  `-warn-`), sub-list, avatar edit button (`-edit-*`), theme preview (`-theme-*`), menu and segmented
  switch (`-menu-*`, `-seg-*`, `-swatch-border`), dialog and phone sheet (`-dialog-*`, `-sheet-*`), drop
  zone and picker selection (`-drop-*`, `-pick-on-*`), and `-shadow-room` (space for hard offset
  shadows at the right edge). A dark mode (`data-mode="dark"`) overrides the colour tokens among them
  (`-on-*`, `-off-*`, `-banner-*`); those that are `var(...)` references follow the general tokens.

Avatars are stored per user: `users.avatar` is `''` (initials), `m1` to `m11` (a motif) or `upload` (an
image at `<data dir>/avatars/<user id>.png`, 256 x 256 PNG); `users.avatar_version` busts the cache.
`PATCH /api/v1/auth/me {"avatar": ""|"mN"}` chooses initials or a motif, `POST /api/v1/auth/me/avatar`
(multipart field `file`, PNG, JPEG or WebP up to 5 MB) uploads one, and `GET /api/v1/users/{id}/avatar?v=<version>`
serves it to every signed-in user.

## Adding a theme

1. Copy `web/src/themes/papier.css` to `web/src/themes/<id>.css` and change the selector to
   `[data-theme='<id>']`. Keep every token; the file lists them all.
2. Import it and add `{ id: '<id>', labelKey: 'themes.<id>' }` in `web/src/themes/index.ts`.
3. Add the name to `themes.<id>` in `web/src/locales/*.json`.
4. Define the `--avatar-*` and `--account-*` tokens (the copy of `papier.css` has them).

Theme ids match `^[a-z][a-z0-9-]{0,31}$`. Unknown ids fall back to `papier`.
