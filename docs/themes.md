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

## Adding a theme

1. Copy `web/src/themes/papier.css` to `web/src/themes/<id>.css` and change the selector to
   `[data-theme='<id>']`. Keep every token; the file lists them all.
2. Import it and add `{ id: '<id>', labelKey: 'themes.<id>' }` in `web/src/themes/index.ts`.
3. Add the name to `themes.<id>` in `web/src/locales/*.json`.

Theme ids match `^[a-z][a-z0-9-]{0,31}$`. Unknown ids fall back to `papier`.
