# Phone layout (home and library)

How the home page and the library look on a phone (portrait, about 390 px wide). The layout and
tokens are the same as on larger screens; only the arrangement changes. The reader on the phone is
described in [reader.md](reader.md). Drafts: design canvas, page "Bibliothek", "Startseite und
Bibliothek auf dem Handy".

## Navigation

- A tab bar at the bottom with **Start**, **Library** and **Requests** (icon and label), so
  everything is within thumb reach. It respects the bottom safe area.
- The top bar shows the logo on Start and the page title elsewhere, plus search and the account
  button. Inside a series it shows a back button ("Library") instead.
- Tapping the Library tab while a series is open returns to the shelves.
- Switching tabs fades the content in from below (about 240 ms). Opening a series slides it in
  from the right (about 300 ms); going back slides the shelves in from the left.

## Home

One column, in the same order as on larger screens: first the main column, then the side cards.
A section with nothing to show is left out.

1. Greeting with a one-line summary and the **Customise** button, which opens a bottom sheet.
2. **Continue reading** and **Up next**: cards below each other, each with cover, title, author and
   series, plus a progress bar or the volume number.
3. **New on the shelf** and **More by** an author: one row of covers on a shelf board, as many as fit.
4. **Almost complete** (librarians and admins): compact cards below each other.
5. Side cards: **Pulled from the pile**, **On the way**, **Coming soon**, **New in your series** and
   **Your reading year**.

## Library

- First row: the media types **All / Books / Manga / Comics** as four equal-width buttons across
  the full width, so no label is cut off.
- Second row: the number of series and single volumes for the selected type on the left, the view
  switch **Shelf / Grid / List** (icons) on the right.
- **Shelf** view: with **All**, one shelf per type, and each shelf scrolls sideways on its own. With
  one type picked, its items wrap onto as many shelf boards as needed to fill the screen, with no
  sideways scrolling. Series stand as
  bundles of spines (up to five, the last one shows "+n"), single volumes stand face out. Below
  each item a small tag shows its state (new, read, volume and percent) and a progress line while
  reading.
- **Grid** view: three columns of covers; series show their volume count as a badge.
- **List** view: rows with a small cover, title, author and state.
- Tapping a series opens the series view.

## Series

- Header: cover, type, title, authors, volume count and how many are read, plus one button
  (Continue · vol. n, Read · vol. n, or Read again).
- Volumes stand face out on shelf boards, four per row, with the volume number as a badge, a
  progress bar on the volume being read and a check mark on read ones.

## Requests

Search field, the type switch (All / Books / Manga / Comics) and a full-width search button, then
the tabs **Open / Needs approval / Done**. Each request is a card: cover, title, meta line, status chip
with a detail line, and one row of actions (a main button and one small icon button). Admins reach the
download settings with the icon button next to the title.
