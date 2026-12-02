# foliate-js (vendored)

Source: https://github.com/johnfactotum/foliate-js, commit 78914aef4466eb960965702401634c2cb348e9b1
(2026-05-01), MIT licence (see LICENSE). The files are unmodified copies except for one patch in `paginator.js` (marked `tsundoku patch`): the paginator measures
its own size from layout instead of `getBoundingClientRect()`, so a paginator inside a transformed element (the back of a
curling sheet) lays out its text exactly as on the flat page.

Only what the reflowable book reader needs is included: the EPUB and MOBI/AZW3 parsers, the CFI
code, the paginator, progress/search helpers, the overlayer and the bundled zip.js and fflate.
`view.js`, the fixed-layout renderer, PDF, comics, FB2, TTS, dictionaries and OPDS are left out;
`src/reader/book/open.ts` replaces the part of `view.js` that opens a file.

To update: copy the same files from a newer commit and adjust the commit above.
