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

## Adding a theme

1. Copy `web/src/themes/papier.css` to `web/src/themes/<id>.css` and change the selector to
   `[data-theme='<id>']`. Keep every token; the file lists them all.
2. Import it and add `{ id: '<id>', labelKey: 'themes.<id>' }` in `web/src/themes/index.ts`.
3. Add the name to `themes.<id>` in `web/src/locales/*.json`.

Theme ids match `^[a-z][a-z0-9-]{0,31}$`. Unknown ids fall back to `papier`.
