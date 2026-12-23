# Reader settings

Fonts, colours, margins, reading direction: the reader adapts to you. This page lists every setting and explains where a setting applies.

## Opening the settings

1. Open a book, then show the bars (tap the middle of the page or press `M`).
2. Choose **Display settings** in the top bar. On a phone, choose **Display** (books) or **View** (comics and manga) in the bottom bar.

On a wide screen the settings open in a side panel, and the page changes live while you adjust them. On a phone they open as a bottom sheet at half height, so the page stays visible above. Scroll down, or drag the handle up, for the rest of the settings; scrolling grows the sheet to full height.

Changes are saved automatically to your account and apply on all your devices.

## Where a setting applies

Every setting group starts with **Applies to**. It decides how far your change reaches:

| Choice (books) | Choice (manga and comics) | Reaches |
| --- | --- | --- |
| **All books** | **All manga** or **All comics** | Every book of that kind |
| **This series** | **This series** | Every volume of the current series |
| **Only this book** | **This volume** | Only the book you are reading |

The most specific choice wins. A setting for **Only this book** beats one for **This series**, which beats one for **All books**. Without any of them, the defaults apply. The series choice only appears for a book that belongs to a series. For a PDF, the last choice is labelled **Only this book**.

Settings for books, manga and comics are kept separately, because they differ. The kind is that of the library the book is in.

Some examples:

- Set a larger font for **All books**, and keep a small one for one dense reference book with **Only this book**.
- Read one series left to right with **This series**, while the rest of your manga stays right to left.

If a choice already has its own values, **Remove this override** deletes them again, so the book falls back to the broader choice. For **All books** and **All manga** the link reads **Back to the defaults**.

When you change a setting at a broad choice, more specific overrides of the same setting are dropped, so the change is not hidden.

## Books

For EPUB, MOBI and AZW3. The settings appear in this order.

| Setting | Options |
| --- | --- |
| **Font** | Newsreader (default), Literata, EB Garamond, Crimson Pro, Libre Baskerville, Source Serif 4, Lora, Merriweather, Spectral, Atkinson Hyperlegible, Lexend, Inter, or **As in the book** (the book's own font) |
| **Size** | Six steps from small to large (15, 17, 19, 21, 24 and 27 px); the third step, 19 px, is the default. Use the slider. |
| **Dark mode** | Swaps the paper and background colours for matching dark ones. |
| **Paper** | **Light**, **Cream**, **Sepia**, **Sage**, **Rosé**, **Sky**, **Lavender** or a **Custom colour** |
| **Background** | The colour around the page: **Automatic (follows the theme)**, **Linen**, **Warm grey**, **Sand**, **Sage**, **Rosé**, **Sky**, **Lavender**, **Light oak** or a **Custom colour** |
| **Text colour** | **Automatic (follows the paper)**, **Black**, **Graphite**, **Brown**, **Navy**, **Forest**, **Wine**, **Chalk** or a **Custom colour** |
| **Line spacing** | **Tight**, **Normal**, **Wide** |
| **Margins** | **Narrow**, **Normal**, **Wide** |
| **View** | **Pages** or **Scroll** |
| **Columns** | **Automatic**, **One** or **Two** (wide screens, in the **Pages** view). Narrow screens always show one column. |
| **Page turning** | See [Page turning](#page-turning) |
| **Status line** | What is shown at the foot of the page: **Page**, **Percent**, **Time left** or **Off**. In the **Scroll** view it is a slim bar with the percentage or the time left below the text; **Off** hides it. |
| **Hint at the gutter** | Draws the spine and page edges of a book (when two columns are shown) |
| **Justified text** | An even right edge, like in print (on by default) |
| **Hyphenation** | Splits long words at the line end (on by default) |
| **Word hints** | Short explanations above rare words, with a **Hint level** from **Few** to **Many**. See [Dictionary](dictionary.md#word-hints). |

For **Custom colour**, a colour picker opens: choose the shade, the hue or type a hex value, then **Done**. Colours you used recently are offered under **Recent**.

On a phone the half-height sheet shows font, size, dark mode, paper and background first; scrolling down reaches the rest.

## Manga and comics

For CBZ, CBR and CB7, and for PDFs (with the differences below).

| Setting | Options |
| --- | --- |
| **Reading direction** | **Right to left**, **Left to right** or **Vertical** (webtoon). On a phone the tiles are named **Manga** (from the right), **Comic** (from the left) and **Webtoon** (from the top). Manga defaults to right to left unless you change it. |
| **Pages** | **Single**, **Double** or **Automatic**. Automatic shows two pages on wide screens in landscape. |
| **Show cover alone** | Keeps the first page by itself, so the rest pair up like in a printed volume (on by default; not available with **Single**). |
| **Fit** | **Height** or **Width**: what the page is fitted to on wide screens. |
| **Page turning** | See [Page turning](#page-turning) |
| **Background** | **Black**, **Grey** or **Paper** |
| **Hint at the gutter** | A soft shadow at the spine between two pages |
| **Page numbers** | Our own number under each page (on by default) |
| **Two-page art in portrait** | Phone only: **Together** shows a double-page artwork whole and scaled down, **Separate** splits it into its two halves. |

![Reader settings for a comic](../screenshots/reader-comic-paper.png)

With **Vertical** reading the pages are stacked without gaps and you scroll. The settings for pages, fit, page turning, cover and spine are then hidden. A slim bar with the percentage below the pages fills as you scroll.

On a phone the **View** sheet has the reading direction, **Two-page art in portrait**, page turning and background; the others apply on wide screens.

Zooming is a gesture, not a setting. See [Reading](reading.md#zooming-on-a-phone).

### PDFs

A PDF uses the page settings above, with these differences:

- There is no **Vertical** direction, only **Right to left** and **Left to right**.
- **Page numbers** are off by default, because many PDFs print their own.
- In a book library a PDF is shown on paper and reads left to right by default.

## Page turning

| Option | What it does |
| --- | --- |
| **Automatic** | Page curl for spreads or two columns, slide for single pages or one column. On a phone: slide. |
| **Page curl** | A turning page: grab a corner and drag, the fold follows your finger. Let go past the middle, or flick, to complete it. A tap turns the page in a short arc. |
| **Slide** | The page slides sideways. On a phone it follows your finger, and snaps back if you let go too early. |
| **Off** | The next page appears at once. |

Wide double-page artwork on a phone always slides.

## Next

Continue with [Dictionary](dictionary.md). The [reader design](../reader.md) describes the settings from the developer's side.
