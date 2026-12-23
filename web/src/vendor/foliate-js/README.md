# foliate-js (vendored)

Source: https://github.com/johnfactotum/foliate-js, commit 78914aef4466eb960965702401634c2cb348e9b1
(2026-05-01), MIT licence (see LICENSE). The files are unmodified copies except for three patches in `paginator.js` (marked `tsundoku patch`). (1) The paginator measures
its own size from layout instead of `getBoundingClientRect()`, so a paginator inside a transformed element (the back of a
curling sheet) lays out its text exactly as on the flat page. (2) The `top-inset` attribute (px, default 0) adds padding above the text
of every column and section, so that word hints above the first line are not clipped. (3) In scrolled mode the scroll
after anchoring is only ignored while the position is still the anchored one, so that the reader's first scroll in a chapter
is not swallowed and the reading position is saved.

Only what the reflowable book reader needs is included: the EPUB and MOBI/AZW3 parsers, the CFI
code, the paginator, progress/search helpers, the overlayer and the bundled zip.js and fflate.
`view.js`, the fixed-layout renderer, PDF, comics, FB2, TTS, dictionaries and OPDS are left out;
`src/reader/book/open.ts` replaces the part of `view.js` that opens a file.

To update: copy the same files from a newer commit and adjust the commit above.
