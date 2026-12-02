# Reader design

Agreed design for the in-browser reader (December 2026). The interactive drafts live on the
design canvas (page "Reader": `ReaderBuch`, `ReaderManga`, `MangaSeite`); this document is the
reference for implementing them.

## Reader types

| Type | Engine | Layout |
|---|---|---|
| Reflowable books (EPUB, …) | foliate-js | text flowed into columns |
| Fixed-layout (PDF, fixed EPUB) | PDF.js / foliate-js | page images, same chrome as manga |
| Manga and comics (CBZ, CBR, …) | own page viewer | page images, volumes (not chapters) |

## Look and feel

The reader should feel like a book.

- **Full-bleed paper.** The paper colour fills the screen; the app chrome is hidden while reading.
- **Two-page spreads** on wide screens, with a **gutter** (Buchsteg) suggested in the middle and
  thin page-edge stacks at the outer edges whose widths follow reading progress.
  - Paper theme: soft shadow gradient; on dark paper a light crease and highlight so the gutter
    stays visible on black.
  - Ink theme: halftone dots on fixed rows; dots get larger and closer towards the spine, light
    and subtle, with a hairline crease.
  - The gutter can be switched off.
- **Manga spreads** meet exactly at the spine (no gap, no line) so two-page artwork continues
  across both pages; the gutter shading is very light.
- **Page numbers** sit centred under each page and are part of the page, so they turn with it.
- **Chrome** (top and bottom bar) appears on a tap in the middle third and slides away again.
  Bars take shape and typography from the app theme (Paper: Inter/Newsreader, hairlines,
  rounded; Ink: Space Grotesk caps, heavy borders, hard shadows, orange signal colour) and
  colours from the chosen paper.
  - Top bar: back, table of contents, title and chapter, search, bookmark, display settings
    (line icons only).
  - Bottom bar: full-width progress track with chapter ticks; below it three columns: chapter
    and time left in chapter, page (`34–35 / 212`), percent read and time left in the book.
  - Manga bottom bar: page thumbnails and progress in reading direction (right to left for manga).
- **Table of contents** as a side drawer with tabs for contents, bookmarks and notes.

## Page turning

| Option | Behaviour |
|---|---|
| Automatic (default) | Page curl with two columns or spreads, slide with one column or single pages |
| Page curl | Real page curl: grab a corner and drag, the fold follows the finger; the back of the sheet already shows the next page; releasing past the middle (or a quick flick) completes the turn, otherwise the sheet falls back. A tap turns the page in a short arc (~0.55 s). |
| Slide | Horizontal slide (reading direction aware) |
| Off | Instant |

Implementation notes for the curl: geometry is a fold line (perpendicular bisector between the
grabbed corner and the pointer), the sheet is clipped with `clip-path` polygons and the back is
the next page transformed with a single `matrix()`; the corner is constrained so the page never
tears from the spine. During the animation only the clip paths and transforms of the curl
layers are updated (no re-render of the page content), and no CSS `filter` is used.

Tap zones: left 30 %, middle 40 % (chrome), right 30 %. For right-to-left content the sides
swap meaning.

## Settings

Settings are stored **per type** (books, manga, comics) and can be **overridden per book or
series** ("applies to: all books / only this one", "this series / all manga").

### Books

- Paper: Light, Cream, Sepia, Sage, Rosé, Sky, Lavender, Dark, Night blue, Forest green,
  Black (OLED), plus a custom colour (text colour derived from luminance).
- Font: Newsreader, Literata, EB Garamond, Crimson Pro, Libre Baskerville, Source Serif 4, Lora,
  Merriweather, Spectral, Atkinson Hyperlegible, Lexend, Inter, publisher font.
- Size (6 steps), line spacing (tight, normal, wide), margins (narrow, normal, wide).
- View: pages or scrolling; columns: automatic, one, two.
- Page turning (see above).
- Status line: page, percent, time left, off.
- Justified text, hyphenation, gutter on/off.

### Manga and comics

- Reading direction: right to left, left to right, vertical (webtoon). Taken from metadata
  (manga → right to left) and overridable.
- Pages: single, double, automatic; show cover alone.
- Fit: height or width.
- Background: black, grey, paper.
- Page turning (see above), gutter on/off.

## Phone layout (books)

