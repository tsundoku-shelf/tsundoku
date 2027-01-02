# Reader design

Agreed design for the in-browser reader (December 2026). The interactive drafts live on the
design canvas (page "Reader": `ReaderBuch`, `ReaderManga`, `MangaSeite`); this document is the
reference for implementing them.

## Reader types

| Type | Engine | Layout |
|---|---|---|
| Reflowable books (EPUB, …) | foliate-js | text flowed into columns |
| Fixed-layout (PDF, fixed EPUB) | PDF.js / foliate-js | page images, same chrome as manga (PDF: see "PDF" below) |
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
  - Top bar: back, table of contents, title and chapter, search, bookmark, note, display settings
    (line icons only).
  - Bottom bar: full-width progress track with chapter ticks; below it three columns: chapter
    and time left in chapter, page (`34–35 / 212`), percent read and time left in the book.
  - Manga bottom bar: page thumbnails and progress in reading direction (right to left for manga).
- **Table of contents** as a side drawer with tabs for contents, bookmarks and notes.

## Page turning

| Option | Behaviour |
|---|---|
| Automatic (default) | Page curl with two columns or spreads, slide with one column or single pages |
| Page curl | Real page curl: grab a corner and drag, the fold follows the finger; the back of the sheet already shows the next page (with a single page: the same page, faintly mirrored); releasing past the middle (or a quick flick) completes the turn, otherwise the sheet falls back. A tap turns the page in a short arc (~0.55 s). |
| Slide | Horizontal slide (reading direction aware) |
| Off | Instant |

Implementation notes for the curl: geometry is a fold line (perpendicular bisector between the
grabbed corner and the pointer), the sheet is clipped with `clip-path` polygons and the back is
the next page transformed with a single `matrix()`; the corner is constrained so the page never
tears from the spine. During the animation only the clip paths and transforms of the curl
layers are updated (no re-render of the page content), and no CSS `filter` is used.

With one page shown (books, comics and PDFs alike) the sheet turns around the spine and goes behind
the book: its back is cut at the spine, and shadow and sheen fade out as the fold gets there. Turning
back plays this in reverse: the previous page is pulled out from the spine over the current one, and
while dragging the fold stays under the finger. The back shows the sheet's own page mirrored at ~10 %
opacity, without bookmark ribbon or note marker in comics and PDFs. Two-page turns are not affected.

Tap zones: left 30 %, middle 40 % (chrome), right 30 %. For right-to-left content the sides
swap meaning.

## Dictionary

Double-click (mouse) or press and hold (touch) a word to see its meaning from an offline Wiktionary dictionary; see [Dictionary](dictionary.md).

## Deleting a second cover

Librarians see a button under the top bar while page 2 is in view (comics with at least three pages; EPUB when the second section shown is a single picture, `book/secondCover.ts`). `RemoveCover.tsx` holds the button, the confirmation and the undo line. The shell sends the pending position and stops saving before `POST /books/{id}/cover-page/remove`, so that the server can move stored positions; then it replaces the offline copy and remounts the session. Page and thumbnail addresses carry the `version` of the page list, because the browser caches them for a day; the book file is revalidated on every open.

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
    mirrored at ~10 % opacity (see-through paper). Nothing shows on the far side of the spine.
    Turning back pulls the previous page in from the left. Same release rules as on wide screens; a tap turns in a short arc (~0.6 s).
    The book edge and the page stack stay on the flat page; only the lifted sheet covers them.
  - Two-page spreads with curl apply in landscape (not drawn yet).
  - Tap zones as on wide screens (30 / 40 / 30 %); a page turn hides the chrome.
- **Chrome.** Top bar: back, title and chapter (truncated), bookmark, note. Bottom bar: time left in
  chapter and `Page 34 / 212`, the progress track with chapter ticks, then a toolbar with
  Contents, Search and Display (icon + label, 52 px). Dragging the progress track shows a bubble
  with page and chapter. Both bars respect the safe areas (notch, home indicator).
