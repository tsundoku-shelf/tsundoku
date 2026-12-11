# Contributing to Tsundoku

Thanks for your interest. Bug reports, ideas and pull requests are welcome. For bigger changes, please open an issue first so we can agree on the direction before you spend time on it.

## Development setup

Requirements: Go 1.26+ and Node.js 22+.

```sh
make build        # builds the web app and the Go binary into bin/tsundoku
./bin/tsundoku    # starts on http://localhost:8080

make dev-web      # Vite dev server with hot reload (proxies /api to the Go server on :8080)
make test         # go vet + go test
```

Run the Go server and `make dev-web` side by side while working on the web app. Configuration is done with environment variables, listed in the [README](README.md#development).

Before you open a pull request, run:

```sh
make test
cd web
npm ci
npm run lint
npm run check:i18n
npm run build
```

CI runs the same checks.

## Guidelines

- **Commits** follow [Conventional Commits](https://www.conventionalcommits.org/): `feat:`, `fix:`, `chore:`, `refactor:`, `docs:`, `test:`, optionally with a scope, for example `fix(reader): keep the hint above the first line from being clipped`.
- **Language:** code, comments, commit messages, documentation and issues are in English. The user interface is translated (see below).
- **Tests:** add or update tests for behaviour you change. Keep pull requests focused on one topic.
- **Docs:** update the matching file in [`docs/`](docs) when behaviour changes.
- **Content Security Policy:** the server sends a strict CSP. Do not add inline scripts, `eval` or `'unsafe-inline'` for scripts; put code in modules that Vite bundles.
- **Security issues:** do not file them as public issues. See [SECURITY.md](SECURITY.md).

## Documentation

[`docs/`](docs) is the single source for the [website](https://tsundoku-shelf.github.io/tsundoku/) and the GitHub wiki. Never edit the wiki directly: it is regenerated from `docs/` by `.github/workflows/wiki.yml` (`scripts/wiki-sync/build.mjs`) and manual changes are overwritten.

- Pages are plain Markdown; the title is the first `# ` heading, there is no front matter.
- The German mirror in `docs/de/` has the same file names and must be kept in sync with the English pages.
- Links between pages are relative `.md` links; the wiki build fails on a broken link. Check it with `node scripts/wiki-sync/build.mjs /tmp/wiki-test`.
- Preview the website with `cd website && npm install && npm run dev`.

## Adding or changing translations

All text in the web app goes through i18next; never hard-code user-facing strings. Every new key needs an entry in both `web/src/locales/en.json` and `web/src/locales/de.json`.

To add a language, copy `web/src/locales/en.json` to `<code>.json`, add it to `resources` and `languageNames` in `web/src/i18n.ts`, and translate the values. `npm run check:i18n` fails on missing or extra keys, differing `{{variables}}`, empty values and keys that are used in the source but missing from `en.json`.

## Licence

Tsundoku is licensed under the [GNU Affero General Public License v3.0](LICENSE). By submitting a contribution you agree that it is licensed under the same terms. No Contributor License Agreement or DCO sign-off is required.

Please read the [Code of Conduct](CODE_OF_CONDUCT.md); it applies to all project spaces.
