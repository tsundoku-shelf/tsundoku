# Third-party notices

Tsundoku itself is licensed under the [AGPL-3.0](LICENSE). This file lists third-party content that is bundled with Tsundoku or downloaded by it. Full licence texts are in the packages and files named below.

The complete lists of dependencies, with their exact versions, are in [`go.mod`](go.mod) and [`web/package-lock.json`](web/package-lock.json); each dependency keeps its own licence.

## Fonts (bundled in the web app)

Delivered through [Fontsource](https://fontsource.org/) packages from `web/package.json`. All of them are licensed under the **SIL Open Font License 1.1** (OFL-1.1, <https://openfontlicense.org/>); the licence text and copyright notices of each font are in its package.

| Package | Font |
|---|---|
| `@fontsource-variable/crimson-pro` | Crimson Pro |
| `@fontsource-variable/eb-garamond` | EB Garamond |
| `@fontsource-variable/inter` | Inter |
| `@fontsource-variable/lexend` | Lexend |
| `@fontsource-variable/libre-baskerville` | Libre Baskerville |
| `@fontsource-variable/literata` | Literata |
| `@fontsource-variable/lora` | Lora |
| `@fontsource-variable/merriweather` | Merriweather |
| `@fontsource-variable/newsreader` | Newsreader |
| `@fontsource-variable/source-serif-4` | Source Serif 4 |
| `@fontsource-variable/space-grotesk` | Space Grotesk |
| `@fontsource/atkinson-hyperlegible` | Atkinson Hyperlegible |
| `@fontsource/spectral` | Spectral |
| `@fontsource/zen-kaku-gothic-new` | Zen Kaku Gothic New (also used for the wordmark) |

## Bundled code

- [foliate-js](https://github.com/johnfactotum/foliate-js) (MIT, (c) 2022 John Factotum), vendored in `web/src/vendor/foliate-js/` with its `LICENSE` and a `README.md` that records the commit and the local patches. It includes minified builds of [zip.js](https://github.com/gildas-lormeau/zip.js) (BSD-3-Clause) and [fflate](https://github.com/101arrowz/fflate) (MIT).
- [pdf.js](https://github.com/mozilla/pdf.js) (`pdfjs-dist`, Apache-2.0), for PDF rendering.
- Web app libraries, all MIT: React and React DOM, React Router, TanStack Query and TanStack Virtual, i18next (with react-i18next and the browser language detector), Motion, and SimpleWebAuthn (browser).
- Go libraries linked into the binary include [kepubify](https://github.com/pgaskin/kepubify) (MIT, Kobo EPUB conversion, with its BSD-licensed helpers), chi (MIT), go-webauthn (BSD-3-Clause), go-oidc and go-jose (Apache-2.0 and similar), `modernc.org/sqlite` (BSD-3-Clause), sevenzip and rardecode (BSD-licensed archive readers), go-qrcode (MIT), `golang.org/x/*` (BSD-3-Clause), and `hashicorp/golang-lru` (MPL-2.0). See [docs/conversion.md](docs/conversion.md#third-party-code) for the kepubify details.

## Images and models

- Download client logos in `web/src/assets/clients/`: see [web/src/assets/clients/NOTICE.md](web/src/assets/clients/NOTICE.md). They belong to their projects and are used only to identify the client.
- Part-of-speech models in `internal/dictionary/postag/models/` (derived from the Universal Dependencies treebanks German-GSD and English-EWT, CC BY-SA 4.0): see [internal/dictionary/postag/models/NOTICE.md](internal/dictionary/postag/models/NOTICE.md).

## Data downloaded at runtime

These are not part of the repository or the image. An administrator downloads them when installing a dictionary in the settings (details in [docs/dictionary.md](docs/dictionary.md)):

- Dictionary data from [Wiktionary](https://www.wiktionary.org/), extracted by [Wiktextract](https://github.com/tatuylonen/wiktextract) and published by [kaikki.org](https://kaikki.org/), licensed under **CC BY-SA 4.0** (with GFDL). The reader shows an attribution notice next to the dictionary.
- Word frequency lists from [wordfreq](https://github.com/rspeer/wordfreq) by Robyn Speer (the `large` lists), data licensed under **CC BY-SA 4.0**.
- Word hint annotations (a difficulty level and a short explanation per word sense) from [tsundoku-dictionaries](https://github.com/tsundoku-shelf/tsundoku-dictionaries), licensed under **CC BY-SA 4.0**. They were precomputed once with language models (Claude Haiku and Claude Sonnet) from Wiktionary glosses.

## Voice models

Not part of the repository or of the images. The optional voice service ([`voice/`](voice)) downloads them from Hugging Face when it first runs:

- **Pocket TTS** model weights and voices by [Kyutai](https://kyutai.org/) ([pocket-tts-without-voice-cloning](https://huggingface.co/kyutai/pocket-tts-without-voice-cloning)), licensed under **CC BY 4.0**, used unchanged. The licences of the single voices are listed at [kyutai/tts-voices](https://huggingface.co/kyutai/tts-voices). The `pocket-tts` code is MIT.
- **VoxCPM2** by [OpenBMB](https://github.com/OpenBMB/VoxCPM) (model and code), **Apache-2.0**.

The voice images contain Python packages from `voice/requirements*.txt`, among them PyTorch (BSD-3-Clause) and libsndfile (LGPL-2.1, inside the `soundfile` package); the CUDA image also NVIDIA's CUDA libraries under NVIDIA's licence.

## External programs

The Docker image installs Calibre (GPL-3.0), p7zip, unar and MuPDF tools (AGPL-3.0) from Debian. They run as separate programs and are not linked into Tsundoku. Each keeps its own licence.