- **Bottom sheet for display settings.** Opens at half height (~440 px) and lies over the page:
  the page keeps its size, and its visible upper part changes live with the settings; drag the handle (or the header) between half, full and
  closed with velocity-based snapping, or tap the handle to expand, or scroll the half-height sheet down and it grows to full height.
  - Header: title and the scope switch ("All books / Only this one").
  - Half height: size (A− / value / A+) and line spacing side by side (both 44 px), paper
    swatches and fonts as horizontally scrolling rows.
  - Full height adds groups with headings and generous spacing: *Page* (margins, view),
    *Page turning* (page change as one row of four tiles that scrolls sideways when the labels
    need more room, the status line as a switch, with a short note on what "Automatic" does) and
    *Text* (switches with a one-line explanation).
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
  for right to left; implemented by mirroring the curl layer). It turns like the single sheet of a
  book (see "Page curl" there): it goes behind the spine, shows through on its back, and turning back
  pulls the previous page out from the spine. Spreads always slide.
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

## PDF

Not drawn on the design canvas; the behaviour below follows the manga and comic layouts ("same chrome as
manga") and is implemented in `web/src/reader/pdf/` on PDF.js.

- **Pages.** Each page is drawn on a canvas (white paper, never recoloured) inside the page frame of the
  comic reader: same spreads, gutter and page edges, page numbers, tap zones, page turning (automatic =
  curl for spreads, slide for single pages) and keys. Pages may differ in size; a page that is clearly
  landscape in a portrait document (wider than 1.25 times the typical page) is a spread of its own, like a
  wide comic page, and a document that is landscape throughout (slides) is laid out page by page.
  "Pages: automatic" shows spreads only for portrait documents on wide screens.
- **Settings.** A PDF uses the page-image fields (reading direction left to right or right to left, pages
  single / double / automatic, cover alone, fit, background, page turning, gutter) under the scopes of the
  reader type of its library, so a PDF in a book library shares `type:books` with the EPUB settings
  (the key sets only overlap in `pageTurn` and `gutter`; saving keeps the keys of the other kind). Defaults
  differ from the comic reader only in a book library: left to right, paper background. Vertical (webtoon)
  does not exist for PDFs and a stored `vertical` is shown as left to right; the phone option
  "Two-page art in portrait" is not offered, a landscape page is always shown whole. "Page numbers" (our own
  number under each page) is off by default for PDFs, since many print their own; comics and manga keep it on.
- **Rendering.** Canvases are drawn at `devicePixelRatio` times the shown size, capped at 16 million pixels.
  The current spread is rendered first, then its neighbours; requests that are no longer wanted are
  cancelled; at most six rendered pages (and 60 thumbnails) are kept (LRU), a page shown in several places
  (resting spread, curl faces) is copied from that cache. On the phone, when a pinch or double tap has
  settled (after 180 ms) the page under it is rendered again at the zoom (up to 4 times, within the pixel
  cap), so it stays sharp. Page sizes are measured lazily; until measured a page counts as the size of page 1.
- **Big files.** The file is read with range requests (64 KiB chunks, no auto fetch, no streaming; with
  streaming on, PDF.js keeps reading the whole file after the first page). Files up to 48 MiB and 600 pages
  are read ahead completely in the background (all page sizes, all outline destinations); for bigger ones
  sizes are measured around the current page and outline entries are resolved when picked (finding the page
  of a destination means reading objects spread over the file), so there are no chapter ticks before that.
- **Text layer.** The current spread has a transparent text layer (screen readers, search highlights).
  Page turning owns the pointer, so text is selected in a mode: the "select text" button in the top bar
  pauses dragging, tap zones and zoom, lets the pointer select text (copy as usual) and keeps the bars
  visible; Escape or the button ends it. Keys still turn pages.
  On touch screens a long press (about 450 ms, finger within 10 px, one finger, not zoomed) on text enters the
  same mode with the word under the finger selected, without turning or toggling the bars; the mode ends
  when the selection is cleared.
- **Links.** Internal links jump to the page of their destination (instantly), web links (http, https,
  mailto) open in a new tab with `rel="noopener noreferrer"`; other links are ignored.
- **Contents and search.** The outline is the contents (drawer on wide screens, full-height sheet on
  phones, with page numbers) and gives the chapter ticks on the progress track (top level entries, or two
  levels when there are fewer than two). The title bar shows the current chapter. Search runs over the text of
  all pages, four at a time, cancellable, results grouped by page (at most 500); a picked result opens the
  page and marks the occurrences, the picked one stronger. Matches are found across line ends but not
  across the reading order of columns, and ligatures or hyphenation follow what PDF.js extracts.
- **Phone.** The manga phone layout with the bottom bar `Contents`, `Search`, `Pages`, `View`; the pages
  grid and the scrub bubble show thumbnails rendered by PDF.js (small, only when no page is waiting).
- **Progress.** The locator is the first page of the spread as a string, the percent is the last page of
  the spread divided by the number of pages, as in the comic reader.
- **CSP.** The worker is a bundled asset (`worker-src 'self'`), PDF.js data (CMaps, standard fonts, the
  JavaScript fallbacks of the JBIG2 and JPEG 2000 decoders) is served from `/pdfjs/`. The CSP stays as it is,
  so PDF.js runs with `isEvalSupported: false` and `useWasm: false` (WebAssembly would need
  `'wasm-unsafe-eval'`): images use the slower JavaScript decoders, ICC based colours fall back to their
  alternate colour space. PDF scripts and forms are not run. Password protected files are not supported.

## Open

- Phone landscape is not drawn yet.
- Freely selected passages and highlights without a note are not supported yet; a passage is the word,
  sentence or paragraph around a picked word. PDF and comics have notes on pages only.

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
| `PUT /books/{id}/read` | Body `{"read"}`; marks the book read or unread and answers with the new progress (or `null`). |
| `PUT /series/{id}/read` | Body `{"read"}`; the same for every volume the user sees. Answers `{"changed", "previous"}`: `previous` holds the earlier state of exactly the changed volumes as `{"book_id", "locator", "percent", "completed"}` (empty locator and percent 0 without any). |
| `PUT /progress/restore` | Body `{"items": [...]}` with states like those in `previous` (1 to 5000): puts them back in one transaction, with `updated_at` now so that the Kobo sync sends them. Books the user cannot see are skipped; an item without progress leaves no progress. Answers 204. |
| `GET /reader/settings?book={id}` | `{"type", "series_id", "type_settings", "series_settings", "book_settings"}`; the client merges defaults < type < series < book. |
| `GET /reader/settings` | `{"books", "manga", "comics"}` type settings. |
| `PUT /reader/settings/{scope}` | Body is a JSON object of at most 16 KB. Scopes: `type:books`, `type:manga`, `type:comics`, `series:<id>`, `book:<id>`. |
| `DELETE /reader/settings/{scope}` | Removes an override. |

### Marks

Bookmarks and notes are private: each user only sees and changes the own ones. A mark is

```json
{"id": "<UUID made by the client>", "kind": "bookmark", "locator": "12", "percent": 0.42,
 "label": "", "quote": "", "text": "", "created_at": "2026-05-01 08:15:00", "updated_at": "2026-05-01 08:15:00"}
```

`kind` is `bookmark` or `note`; `locator` is the page number (comics, PDF) or an EPUB CFI (a range CFI for a
note on a passage); `label` is the chapter name, `quote` the marked passage, `text` the note. Times are UTC, as
for the progress.

| Endpoint | Description |
|---|---|
| `GET /books/{id}/marks` | `{"marks": [...]}`, ordered by percent, creation time and id. |
| `PUT /books/{id}/marks/{markId}` | Creates or replaces a mark (idempotent, 204). Body `{"kind", "locator", "percent", "label"?, "quote"?, "text"?, "updated_at"?}`. |
| `DELETE /books/{id}/marks/{markId}` | 204, also when the mark does not exist. |

Limits: `markId` is 36 characters of hex digits and dashes, locator 1 byte to 2 KB, percent 0..1, label at most
500 bytes, quote 8000, text 20000. A note needs a text, a bookmark has none. A user can keep 5000 marks per book.
409: a new mark beyond that limit, an id already used by a mark in another book, or a change of `kind`.

`updated_at` (RFC 3339) works as for the progress: with it an older change does not replace a newer one and a
time in the future is clamped to now; without it the change is of now and always wins. `created_at` is set when
the mark is first stored and then stays. Deleting a book or a user deletes the marks. See
[offline.md](offline.md#bookmarks-and-notes-sync) for offline changes.

Caching: open CBZ files are kept in a small LRU (8 archives). Page dimensions of every comic
archive, and the extracted page images of CBR and CB7 files (which cannot be read page by page), are
cached under `<data>/cache/pages/<book id>/`, keyed by file size and mtime. The cache is limited to
2 GiB; the least recently used books are removed first. Page thumbnails are stored in `thumbs/` inside the
same folder (for CBZ as well) and are deleted with it when the file changes; they count towards the limit.

## Frontend notes: book engine (EPUB, MOBI, AZW3)

`web/src/reader/book/` renders reflowable books with foliate-js (vendored, with two small marked patches in the paginator, under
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
- Position is saved as the CFI of the start of the visible range plus the progress at the end of the page (in the
  Scroll view: at the end of the visible part; the end of a section counts fully).
- Saving the position (all readers): debounced while reading, at once when the page is hidden or the
  reader is left. A position that cannot be sent (offline, server unreachable) is kept on the device and
  sent later with the time it was read at; the server keeps the newer of two readings. See
  [offline.md](offline.md#reading-progress-sync).
- A book that is not being read yet (no progress, 0 percent or completed) is saved only after it was open for a
  minute in this reader session (`readingTime.ts`); until then the position is neither sent nor stored. Only time
  with the page visible counts, except that a position reported while it is hidden (read aloud with the screen off)
  counts the time up to it. A book already started is saved at once.
- Not done yet: footnote popups, fixed layout EPUB (shows a message and the download link).

## Frontend notes: read aloud

`web/src/reader/book/speech/` (text books only):

- **Sentences** (`sentences.ts`): a section's text, block by block, cut with the segmenter and abbreviation rules of
  `marks/passage.ts`; pieces over 220 characters are cut again, because some browser voices stop after about 15 s. A
  sentence is addressed by (section, index), since every paginator slot has its own copy of the document. Sentences of
  one block are also grouped into passages, which the server's voices speak in one clip (see
  [speech](speech.md#in-the-reader)).
- **Language** (`language.ts`): books often carry the `lang` of a template, so a block's language that differs from the
  book's is believed only if its function words bear it out.
- **Voices** (`backend.ts`, `server.ts`): one small interface with two implementations, the Web Speech API and the
  server's [voice service](speech.md); the voice id (`server:…`) says which one speaks. The button shows when either
  has something for the book. Server audio is played by one audio element and the next two passages are fetched
  ahead. Where the device lists no voice for the language, "Device default" stands beside the server voices. Media keys and the lock screen work through `mediaSession.ts`.
- **Player** (`player.ts`): no DOM, no React. Pause cancels and resume speaks the sentence again (`pause()` is broken
  on Android); a run number discards events of cancelled utterances; a voice that has not started after 5 s (60 s for a
  server voice) is an error. Choosing another voice after an error starts reading.
- **Following** (`useSpeech.ts`): the controller tells whether a place is on the spread shown or on the one the next
  paginator holds (normal page turn) or elsewhere (jump). A sentence running over the page break turns the page at the
  first word boundary on the next page; voices without boundary events turn with the next sentence. A turn or jump by
  the reader restarts at the first sentence of the new page.
- The highlight is drawn into foliate's overlay (key `speech`), so the document and its CFIs stay the same. Speed and
  voice (per language) are in `localStorage` (`tsundoku.reader.speech`). Every sentence counts as input for
  `keepAwake.ts`.

## Frontend notes: scrolled progress and full screen

- **Progress strip** (`ScrollProgress.tsx`): scrolled books and webtoons end 24 px above the foot of the stage and
  the strip takes that room. It writes to the DOM from a subscription, so nothing re-renders per scroll event. Books
  subscribe to `BookController.onScrollFraction`, fed by the paginator's `scroll` events (the same number as the
  debounced relocation); webtoons measure the bottom edge of the view against the column height.
- **Full screen** (`fullscreen.ts`): the Fullscreen API on the document element (prefixed fallback for older iPadOS).
  The choice is kept in `localStorage` and changed only by the button or `F`. Opening a reader requests it again, once
  more on the first tap or key if the browser refuses; closing the reader leaves it. While active, the viewport meta
  has `viewport-fit=cover`.
- **Full screen on phones** (`useFullBleed`: full screen and a shorter screen side below 600 px): the reader gets
  `data-full`. The stage of a book covers the whole screen; comics and PDF pages keep only the side safe areas free.
  Book text starts `max(28px, safe top + 12px)` below the top and ends `safe bottom + 40px` above the foot (two columns
  keep the larger side inset on both sides; the scrolled view insets its box by the safe areas). Foliate has one margin
  for top and bottom, so the paginator element gets the smaller one and is moved for the difference. Ribbon and note
  marker reach below the cutout. Safe areas are read from a probe element padded with `env()`. Desktop, tablet and
  windowed layouts are unchanged.

## Frontend notes: keeping the screen on

`keepAwake.ts` (`useKeepAwake`, all readers, in and out of full screen, no setting):

- **Screen Wake Lock API** (`navigator.wakeLock`), only in secure contexts. The lock is taken again when the page becomes
  visible; one that was refused or taken away is asked for again on the next tap or key.
- **Idle guard:** after 15 minutes without input the lock is released, and the next input takes it again. Events of the
  book iframes do not reach the window, so the book controller passes each section document to `watchInput`.
- **Android app:** if `window.TsundokuApp` exists, the page also posts `{"type":"awake","on":true}` (when the reader opens,
  becomes visible again or gets input after the idle time) and `{"type":"awake","on":false}` (reader closed, idle time
  over), as JSON strings, whether or not the Wake Lock API works. App versions that do not know the message ignore it.

## Night light

`night/` (all engines): darker than the system's lowest brightness, and warmer. A web page cannot set the screen brightness, so it paints over the picture. No CSS filter.

- **Button and panel.** A moon in the top bar (wide layouts) or **Night** in the toolbar (phone layouts). `Chrome` renders the panel, under the top bar or above the bottom bar; it is not modal. Hiding the bars or opening another panel closes it; back and `Esc` close it first. Switch, *Darker* (0 to 90 %), *Warmer* (0 to 100 %), schedule.
- **Layers.** With the light left `k = 1 - dim`, menus and dialogs keep `ui = max(floor, k)` (floor 0.6 in dark app mode, 0.35 in light mode). `.reader::after` (z-index 9, below the bars) shades the page by `1 - k / ui`; a fixed layer above everything multiplies by `ui`, tinted when warm. Both have `pointer-events: none`. The `theme-color` meta tag is dimmed by `k` while the reader is open (`setBarShade`); the Android app 1.x colours are not touched.
- **Fades.** 250 ms by hand, none while a slider or swipe moves, 30 s when the schedule switches during reading, none with reduced motion.
- **Edge swipe** (`useEdgeSwipe`, touch and pen): starts within the left 64 px (at most 15 % of the width), below the top 40 px, and counts if the first 8 px are mostly vertical and come within 450 ms. About 300 px cover the whole range; the first 16 px do nothing. It only listens, the page turner ignores vertical drags itself. Not in webtoons, the book scroll view, fit-width scrolling, the progress strip, on buttons, while zoomed or in PDF text selection; a second finger ends it. 0 % switches off and keeps the previous value.
- **Storage.** Per device in `localStorage` (`tsundoku.reader.night`).
- **Schedule.** With *By time*, the light is on from *from* to *to* (may cross midnight, local time). A switch by hand holds until the next of these two times. Equal times mean no schedule. Switching the schedule off leaves the light as it is.

## Frontend notes: bookmarks and notes

`web/src/reader/marks/` is shared by the three engines; the data comes from `useMarks.ts` (see [Marks](#marks)).

- **Which page a mark is on.** Comics and PDF compare page numbers. In text books the controller resolves the CFI
  to a range in the loaded section and asks which column shows its start, so a mark is on exactly one page at every
  font size. A locator that no longer resolves falls back to the percentage.
- **Drawing.** Passages are drawn into foliate's overlay above the text under `mark:` keys, next to word hints and
  search hits; the document, and with it every CFI, stays the same. A click on a highlight is found by geometry.
- **Ribbon and marker** (`PageCorner`) belong to the page element and turn with it, also on the back of a curling
  sheet. In one-column books the see-through back shows no ribbon. The ribbon hangs at the outer top corner and waits
  behind the edge while the top bar covers it. Webtoons and scrolled books have only the marker.
- **Dialog** (`NoteEditor`): a card at the passage, a bottom sheet above the keyboard on phones. Back and Escape close
  it; unsaved text is asked about first.
- **Deleting** is immediate; Undo (6 s) writes the same mark again.
