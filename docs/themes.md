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

Ink also has colour variants, see [Variants](#variants).

## Variants

A variant is a theme id of its own that keeps the layout and rules of its base theme and swaps tokens.
It is stored like any theme (`users.theme`, `localStorage` `tsundoku.theme`).

| Id | Name under **Colours** | `data-theme` | `data-palette` | Look |
|---|---|---|---|---|
| `tusche` | Black and white | `tusche` | none | Ink as described above (the default) |
| `tusche-dots` | Colour dots | `tusche` | `dots` | same paper, lines and header; spines, series pictures and author portraits in colour |
| `tusche-woodcut` | Woodcut | `tusche` | `woodcut` | indigo lines, warm paper, wooden board, muted colours |

`data-theme` stays `tusche`, so every `[data-theme='tusche']` rule applies; `data-palette` is removed for
plain themes. The tokens are in `web/src/themes/tusche-variants.css`, imported after `tusche.css`.
The ids and the helpers (`dataAttrs`, `baseTheme`, `variantsOf`) are in `web/src/themes/variants.ts`.

To add a variant:

1. Add it to `variants` in `web/src/themes/variants.ts` (and to the `palette` type of `dataAttrs`).
2. Add its light and dark block to the variants CSS. Set only tokens that `tusche.css` declares, so that
   nested previews of other looks stay correct.
3. Map the id in `web/public/theme-init.js`, including the `theme-color` if its header differs.
4. Add the name under `themes` in `web/src/locales/*.json`.

Dark rule: a light block `[data-theme='tusche'][data-palette='<p>']` has the same specificity as Ink's dark
block and comes later, so it also applies in dark mode. The variant's dark block
(`[data-theme='tusche'][data-palette='<p>'][data-mode='dark'], [data-mode='dark'] [data-theme='tusche'][data-palette='<p>']`)
must set again every token of the light block that differs in dark.

### Reader ink and stage

The reader has its own dark flag (the chosen paper or background), independent of the colour mode, so
`var(--ink)` is not enough there. `tusche.css` defines both states, and a variant may override them:
`--rd-ink-light`, `--rd-ink-dark` (lines and hard shadows), `--rd-stage-light`, `--rd-stage-dark`
(the area around the page). The reader's paper colours do not change with the variant.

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

## Shelf tokens: series pictures, colour spines, reading traces, series header

Series bundles in the library (not the series page, not standalone volumes) show a series picture across their spines
(`--spine-bw`, `--spine-pic-filter`, `--spine-chip-*`) or, without one, colour spines in the colour of each volume's cover
(`--spine-col-bg`/`-fg`, `--spine-tint-*`, `--spine-title-*`, `--spine-mark-*`; a theme that defines none uses the cover colour as
the whole spine, Ink uses a paper spine with a colour block). Covers standing frontal show reading traces (the ribbon also marks a volume being read inside a series bundle): `--ribbon*` (being read),
`--ear-*`, `--wear`, `--tr-read-filter`, `--cover-drop` (finished), `--sheen-bg` (unread). The series page header uses `--hero-*`
(picture width, filter, scale, veil, box and side box). Dark values: see the dark blocks of both theme files.

## Adding a theme

1. Copy `web/src/themes/papier.css` to `web/src/themes/<id>.css` and change the selector to
   `[data-theme='<id>']`. Keep every token; the file lists them all.
2. Import it in `web/src/themes/index.ts` and add `{ id: '<id>', labelKey: 'themes.<id>' }` to `themes` in
   `web/src/themes/variants.ts`.
3. Add the name to `themes.<id>` in `web/src/locales/*.json`.
4. Define the `--avatar-*`, `--account-*` and `--ui-*` tokens (the copy of `papier.css` has them).
5. Add the dark tokens (see below).

Theme ids match `^[a-z][a-z0-9-]{0,31}$`. Unknown ids fall back to `papier`.

## Dark mode

Every user also picks **light, dark or system** (Account → Appearance, and the avatar menu). It is
independent of the theme: `users.color_mode` is `'system'` (default), `'light'` or `'dark'`, changed with
`PATCH /api/v1/auth/me {"color_mode": "dark"}` (400 for any other value) and returned by `GET /api/v1/auth/me`.

`web/src/themes/index.ts` (`applyColorMode`) sets `data-mode="dark"` on `<html>` next to `data-theme`, or
removes it. `system` follows `matchMedia('(prefers-color-scheme: dark)')` and reacts to changes live. The
last mode is cached in `localStorage` (`tsundoku.mode`) and applied before the first paint by the external
`web/public/theme-init.js` (the CSP has no `'unsafe-inline'`, so never inline it). The `theme-color` meta
follows `--header-bg` of the active theme and mode.

A theme adds its dark values at the end of its file, in a second block that only overrides tokens:

```css
[data-theme='<id>'][data-mode='dark'],
[data-mode='dark'] [data-theme='<id>'] { color-scheme: dark; --bg: ...; --surface: ...; }
```

The second selector makes nested previews (theme picker) follow the page mode. Every token that hardcodes
a light colour (`--card-border: 1px solid #e3dfd6`, shadows, `--pill-*`, `--account-on-*`, ...) needs a
dark value; tokens written as `var(--surface)` follow automatically. `papier.css` lists every override
explicitly. `tusche.css` is written with two helper tokens, `--ink` (lines, text, offset shadows) and
`--paper` (text on ink fills); dark mode swaps them (`#f4f1ea` and `#111111`), so borders and hard shadows
turn into chalk without further changes, and only background fills, patterns and the header are overridden.
Text on the signal colour uses `--on-accent`, which stays black.

Component CSS must use tokens only. Hardcoded light colours that remain on purpose: the white QR-code
background, the white knob and glints on spines, and the reader's own paper colours
(`web/src/reader/book/style.ts`), which have their own light/dark set.

## Shared component classes (`web/src/styles/ui.css`)

Imported once in `main.tsx`; token-only, so all themes and modes work without per-theme selectors. New and
migrated pages use these instead of page-specific classes (`.ac-*` on the account page is the older set).

| Class | Use |
|---|---|
| `.page-head` | back button (`.btn.icon`), `.page-head-text` (`.page-title`, `.page-meta`), `.page-actions` on the right. The filled `.btn.primary` is always rightmost (`order`). Actions go full width on phones. |
| `.btn` | button; `.primary` (accent, soft shadow in Paper, offset shadow in Ink), `.icon` (square), `.danger`, `.wide` |
| `.seg` | segmented control, replaces pills: `<div class="seg"><button class="on">..</button></div>`; selected via `.on`, `aria-pressed` or `aria-checked`; `.fill` stretches it; `.n` is a count |
| `.chip` | small label (5px radius in Paper, square in Ink); `.accent`, `.warn`; `button.chip.on` for a selected filter |
| `.switch` | toggle: `<button class="switch" role="switch" aria-checked="true">`; `.toggle` is the row wrapper |
| `.card` | surface with `.card-head` (h2 and hint) |
| `.row` | list row: `.row-text` (`.row-title`, `.row-hint`) and `.row-actions` in a fixed 260px column; stacks on phones. `.row.box` is a bordered variant (Ink: 3px offset shadow) |
| `.sheet-scrim` + `.sheet` | side sheet (480px) on desktop, bottom sheet on phones; `.sheet-head`, `.sheet-body`, `.sheet-sec`, `.sheet-foot` |
| `.tiles` / `.tile` | icon tiles (a choice with icon and label) |
| `.swatches` / `.swatch` | colour choices; the selected one gets a check badge |

Selection rule: a selected item is never marked with a coloured border or ring, because it bends around the
border radius. Use a tinted fill (`--ui-sel-bg`, `color-mix(in srgb, var(--accent) 16%, var(--surface))`)
with accent text (`--ui-sel-fg`), or a check mark. In Ink the selected item is solid signal orange with black
text. Animations stop under `prefers-reduced-motion`.

The `--ui-*` tokens (radius, `--ui-border`, `--ui-line`, shadows and hover shifts, primary button, chip,
segmented control, selection, switch, sheet) are defined in each theme file; the dark block overrides the
colour ones.