Drawn on the design canvas, page "Reader": `HandyBuch` (Paper) and `HandyBuchTusche` (Ink),
390 × 844 portrait. Same look, tokens and settings as on wide screens; only the layout changes.

- **One page, full screen.** Text in a single column; pages sit side by side and the view moves
  by whole screen widths. The page number (or percent / time left, per status line setting) is
  part of the page, centred at the bottom, and moves with it.
- **Book edge instead of the gutter.** The single page is drawn as a right-hand page: a light
  spine shadow along the left edge (Ink: a narrow strip of halftone dots, dense at the spine,
  light enough not to disturb the text) and a thin page-edge stack on the right that gets
  narrower as reading progresses. The text gets a small extra left inset while the edge is
  shown. Setting: "Book edge" on/off (replaces "gutter" on phones).
- **Page turning.**
  - *Slide* (default for "Automatic" in portrait): the page follows the finger 1:1; release
    past ~22 % of the width or a flick (> 0.4 px/ms) completes the turn
    (`340 ms cubic-bezier(.22,.8,.24,1)`), otherwise it snaps back. At the first and last page
    the drag is damped (rubber band). During the drag only the `transform` of the page strip is
    written, no re-render.
  - *Page curl* (selectable): one sheet turning around the spine on the left. The corner you grab
    (top or bottom half) folds and follows the finger; the back of the sheet shows the same page
    mirrored at ~10 % opacity (see-through paper). Turning back pulls the previous page in from
    the left. Same release rules as on wide screens; a tap turns in a short arc (~0.6 s).
    The book edge and the page stack stay on the flat page; only the lifted sheet covers them.
  - Two-page spreads with curl apply in landscape (not drawn yet).
  - Tap zones as on wide screens (30 / 40 / 30 %); a page turn hides the chrome.
- **Chrome.** Top bar: back, title and chapter (truncated), bookmark. Bottom bar: time left in
  chapter and `Page 34 / 212`, the progress track with chapter ticks, then a toolbar with
  Contents, Search and Display (icon + label, 52 px). Dragging the progress track shows a bubble
  with page and chapter. Both bars respect the safe areas (notch, home indicator).
- **Bottom sheet for display settings.** Opens at half height (~440 px) so the text above
  reflows live as settings change; drag the handle (or the header) between half, full and
  closed with velocity-based snapping, or tap the handle / "All settings" to expand.
  - Header: title and the scope switch ("All books / Only this one").
  - Half height: size (A− / value / A+) and line spacing side by side (both 44 px), paper
    swatches and fonts as horizontally scrolling rows.
  - Full height adds groups with headings and generous spacing: *Page* (margins, view),
    *Page turning* (page change and status line as 2 × 2 tiles, with a short note on what
    "Automatic" does) and *Text* (switches with a one-line explanation).
  - Rows never shrink to fit; the sheet content scrolls instead.
- **Contents** opens as a full-height sheet with tabs for contents, bookmarks and notes; drag
  down to close.

## Phone layout (manga and comics)

Drawn on the design canvas, page "Reader": `HandyManga` (Paper) and `HandyMangaTusche` (Ink).
Shares chrome, bottom sheets and gestures with the phone book layout above.

- **One page per screen**, fitted to the width and centred on the chosen background
  (black, grey, paper). Pages from a two-page artwork are shown **together**, scaled down
  side by side and meeting at the spine; setting "Two-page art in portrait": together / separate.
  In landscape they show large as a spread (not drawn yet).
- **Reading direction** as three tiles with a small drawing: *Manga* (from the right),
  *Comic* (from the left), *Webtoon* (top to bottom, pages stacked without gaps). Taken from
  metadata, overridable. Right to left mirrors everything: swipe right and tap left for the
  next page; progress track, scrubber and page grid run from the right, page 1 at the far right
  (progress is `(page − 1) / (pages − 1)`).
- **Page turning**: slide by default, page curl selectable (single sheet, spine on the right
  for right to left; implemented by mirroring the curl layer). Spreads always slide.
- **Zoom**: pinch with two fingers, continuous from 1× to 4× (rubber band to 0.8× / 5× during
  the gesture), anchored at the point between the fingers; releasing below ~1.1× resets.
  Double tap in the middle third toggles 2× at the tapped point; because of this a single tap
  there shows the chrome after ~260 ms. While zoomed, one finger pans (clamped to the page,
  rubber band at the edges) and page turning is off. Only the transform of one zoom layer
  is written during gestures.
- **Bottom bar**: direction and `Page 4–5 / 9`, progress track (scrubbing shows a page
  thumbnail and jumps on release), toolbar with *Pages* and *View*.
- **Pages** opens a full-height sheet with a three-column thumbnail grid in reading order;
  **View** opens the two-height settings sheet (reading direction, two-page art, page turning
  as 2 × 2 tiles, background as three swatches, "This series / All manga", default all manga).

## Open

- Phone landscape and PDF specifics are not drawn yet.
- Highlights, notes and dictionary lookup are out of scope for the first version.

## Server API

All endpoints live under `/api/v1`, need a signed-in user and only see books the user may see
(anything else answers 404). The reader type of a book follows its library kind: `book` -> `books`,
`manga` -> `manga`, `comic` -> `comics`.

| Endpoint | Description |
|---|---|
| `GET /books/{id}/file` | The raw book file with Range support and a content type by format. |
| `GET /books/{id}/pages` | CBZ/CBR/CB7 only: `{"pages": [{"n", "width", "height"}]}` in natural page order; width/height are 0 for undecodable pages. |
| `GET /books/{id}/pages/{n}` | Page image `n` (1-based), cacheable for a day, with ETag. |
| `GET /books/{id}/pages/{n}/thumb` | JPEG thumbnail of page `n`, 160 px wide, created on first request; same caching headers as the page (ETag contains `thumb`). |
| `GET /books/{id}/progress` | `{"locator", "percent", "completed", "updated_at"}` or `null`. |
| `PUT /books/{id}/progress` | Body `{"locator", "percent", "completed"?}`; locator at most 2 KB, percent 0..1, `completed` defaults to percent >= 0.999. |
| `DELETE /books/{id}/progress` | Marks the book unread. |
| `GET /reader/settings?book={id}` | `{"type", "series_id", "type_settings", "series_settings", "book_settings"}`; the client merges defaults < type < series < book. |
| `GET /reader/settings` | `{"books", "manga", "comics"}` type settings. |
| `PUT /reader/settings/{scope}` | Body is a JSON object of at most 16 KB. Scopes: `type:books`, `type:manga`, `type:comics`, `series:<id>`, `book:<id>`. |
| `DELETE /reader/settings/{scope}` | Removes an override. |

Caching: open CBZ files are kept in a small LRU (8 archives). Page dimensions of every comic
archive, and the extracted page images of CBR and CB7 files (which cannot be read page by page), are
cached under `<data>/cache/pages/<book id>/`, keyed by file size and mtime. The cache is limited to
2 GiB; the least recently used books are removed first. Page thumbnails are stored in `thumbs/` inside the
same folder (for CBZ as well) and are deleted with it when the file changes; they count towards the limit.

## Frontend notes: book engine (EPUB, MOBI, AZW3)

`web/src/reader/book/` renders reflowable books with foliate-js (vendored, with one small marked patch in the paginator, under
`web/src/vendor/foliate-js`, see its README for the commit). The engine and the fonts are separate lazy
chunks. A section is a blob: iframe, so the CSP allows `blob:` for `style-src` and `font-src`
(book stylesheets and embedded fonts); scripts stay limited to `'self'` and the book's own scripts are
never loaded.

- **Ring of paginators.** A controller keeps three foliate paginators (previous, current, next spread)
  plus a spare for the back of a curling sheet. A turn only re-points the one that fell out of the
  window. The page turner (`turn/PageTurner.tsx`) runs with `inplace`: the old spread's element is clipped
  with one `path()` and the new spread lies underneath, so no page is ever copied. Only the back of the
  sheet needs a second, live iframe (the spare). Elements are moved with `moveBefore` (Chromium) so the
  iframes do not reload; other browsers rebuild the moved paginator and restore its position.
- **Page numbers and times are estimates**: foliate lays out one section at a time, so the number of
  pages of the whole book is extrapolated from the sections laid out so far (bytes per page), and the
  reading speed is learned from the time between page turns (stored in `localStorage`).
- Position is saved as the CFI of the start of the visible range plus the progress at the end of the page.
- Not done yet: bookmarks, notes and highlights (the buttons and tabs are stubs), footnote popups, fixed
  layout EPUB (shows a message and the download link), PDF.
