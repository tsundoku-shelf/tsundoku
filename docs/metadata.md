# Automatic metadata

Tsundoku can fill in summaries, genres, authors, covers and more from online **metadata providers**.
This page describes the machinery all providers share. Providers themselves (Open Library, Deutsche
Nationalbibliothek, Google Books, Hardcover, ISBNdb, Wikipedia, AniList, MangaDex, MangaUpdates, ComicVine, Metron,
and the web page providers Goodreads, Thalia, Bücherserien.de, Amazon and Kobo) are all there, see the tables below. Metadata is written to the **database**; in *managed* libraries it is also written back into the files, see "Writing metadata to files".

Everything that needs the network runs in background jobs. Requests to the HTTP API never wait for a
provider, so the web UI stays fast however large the library is.

## Series pictures

The picture of a series (the wide "banner" behind the series page header and on the shelf spines) has four sources, best
first: an upload or a choice from the provider offers (see below), a picture file in the series folder (`banner.*`,
`fanart.*`, `background.*`), a provider (AniList `bannerImage`, else Kitsu `coverImage`) and, in manga and comic
libraries, a band cut from a cover. Scans and metadata refreshes only replace a picture by a better source. See
"Series pictures" in scanning.md.

**AniList banners come from the anime adaptation.** Most AniList manga entries have no `bannerImage`; their anime
adaptations do. When the matched manga has none, the series record takes the banner of its related media (relations
ADAPTATION, ALTERNATIVE, SOURCE, PARENT, SEQUEL, PREQUEL; anime and manga), adaptations first, then the main TV series
before movies and OVAs. The picker lists the entry's own banner and each related banner as its own offer, titled with
where it comes from (e.g. "Attack on Titan (Anime, TV)"), at most 10, without repeated pictures. If the series is matched
with AniList, that entry is fetched by its stored ID and listed first as "matched"; then come the title search results
(the original and alternative titles of the series are tried in turn if the title finds nothing).

**Choosing a picture from the providers.** In the edit dialog, "Search providers" lists the pictures the enabled providers
offer for the series: the picture of the entry the series is matched with (if any), plus the pictures of the entries the
series title finds (or the text typed into the search field). AniList and Kitsu implement `metadata.BannerLister` for
this; a provider with a stored match and series search that has no such interface contributes the `BannerURL` of its
series record. Each offer shows provider, size and the title of the entry. The picture is shown through the server
(`CSP` only allows images from our own origin), never loaded by the browser from the provider. Offers whose picture
cannot be fetched are left out.

A chosen picture is stored like an upload: source `upload`, never replaced by scans or refreshes, written as `banner.jpg`
into the folder of a managed library with write-back, and its focal point is recomputed. Another choice, an upload or
"Remove picture" replaces it.

Endpoints (librarian or admin with access to the library; reader 403, no login 401):

- `GET /api/v1/series/{id}/banner/candidates?q=` answers `{"items": [{provider, provider_name, external_id, title, url,
  token, width, height, matched}]}`; `q` defaults to the series title.
- `GET /api/v1/series/{id}/banner/candidate-image?provider=&token=` serves an offered picture (cached, ETag).
- `POST /api/v1/series/{id}/banner/choose` with `{"provider": "...", "token": "..."}` stores it and answers with the
  entry of the editor.

The token is the only thing the client sends back: the server remembers the address of every offer for 30 minutes
(per series and provider), so only addresses a provider itself named can be fetched, and not arbitrary URLs. After a
restart or when the offer is older, choosing answers 400 and the dialog searches again. Downloads use the image fetcher
that also serves cover search: public hosts only (no private addresses), redirects checked, at most 10 MiB, only JPEG,
PNG or WebP, cached for a week.

## Providers

A provider has an ID (`anilist`, `openlibrary`, ...), the media types it serves (book, manga, comic),
whether it needs credentials (an API key), and capabilities: series search, book/volume search, lookup
by ISBN, per-volume covers. Admins configure each provider:

- **enabled**: providers that need no key start enabled (Open Library, Deutsche Nationalbibliothek);
  the others stay off, including Google Books (see below). A provider that needs credentials cannot be enabled before they
  are set. Once an admin has switched a provider, that choice sticks.
- **credentials**: stored encrypted with the key in the data folder (`secret.key`, see
  `internal/secrets`), bound to the provider. The API never returns them, only `credentials_set`.
  Most providers take one API key. A provider can declare several fields (`credential_fields`): Metron
  needs a user name and a password, the admin page shows both inputs, and the credentials are stored
  as the JSON object `{"username": "...", "password": "..."}`.
- **settings**: rate limit and cache overrides (below) and options of the provider. Options with a
  fixed list of values (MangaDex and Wikipedia `language`, Amazon `domain`, Kobo `store`) are declared by the provider
  (`setting_fields`), shown as selects on the admin page and checked by the server (400 for a value
  that is not listed).
- **priority per media type**: the order in which providers are consulted. Providers not listed come
  last, in registration order.

### Book providers

| Provider | ID | Key | Series | Terms |
|---|---|---|---|---|
| Open Library | `openlibrary` | none | series statement of an edition | data CC0; asks for a User-Agent (sent) and about 1 request/s |
| Apple Books | `applebooks` | none | none | public iTunes Search API (`/search`, `/lookup?isbn=`), about 20 requests/minute; covers (artwork upscaled to 1400 px), title, author and year only, no summaries. Fixtures follow the documented shape and were not captured live |
| Deutsche Nationalbibliothek | `dnb` | none | 490 (series name) and 830/490 with volume, see below | catalogue data CC0; covers only for candidates |
| Google Books | `googlebooks` | optional, strongly recommended; off by default | no | Google APIs / Google Books API terms apply |
| Hardcover | `hardcover` | token, free | search, series, volumes with ISBN | token from hardcover.app/account/api, 60 requests/min, valid a year |
| ISBNdb | `isbndb` | paid key | no | commercial; basic plan 1 request/s; cover links are temporary |
| Goodreads | `goodreads` | none; off by default | **native**: series search through the books' first series, series page with title, description, volume count and volumes with numbers and covers (see "Goodreads series") | reads web pages, see "Web page providers" |
| Bücherserien.de | `buecherserien` | none; off by default | **native**: the best source for **German book series**: series in reading order with German volume titles and years, see "Bücherserien.de" | reads web pages, see "Web page providers"; 1 request per 2 seconds |
| Amazon | `amazon` | none; off by default | "Book 1 of 7 : X" and "(X 1)" in titles | reads web pages, see "Web page providers" |
| Kobo | `kobo` | none; off by default | "Book 1 - X" | reads web pages, see "Web page providers" |
| Thalia | `thalia` | none; off by default | "(X 1)" at the end of the title and the "Band 1" badge; also a manga and comic provider | reads web pages, see "Web page providers" and "Thalia" |

| Wikipedia | `wikipedia` | none; **on by default**, last in the default order | series items of Wikidata with their parts as volumes; see "Wikipedia" | Wikipedia text CC BY-SA 4.0 (attribution kept), Wikidata CC0; about 1 request/s |

Wikipedia is also a manga and comic provider (same row semantics, see "Wikipedia"), and so is Thalia (see "Thalia").

### Manga providers

| Provider | ID | Key | Series | Terms |
|---|---|---|---|---|
| AniList | `anilist` | none | search, titles in several scripts, summary, status, genres, tags (no spoilers), staff, cover; no volumes | non-commercial use under AniList's terms; 90 requests/min nominal, currently 30, so 0.5 requests/s |
| Kitsu | `kitsu` | none | **banner only**: looks a series up by title (and alternative titles) and takes `coverImage` (the wide picture, original size or large) of the entry with the same normalised title; no matching, no fields | public API; 1 request/s; on by default, can be switched off like any provider |
| MangaDex | `mangadex` | none | search, localized summary, tags, status, content rating, links; **a cover for every volume** | free API; descriptive User-Agent (sent), credit MangaDex, no advertising around the content; about 5 requests/s allowed, 2 used |
| MangaUpdates | `mangaupdates` | none | search, titles, summary, genres, voted categories, authors and artists, publishers, year, status text ("12 Volumes (Complete)") | public API; about 1 request/s |
| ComicVine | `comicvine` | free API key (see Comic providers) | manga published in Western editions (for example English volumes): series search, issues as volumes with number, date and cover; last in the default order | see Comic providers |
| Thalia | `thalia` | none; off by default | German editions of volumes; series through the book search (see "Thalia") | reads web pages, see "Web page providers" |

Manga are handled as **volumes**, not chapters. AniList and MangaUpdates only describe the series
(`total_volumes` comes from AniList's volume count and from MangaUpdates' status text); MangaDex adds
the volume covers. MangaDex's description is taken in the language set in the provider's `language`
setting (the library language is not known when a series is fetched), then German, then English; the
volume cover in that language, then German, English, the original language (Japanese), then any.
MangaDex also tells the AniList and MyAnimeList IDs of a series, which are stored as provider IDs.
Age ratings use the ComicInfo words ("Teen", "Mature 17+", "Adults Only 18+"); a "safe" content rating
leaves the field empty.

**Series picture from Kitsu.** After a manga series has been matched, if no matched provider offered a picture (AniList
`bannerImage`), Kitsu is asked, unless the series already has an upload, a picture file in its folder or a picture from
another provider; it replaces a picture made from a cover. Kitsu is queried at most three times per lookup (the title, then
alternative titles from the series and from the matched providers); only an entry whose title equals one of them after
normalising (or differs by romanisation only) counts. A failed lookup costs nothing but the picture. Uploads are never
replaced. Kitsu takes no part in matching or merging, so it does not appear among the providers of the identify dialog. See
"Series pictures" in scanning.md.

Notes from live checks (2026-12-02): AniList answers `"volumes": null` for series that are still
releasing; that sets no `total_volumes` (not 0). Staff roles are "Story", "Art" and "Story & Art"
(both writer and artist); roles with "assistant" ("Art (assistant)") are not credited. MangaDex and
MangaUpdates are protected against browsers, and servers may meet the same: an HTML page ("Browser
verification") or a redirect to mangadex.org from MangaDex, and HTTP 403 from MangaUpdates. These are
**temporary** errors with a clear message (the job is retried later; nothing is cached), never
parse failures or "credentials rejected".

### Comic providers

| Provider | ID | Key | Series | Terms |
|---|---|---|---|---|
| ComicVine | `comicvine` | free API key from comicvine.gamespot.com/api | volume (= series) search, issues with number, title, date and cover, issue details with credits | non-commercial use only, attribute ComicVine; 200 requests per resource and hour |
| Metron | `metron` | free account (user name and password) | series search, issues with number, date and cover, issue details with credits, ISBN, UPC, page count and age rating | data CC-BY-SA, credit Metron and share alike; 30 requests/min and 10,000/day, so 0.4 requests/s |
| Thalia | `thalia` | none; off by default | German editions of volumes; series through the book search (see "Thalia"); after Metron and ComicVine in the default order | reads web pages, see "Web page providers" |

ComicVine also serves manga libraries (translated Western editions). ComicVine's *volume* is a Tsundoku series and its *issue* a book. Both providers are off until
credentials are stored. ComicVine answers HTTP 420 when the hourly quota is used up: the client treats
it like 429, pauses the provider for 10 minutes and puts the job back into the queue. Metron's and
ComicVine's IDs of a series are linked (Metron knows the ComicVine ID).

**Numbers.** Volumes and issues of a series are matched to books by plain number equality. The
scanner turns `v01`, `Vol. 1` and `#001` into 1, and providers' `"1"`, `"01"`, `"001"` and `"1.5"` go
through `metadata.ParseNumber` into 1 and 1.5, so they meet. Numbers that are not plain numbers
(`1AU`, `Annual 1`, `½`) are left out, and only the first entry with a number is used.

Default priority per media type is the order in the tables: manga AniList, MangaDex, MangaUpdates, Kitsu (pictures only), ComicVine (Western editions, last);
comics Metron, ComicVine. Because the first non-empty value wins per field, AniList provides the
series data and MangaDex the covers of the volumes (nobody else has them).

Defaults: 1 request per second (Google Books 2), responses cached 30 days (searches 7 days). The
default priority is Hardcover, DNB, Open Library, Apple Books, Google Books, ISBNdb. Admins set key, switch and
order under **Account menu, Metadata** (`/admin/metadata`), which also shows the queue and can queue a
refresh per library; librarians find "Refresh metadata" in the library view.

**Summaries** from every provider are plain text with paragraphs separated by one blank line (HTML is
converted, list items become `- ` lines); `metadata.PlainText` does this.

**Open Library.** Cover IDs of zero or below (Open Library lists `-1`) are skipped, and descriptions
are read as a plain string or as `{"type": "/type/text", "value": ...}`. A search hit is a work whose
`edition_key` list has editions in any language, so the hit is only turned into an edition (with ISBN,
publisher, page count) if that cannot be wrong: all its editions are in one language, which is the
library's language if that is known, and, when searching for an ISBN, there is only one edition.
Otherwise the work is used, which costs no extra request.

**Deutsche Nationalbibliothek.** The records have no summary (no MARC 520). In `GetBook` (not for
search results) the blurb is fetched from the 856 fields (ind1 4) with `$3` "Inhaltstext" whose `$u`
is `https://services.dnb.de/plus/idn/<IDN>/blurb/` or `https://d-nb.info/<IDN>/04` (the "Inhaltstext"
link of the catalogue; `/34` is accepted as well); links to any other host or path, and the
"Inhaltsverzeichnis" links, are ignored. It is requested through the provider's rate-limited, cached
client. The blurb service sends an HTML fragment, d-nb.info may send a whole page: navigation, header,
footer, scripts and the usual site furniture are dropped before `PlainText` keeps the paragraphs; a PDF
is no text. If it cannot be fetched the book just has no summary. The details sheet of a search
candidate loads the full record through `GET .../metadata/candidate`, so it shows the blurb, while
the search list only has the excerpt.

Covers: the catalogue shows `https://portal.dnb.de/opac/mvb/cover?isbn=<ISBN-13>`, which sometimes
answers a browser check page instead of an image. Search candidates with an ISBN carry this URL, so
the candidate list can show the cover (the image fetcher only accepts real JPEG, PNG or WebP images;
anything else is cached as "no cover" for an hour and the UI shows its placeholder). `GetBook` does
not return a cover URL on purpose: a failed download there would make the merge count DNB as the
cover owner and leave books without any cover. A cover can still be taken from a candidate by hand.
Mapping details:

- 700 fields with `$t` are analytical entries (the original work), not contributors. If 041 `$h`
  says the book is a translation, the first `$t` is the original title.
- Role from the relator code `$4`; without one, from the German role text `$e` (Verfasser,
  Übersetzer, Illustrator ...); a main entry (100) without either is the author.
- Publisher is the first `$b` of the 264 fields with second indicator 1 (any 264, then 260, if
  there is none); page count is read from "335 S." and "4192 Seiten".
- Series: the name comes from 830, 490 ind1=1 (with volume) or 490 ind1=0 (name only, as printed).
  Publishers number their paperback lines too ("Carlsen" 1693, "dtv", "Fischer Taschenbuch"), which
  is not the story's series. A series name is therefore dropped if it equals one of the publishers
  of the record, or one starts with the other ("Carlsen" and "Carlsen Manga"), or it is a known
  paperback line (a short list in `dnb.go`). 830 is preferred to 490 and a name with a volume to one
  without. A real series named like its publisher is lost; other providers may still supply it.

**Google Books.** Without a key all anonymous requests share one daily quota, which is usually used
up (HTTP 429, "Queries per day"). The provider is therefore off by default and a key is strongly
recommended. Even with a key the daily quota can run out: such an answer pauses the provider until
the next day (Pacific midnight, the time the quota is renewed) instead of retrying within seconds,
see "Requests" below.

The fixtures of the provider tests are partly captured from real responses (Open Library and the DNB
on 2026-12-02, with shortened strings; the Google quota answer) and partly written by hand after the
documented formats (all of the manga and comic providers); the test files say which. Field names are
the part to check against the real services.

## Plot summaries and blurbs

A summary has a **kind** (`Common.SummaryKind`, `Fields.SummaryKind`): `plot` says what happens in the
story, `blurb` (also: unset) is the text a publisher or shop prints about the book. Only Wikipedia
delivers plots; every other provider delivers blurbs.

- **Preference.** The global setting `prefer_plot_summaries` (default **on**; admin page "Prefer plot
  summaries", `GET`/`PUT /api/v1/metadata/settings` with `{"prefer_plot_summaries": bool}`, table
  `metadata_settings`) lets the merge take the first provider that has a **plot** summary even if a
  provider with a higher priority has a blurb. Without a plot (the article has no plot section, no
  article was found) the usual priority applies; with the setting off the priority always decides.
  Locked fields and local or manual values still win over every provider. Applies to series and to books.
- **Blurb filter.** `metadata.CleanBlurb(text, lang)` runs on every blurb before the merge (in
  `Common.fields`, so for all providers, the identify dialog's apply and refresh alike). It works on
  sentences and paragraphs of the plain text and removes (German and English):
  - bestseller claims ("SPIEGEL-Bestseller", "Der Nr. 1 ...", "#1 New York Times bestselling author",
    "Millionen (von) Leser*innen", "millions of readers"), "Das Buch zur Serie/zum Film", "Now a major
    motion picture", "Jetzt als ...", "Includes a bonus ...", "Für Fans von ...", "For fans of ...";
  - series boilerplate: "Dies ist der erste/zweite ... Band", "Band 2 der ...-Reihe", "Book 2 of the ...
    series", "Die ...-Serie ist abgeschlossen." and the list that follows "Alle Bände der Serie:" /
    "All the books in the series:" (heading and the title paragraphs up to the next running text);
  - review quotes: a quote in quotation marks followed by a dash and a source ("... " - The Times,
    „...“ – DIE ZEIT, "..." — Kirkus), as paragraph or at the end of a paragraph;
  - ISBN and price lines;
  - shop phrases glued to the text: "(Detailreiche und prachtvoll veredelte) Neugestaltung aller sieben
    Bände", "Ein generationenübergreifender Fantasy-Klassiker" (Thalia).

  It is conservative: it only cuts whole sentences or paragraphs that match a pattern, treats
  abbreviations ("Nr.", "Dr.", initials) as no sentence end, and **returns the original text when
  nothing would be left or more than 70% would go**. `lang` (the language of the metadata, may be
  empty) only switches off the patterns of the other language. Plot summaries are not filtered.

## Wikipedia

Provider `wikipedia`: book, manga and comic; no key; on by default, last in the default order (its
plot still wins, see above). It needs no scraping: it uses the MediaWiki API of the language wiki and
the Wikidata API (`wbgetentities`).

- **Search.** In the wiki of the language: the provider's `language` setting (select: empty, `de`,
  `en`, `fr`, `es`, `it`, `ja`, `pt`, `nl`, `ko`, `zh`), else the library language, else German. The five
  best hits are looked up in Wikidata with one request and accepted only by their `P31`: written
  works (literary work, written work, novel, book, novella, short story, graphic novel, light novel,
  manga, comics) for book search; series (book series, novel series, literary series, manga series,
  comic book series) for series search. Films, TV series, anime series and games are always rejected
  (the first hit for a book is often its film). Manga and comic libraries also accept the other
  group, because a manga has one article, not one per volume. The ID is the **Wikidata item**
  (`Q43361`).
- **Summary.** The plot section of the article (headings, by language: de Handlung, Inhalt,
  Inhaltsangabe, Zusammenfassung ...; en Plot, Plot summary, Synopsis, Summary, Premise; ja あらすじ,
  ストーリー; also fr, es, it, pt, nl, ko, zh) up to the next heading of the same or a higher level;
  sub-headings are dropped, paragraphs kept; cut at a paragraph boundary at 4000 characters (a single
  longer paragraph at a sentence end). If the article of the language has none (or the item has no
  article there) the provider follows the sitelinks of the item to the **English** article. The summary
  kind is `plot`. `GetBook` and `GetSeries` use the `language` setting, else the language of the
  series (the job passes it), else German, then English.
- **Series.** `GetSeries` takes a Wikidata series item: title, authors (P50), first publication year
  (P577, earliest), genres (P136, at most 4), original title (P1476, else the English article title; the
  Japanese one for manga), and the **volume list** from the parts (P527; at most 50): the number is the
  ordinal (P1545) of the P527 statement or, if missing, of the part's own P179 statement that points
  back to the series; only whole numbers; parts that are films and so on are skipped; `total_volumes` is
  the number of accepted parts. The parts are the volumes of the **original work**, and a translated
  edition may split them differently, so the list and `total_volumes` are only delivered when the
  series language is the original language of the work (P407 of the series item, else P364, else
  the parts' P407). If that is unknown or different, Wikipedia gives no volumes and no count; the
  other sources decide. Titles are the labels in the series language only (no English fallback; a part
  without such a label keeps its number and date) and the volumes carry that language. No per-volume summaries are fetched here; `GetBook` of a volume item
  reads that volume's article. A book gets its series name and index from P179.
- **No covers** (the article images are logos and SVG files), no ISBN (work items have none), no
  publisher.
- **Attribution and licence.** Wikipedia text is CC BY-SA 4.0. The provider stores the link to the
  article (`Links`: "Wikipedia" and "Wikidata"), and the edit sheet shows "Source: Wikipedia (CC BY-SA)"
  as the origin of a summary written by Wikipedia (instead of just "Wikipedia"). Wikidata data is CC0.
  A summary of ours that is copied from an article stays under CC BY-SA, which is why the origin is
  kept in `metadata_field_sources` and the link is stored. Requests: about 1 per second, 30 days
  cache, the descriptive Tsundoku User-Agent (as the Wikimedia User-Agent policy asks).
- **Live structure** (captured 2026-12-04): search `list=search&srsearch=` answers
  `query.search[].title`; `prop=extracts&explaintext=1&exsectionformat=wiki` answers
  `query.pages[0].extract` with headings as `== Handlung ==`; `wbgetentities&sites=dewiki&titles=` and
  `&ids=` answer `entities.{Q}.claims|sitelinks|labels`. The tests use trimmed fixtures of those
  answers (Q43361 book, Q8337 series, Q102438 film); other IDs in them are placeholders.

## Goodreads series

Goodreads has real series since the series page was captured (2026-12-04; old-style, server-rendered,
no `__NEXT_DATA__`; data in `data-react-props`). Its capabilities now say `series_search: true`, so
the book-search fallback is no longer used for Goodreads.

- **ID.** What follows `/series/` in the address: `45175-harry-potter` (the slug is optional).
- **Search.** `auto_complete` with the series title, then the pages of the **first 3 books** (at most 4
  requests); the first `bookSeries` of each (the real series first, odd editions after) gives name and
  address; candidates are deduplicated by the series address. Books without a series give none.
- **GetSeries.** `ReactComponents.SeriesHeader`: title without the trailing " Series", description
  (HTML to plain text; kind blurb, so the filter applies), "N primary works" = `total_volumes`.
  `ReactComponents.SeriesList` blocks (several per page, concatenated) with `seriesHeaders`
  ("Book 1") give the volumes: only whole numbers "Book N"; box sets ("Book 1-7") and novellas ("Book
  0.5", "Book 1.5") are skipped, the first entry of a number wins. Volume title = bare title, date =
  publication date as printed (year), pages, cover without the size suffix. Series cover, year and
  author are the first volume's. `FullPagePaginationControls` (`numWorks`, `perPage`): further pages
  `?page=N`, at most 5. Pages without the components are "blocked" errors (see below).
- Still off by default (a web page provider).

## Thalia

Provider `thalia` (book, manga, comic; web page provider; off by default; one request per 3 seconds). Search
`/suche?sq=` (result items `li[data-productpage]` with `dl-product` attributes, the "Band N" badge) and
the product page (`ld+json` Book plus the details table). Only books and e-books are taken
(category starts with `Buch` or `eBook`); audio books, toys, calendars are skipped.

- **Manga and comics.** Volumes are titled "One Piece 113", "Attack on Titan 5", "One Piece - Mangas Bd. 71",
  comics often just "Absolute Batman" with a "Band N" badge. A result can carry several badges ("Band 1",
  "- 18%"); each is read on its own. When the category names Comic or Manga, or the library is a manga or comic
  library, the number at the end of the title ("N", "Bd. N", "Band N", "Vol. N"; a bare number up to three
  digits) gives series and position, and the filler " - Mangas" is dropped. A marked number in the middle counts
  too when ":" or " - " follows ("Absolute Batman Vol. 1: The Zoo"). Without a number in the title the badge
  gives the position and the title is the series. A number in the title wins over the badge.
- **Manga filed as novels.** Many manga are in a category without "Manga" (for example under "Romane &
  Erzählungen/.../Asien"). So in **every** library a number at the end of the title that equals the badge is a
  volume. "Fahrenheit 451" without such a badge is no series in a book library.
- **Box sets** (Sammelschuber, Schuber, Omnibus, "Box 1", box set, ranges such as "Band 1–12" or "Vol. 16-18") never get a
  series or position, whatever the badge says. The general matching may still read a number out of such a title.
- **Series on the product page.** Without "(Series N)" in the title, `GetBook` takes the series from the
  series link ("Aus der Reihe ..."). The number in the title is the position if the text before it is that
  series name. If it only starts with it, it is a spin-off and its own series ("Attack on Titan - No Regrets 2"
  is volume 2 of "Attack on Titan - No Regrets", not of "Attack on Titan").
- **Format and language** of a hit come from the category: `Manga` (a part "Manga"), `Comic` ("Cartoons &
  Comics", and "Comics & Mangas", the shelf of both kinds among the English books) or `E-Book`; German for
  `Buch (dtsch)`, English, French, Spanish or Italian for the part "Englische Bücher", "Französische Bücher",
  "Spanische Bücher" or "Italienische Bücher", else unknown.
- **Search term.** A volume without a title of its own ("Band 3", or just the series title) is searched as
  "Series 3", for books with the first author, for manga and comics without.
- **Default order**: after the specialised sources, directly before Wikipedia.

- **Never the edition.** Thalia shows the *current* edition, which is usually not the library's. So
  `GetBook` fills summary (blurb, filtered), cover (the 2000 px image), authors, translator,
  illustrator, original title, language and **series** (the "(Harry Potter 1)" title suffix, which is
  removed from the title, else the series link) but **not** ISBN, release date, publisher or page count.
- **Cover of search results.** The results link a 200 px thumbnail; the candidate gets the address of the
  full image (`/-/BF2000-2000/`).
- **Exception: ISBN match.** When the book is searched by ISBN, the first hit's product page must show
  that ISBN; then the candidate has it (score 1) and the ID is `A1074644331:<isbn>`. `GetBook` with such an
  ID fills ISBN, date, publisher and pages too (if the page still shows that ISBN). Without a match the
  title and first author are searched and the candidates carry no ISBN.
- Blocked pages (no schema.org Book, no result markers, HTTP 403) pause the provider for an hour and
  are not cached.
- Thalia blocks some networks altogether (seen from a US data centre on 2026-12-23: HTTP 403 "Zugriff geblockt"
  for every page), so the provider may not work on a hosted server.
- The structure of result and product pages, including the manga and comic cases, was read in a desktop
  browser on 2026-12-23.
- Series pages (`/reihe/...`) are deliberately not read: they carry no dates or ISBNs and mix spin-offs into
  the numbering.
- Thalia's `robots.txt` disallows `/suche` for automated clients, and the provider's search uses that page.
  The admin decides whether to switch the provider on (it is off by default).

## Bücherserien.de

Provider `buecherserien` (book; web page provider; off by default; one request per 2 seconds; the normal
Tsundoku User-Agent). A small German site and **the best source for German book series**: the volumes of a
series in reading order with their German titles and years. Two WordPress installs: author pages on the
main site and one page per book under `/de/`. Search uses the WordPress REST endpoints (JSON):
`/wp-json/wp/v2/search` finds author pages, `/de/wp-json/wp/v2/search` book pages ("Author: Title").
Titles are unescaped, "Rezension zu ..." results are skipped. The search is word based; it does not find
series names or long titles.

- **IDs.** Series: `<author slug>#<heading anchor>` (`brandon-sanderson#Alcatraz-Serie_in_der_richtigen_Reihenfolge`);
  book: the slug under `/de/`. Both are checked against the slug charset before a URL is built.
- **Series search** (at most 4 requests, cached): book search with the title (a title of more than three
  words that finds nothing is retried with its first two words); the best hit's book page names its author
  page and its series ("Serie: Alcatraz 1"). Without that, and with a known author, the author search of the main site.
  Then the author page: every section "<Name> in der richtigen Reihenfolge" with an `<ol>` whose name matches
  the title (or the series of the found book) is a candidate; count = number of `<ol>` items, year = first
  volume. "Name (Mistborn-Series)" keeps the German name and has the part in parentheses as alternative title.
  Sections with a `<ul>` only (extras, parts of series by other authors, "Weitere Bücher von ...") are not series.
- **`GetSeries`**: the numbered `<ol>` items are the volumes (position, title, year; notes such as "nicht
  erhältlich" or "noch nicht übersetzt" are dropped from the title, the volume stays). Extras in an `<ul>` are not volumes.
  The summary and cover come from the page of volume 1 if it is linked (one more request): the site's
  "Inhaltsangabe" is a blurb-like text and is stored as a **blurb**, not as a plot. **No status**: the site
  does not say whether a series is finished, so it stays empty.
- **`GetBook`**: title (after "Author: "), author, series and position ("Serie: Alcatraz 1"), publisher,
  pages, date (d.m.yyyy), ISBN, summary ("Inhaltsangabe", until "Zurück zur Autorenseite"), cover
  (250x400, small). The language is German.
- Answers that are not what is expected (search without a JSON list, author page without "in der richtigen
  Reihenfolge", book page without "Infos über das Buch", HTTP 403) pause the provider for an hour and are never cached.

## Web page providers

Goodreads, Thalia, Bücherserien.de, Amazon and Kobo have no usable API. Like Calibre's metadata sources, these providers read
the sites' **web pages**. The admin page marks them with a "Web page" badge and the note "Reads the
website. Off by default; can break when the site changes and may be against the site's terms."
(`Info.Scraper`, `scraper` in the API). Please read that note seriously:

- They are **off by default** and nobody should switch them on without knowing the terms of the site.
  Reading pages automatically is against the conditions of use of all of these sites.
- They **break when the site changes** its pages. The parsers follow the structure of the pages as
  seen in a desktop browser on 2026-12-02 (Goodreads series: 2026-12-04; Thalia: 2026-12-04 and 2026-12-23; Bücherserien.de: 2026-12-09; the tests use trimmed fixtures of exactly that structure).
- They are **slow on purpose**: Goodreads, Thalia and Kobo about one request per 3 seconds, Bücherserien.de one per 2 seconds, Amazon one per
  5 seconds. Responses are cached for 30 days like everywhere else.
- They send a **desktop browser User-Agent** (only these providers; API providers keep the Tsundoku
  one), because the sites serve little but a bot check to unknown clients.
- They never return empty metadata for a page that is not what was expected. A captcha, a sign-in or
  consent page, HTTP 403/503 or a page without the markers of the parser is a **temporary error with
  a clear message** (`scrape.BlockedError`): nothing is cached, the job is queued again later and the
  provider is left alone for the pause (6 hours for Amazon, 1 hour for Goodreads and Kobo), so the
  site is not hammered while it blocks us.

**Goodreads** (`goodreads`). An ISBN is resolved by `/book/isbn/{isbn}` (the redirect to
`/book/show/{id}` carries the ID, so this one answer is not cached), a search uses
`/book/auto_complete?format=json&q=` (the HTML search is a Next.js app and not used), and the details
come from the book page. The page embeds an Apollo cache in `__NEXT_DATA__`; among its many `Book:`
entries the one whose `legacyId` equals the ID is taken, and contributors, series and the work are
resolved through their `__ref`. Mapped: title (the "(Series, #n)" suffix is cut), description (HTML to
plain text), authors with roles (Author, Illustrator becomes artist, Translator, Editor; narrators and
forewords are not credited), the first series with its position (later ones are odd editions of it),
up to 10 genres, cover, publisher, publication date, page count, ISBN-13, language and the original
title (from the work). If the embedded data is missing the schema.org `Book` of the page is the
fallback (title, cover, pages, language, ISBN, authors). The rating is not stored: Tsundoku has no
field for it.

**Amazon** (`amazon`). Setting `domain`: amazon.com (default), .de, .co.uk, .fr, .it, .es, .co.jp,
.ca, .com.au; use amazon.de for German libraries. `Accept-Language` follows the store. A search
(`/s?k=..&i=stripbooks`, by ISBN or title and author) skips sponsored results and box sets; the
product page `/dp/{ASIN}` (the ASIN of a book with an ISBN is its ISBN-10) gives title (series suffix
"(Harry Potter 1)" cut), authors with roles from the byline ("(Autor)", "(Übersetzer)", "(Illustrator)",
"(Author)", "(Translator)" ...), the description, the best cover (`data-old-hires`, else the largest
dynamic image, else the image without its size modifier) and the detail bullets: publisher (the date
in "Carlsen; 37th edition (July 21, 1998)" is used if there is no publication date), publication date
("21. Juli 1998", "July 21, 1998"), language, page count, ISBN-10/13, original title and the series
("Buch 1 von 7 : Harry Potter" / "Book 1 of 7 : Harry Potter", also from the series widgets). The
labels are read in **English and German**; other stores still give title, authors, cover, summary and
ISBN. A captcha page (a form to `validateCaptcha`), HTTP 503, 429 or 403 pause the provider for six
hours. Expect this often from a server: Amazon is the least reliable of the three.

**Kobo** (`kobo`). Setting `store` as "country/language": `us/en` (default), `gb/en`, `ca/en`,
`au/en`, `de/de` (for German libraries), `fr/fr`, `it/it`, `es/es`, `nl/nl`. Kobo lists e-books whose
ISBN differs from the print ISBN, so an ISBN search is not attempted and **Kobo never sets the ISBN**
of a book. The search is by title and first author; the e-book page is read from its `data-testid`
attributes: title, contributors (all as authors, Kobo does not tell the roles), series ("Buch 1 -
Harry Potter" / "Book 1 - Harry Potter"), description, categories, the cover in full size (the
`/353/569/90/` of the thumbnail URL becomes `/1650/2200/100/`), page count, language, publisher and
release date from the details panel (labels in English and German). Study guides ("Lektürehilfe")
are among the results; the matching score sorts them out.

**Edelweiss is not supported (yet).** Its keyword search is an HTML fragment
(`GetTreelineControl.aspx?controlName=/uc/listviews/ListHome.ascx&majorPage=3&keywordString=`) whose
markup nobody has captured, and a parser written without it would be a guess. It also lists mostly new
and upcoming titles, so it would add little for a library of older books.

**Intentionally not supported:**

- **Barnes & Noble**: every page answers HTTP 404 from Germany (geo block), so it is of no use for most
  users and cannot be tested.
- **Fantastic Fiction**: its search endpoint answers 400 without an AWS WAF captcha token, which a
  server cannot get.
- **Big Book Search**: the TLS certificate is invalid and the site is effectively dead.
- **Google Images** (a cover search of Calibre): scraping a search engine is fragile and clearly
  against Google's terms, and the cover sources above already deliver covers.

## Series results

What a series hit shows: the number of volumes, the volume titles, the author, the plot and the
status. The search answer of a provider carries what it has for free; the full record comes from
`GET .../metadata/candidate` (`Service.CandidateDetails`), which the Identify dialog fetches for the top
three hits of providers that are not scrapers (in the background, cached) and for any hit that is
opened. Scrapers load on open only.

| Provider | Count | Volume titles | Author | Plot | Status |
|---|---|---|---|---|---|
| AniList | search | no | search | details | search |
| MangaUpdates | search | no | details | search | search |
| MangaDex | search | numbers only | search | search | search |
| Hardcover | search | details | search | details | only if the search index has `is_completed`, else details |
| ComicVine | search | details | no | search (deck) | no |
| Metron | search | numbers only | no | no | search if the list has it, else details |
| Wikipedia / Wikidata | search (P527) | details | search | details | end date (P582) means `ended`, otherwise empty |
| Goodreads | details | details | search | no | no |

The count in the details is `TotalVolumes`, else the highest whole volume number, else the length of
the list. Status is never guessed from counts; without a signal it stays empty ("unknown"). A series
plot is only taken from the provider's series record: volume entries carry no book ID, so a fallback
to the blurb of volume 1 would cost a search or a scraper request and is not done.

## Manual search and cover search

For a book in a series the manual search keeps the series title and the volume number of the book even when
text was typed. A generic volume label ("Band 1", "Vol. 1", "#1", "第1巻", a bare number; `GenericVolumeLabel`)
is replaced by "Series N" for the providers and never compared with candidate titles. The dialog prefills the
same way (a real book title stays). ComicVine and Metron search by series plus number; the others get the text
"Series N". A candidate without `SeriesIndex` gets its volume number from the title (`TitleVolume`: "#27",
"Vol. 27", "Band 27", "Tome 27", "第27巻", trailing number), so a different number lowers the score (x0.6).

The Identify dialog asks all providers at once (one `GET .../metadata/search` per provider, cached),
merges the hits into one list and sorts it by score as the answers arrive; the provider chips show
progress, hit count or failure and can narrow the list to one provider. The server scores every
candidate with the matcher's scorer against the same query, so scores of different providers compare.
A scraper that is blocked or rate limited only marks its own chip.

The cover search (edit sheet, "Find covers at all providers") works like Calibre's "Download cover":
the same per-provider search with the matcher's query (ISBN first where the entry has one, else title
and author), every hit with a cover becomes a tile with source name and the size of the image
(measured in the browser after loading it through the candidate-cover proxy), largest first, identical
image addresses once. A click stores the cover with `PUT .../cover` (provider and URL). At most six
covers per provider with a score of at least 0.45 are shown.

## Matching

For every series (and for volumes that are not part of a series) Tsundoku looks for the entry at each
enabled provider that serves the library's media type. The search query is built from what the library
knows: title (without volume suffix and bracketed parts), authors, year, language, and the ISBN of the
first volume or of the book itself.

**Existing IDs skip the search.** An ID in `series_provider_ids` (from `<uniqueid type="anilist">` in
`series.nfo`) or `book_provider_ids`, or one confirmed by a person, is used directly.

**Normalization.** Titles are compared in a normalized form: case-insensitive, without diacritics
(`ä ö ü ß` become `ae oe ue ss`, so "Müller" equals "Mueller"; macrons are dropped), without
punctuation, leading/trailing articles (`The Hobbit` = `Hobbit, The`; `der die das ein eine le la ...`),
volume suffixes (`v01`, `Vol. 1`, `Volume 1`, `Band 1`, `Tome 1`, `#1`) and bracketed parts
(`(2019)`, `[Digital]`). Romanized Japanese is compared with the usual long-vowel variants folded
(`Yūsha` = `Yuusha` = `Yusha`). Similarity is the better of Jaro-Winkler and an order-independent word
score (which tolerates typos per word and subtitles). All of this is implemented in Go without
dependencies.

**Score** (0 to 1) rates evidence, not just similarity. The base is the weighted title similarity
(70 %), author overlap (20 %) and year proximity (10 %); signals unknown on either side are left out
and the rest scaled up. Title similarity is the best over the query's title and alternative titles
against the candidate's title and alternative titles. Then:

- **A missing signal confirms nothing.** If no signal besides the title positively matches, the score is
  capped at **0.80** (soft cap `min(s, 0.6 + 0.2 s)`, so the order of title-only hits is kept).
- **Positive signals:** equal ISBN (certain, score 1.0), author overlap of at least half, year within
  one, library volume count within 20 % of the candidate's `series_count` (at least 2), equal publisher
  (normalized: case, punctuation and Verlag/GmbH/AG/Inc/Ltd/LLC/S.A. dropped, equality or containment) or
  an equal ISBN publisher prefix, equal language, equal volume number, and agreement of another provider.
- **Contradictions weigh more than gaps:** known authors with no overlap x0.3 (see Author names below); a novel, light novel or audiobook format in a manga/comic library, or a manga in a
  book library x0.6; a candidate of another series x0.5, and its
  volume number does not count (its series name, from `Series` or the title before "#N"/"Vol. N", is
  below 0.6 similar to the query's series title; with matching authors it counts as a translated series
  name instead; ComicVine issues carry their series); a different volume number (book search) x0.6; more local volumes (or a higher
  volume number) than the candidate's series has x0.8 when the series is ended or the library is more
  than two ahead (a running series may have grown); language mismatch x0.85, unknown candidate language
  x0.95 (see below). A standalone book standing in for a series x0.95. A poor title (< 0.5) is never
  rescued by the rest.
- **Author names** are compared as the library compares them (`library.CompareAuthorNames`): word
  order, case, accents and punctuation are ignored, initials match full given names ("J. K. Rowling" =
  "Joanne K. Rowling") and spelling variants match; names that merely look alike ("Joe Hill" / "Joe
  Hall") do not. Nothing is judged (no reason, no penalty) when the names cannot be compared: one side
  only has placeholders (Unknown, Anonymous, Various, Diverse, n/a, ...), the scripts differ, or one
  side is a single word of a name on the other ("Uderzo" / "Albert Uderzo"). The library's author
  aliases (other spellings and pen names) count like the name itself.
- **Manual search** (Identify and field search): typed text is sent to the provider without the
  library's authors, so that a wrongly filed author does not hide results, but the hits are still scored
  against those authors and their aliases. An author typed into the text (all words of a name of two or
  more) is the wanted one. A field search for authors scores without the library's authors.
- **Local facts in the query:** volume count and highest volume number of the series, publisher (series,
  else most common of its books), the ISBNs of the series' books (an equal ISBN of any volume is certain),
  alternative titles.
- **ISBN hints** (`isbn.go`): the registration group gives a language hint (978-3 de, 978-0/1 en, 978-2
  fr, 978-84 es, 978-88 it, 978-90/94 nl, 978-4 ja, ...). It is a hint only: 978-3 covers Germany, Austria
  and Switzerland. It serves as the candidate's language when it has none, and as the query language of
  an entry without a language (after the usual fallbacks). The publisher prefix uses an embedded range
  table of group 3 only (German registrant lengths); for other groups it is unknown, never "equal".
- **Cross-provider agreement:** when several providers are searched for one entry (automatic matching),
  a candidate that another provider confirms (shared ISBN, or same normalized title with overlapping
  authors) gets one extra positive signal. The manual search asks one provider per request and does not
  use it.
- **Completeness and rank:** each candidate has `completeness` (0 to 1: summary, cover, authors,
  publisher, year, pages, series and position, series count, status, language, ISBNs; a plot summary
  counts more than a blurb where `summary_kind` is known). `rank = score + 0.05 x completeness` only
  orders the hits (server and Identify dialog); the shown score and the auto-apply decision do not use
  it. `reasons` lists per signal (`title`, `series`, `author`, `year`, `isbn`, `language`, `publisher`, `volumes`,
  `volume_number`, `media`, `agreement`) a verdict `match`, `partial` or `mismatch`; unknown signals are
  omitted. The hit rows show them as small chips and the completeness as a label with five segments.

**Language.** The query language is the entry's own, else the most common language of its books; a
manual search falls back to the UI language (`lang` parameter of `.../metadata/search`). If it and the
candidate's `language` (ISO 639-1) are both known and differ, the score is multiplied by 0.85, so the
edition in the right language ranks first and an exact title in another language drops below the
auto-apply threshold, but stays far above unrelated titles. A candidate of unknown language is scaled by
0.95 when the query language is known: it is not certain, so it never shows as 100 % and ranks below a
confirmed match, but a lone exact title is still applied. Without a query language nothing changes. Every hit row in the Identify dialog shows the language as a tag (highlighted when it is the
searched language) and the publisher.

Which providers know the language of a hit: Google Books (`volumeInfo.language`), Open Library (the
`language` list, if it has one entry), DNB (MARC 041/008), ISBNdb (`language`), Bücherserien.de (German),
Metron (US publisher list, English), Thalia (from the category, see "Thalia"). ComicVine has no language field and lists editions of every
country, so it is derived (`metadata.DetectLanguage`): first an explicit phrase in the description
("German language edition of ..."), then the publisher (`metadata.PublisherLanguage`: a list of known
publishers; company forms such as GmbH or Ediciones are weak hints; ambiguous names such as "Panini" or
"Tokyopop" stay empty), then a stopword guess over titles and description (`metadata.GuessLanguage`,
de/en/fr/es/it/nl, needs 8 words). Otherwise it is unknown, never "en" by default. MangaDex, Kitsu,
AniList and MangaUpdates describe the work, not an edition, so they give no language (MangaDex's
`originalLanguage` is the language of the original, not of an edition). Hardcover and Apple Books
searches carry no language either.

| Result | Condition | Status |
|---|---|---|
| applied automatically | best score at least **0.90**, title similarity at least **0.90**, at least one more positive signal, and at least **0.05** ahead of the runner-up; or the only ISBN match | `auto` |
| needs review | best score at least **0.60** but not clearly ahead; the best 5 candidates are stored | `pending` |
| nothing found | best score below **0.60** | `none` |

Further statuses: `confirmed` (a person chose a candidate or entered an ID, or an ID was pinned) and
`rejected` ("none of these"; never searched automatically again, a manual `set` overrides it).
A match is stored per entry **and provider**, so several providers can contribute to one series. The
best 5 candidates (with reasons, summary cut to 300 characters) stay with every decided match, also
`auto`, `confirmed` and `rejected`, for the corpus below.

### Match corpus: export and replay

To measure a change of the scoring on real decisions, export the decided matches and replay them offline:

- Admin API: `GET /api/v1/admin/metadata/match-corpus[?limit=N]`, or on the server
  `tsundoku export-match-corpus [file]` (stdout without a file). The JSON has per case the query the
  matcher builds now, the stored candidates and the label: `confirmed` (a person chose `external_id`, or
  an ID was pinned), `rejected` ("none of these") or `auto` (applied by the matcher, unchecked, not
  measured). Entries confirmed by hand in the Identify dialog carry the candidates of an earlier review
  only; the corpus grows mostly from the review queue and from automatic matches. It contains titles
  and authors of your library: check it before sharing.
- Replay: put the file into `internal/metadata/testdata/match-corpus/` and run
  `go test ./internal/metadata -run TestMatchCorpus -v`. The test logs the auto-apply share, the
  auto-apply error rate, correct at rank 1 and correct in the top 5, and fails if more than 2 % of the
  automatic matches are wrong. A case may set `"expect"` (`auto`, `pending`, `none`) to pin the decision;
  `handmade.json` is a small hand-made corpus (editions, authors, media types, ISBNs, volume counts).

## Series through book search

In book libraries Hardcover, Goodreads, Bücherserien.de and Wikipedia have a native series search. For every other book provider (Open Library,
DNB, Google Books, ISBNdb, Amazon, Kobo, Thalia and others) the registry wraps the provider
(`internal/metadata/seriesfallback.go`), so the series search of the matcher, the identify dialog and
the review queue work with all of them. The capability list then says `series_search: true` and
`series_via_books: true`; the identify dialog shows a short note for such a provider. Thalia is wrapped
for manga and comic libraries too, so it also appears in the request search there; all other manga and comic
providers search series themselves (or, like Kitsu, search neither). Native series
search is unchanged and used where it exists.

- **Search.** One book search with the series title (and authors, year, language), nothing more.
  Results that carry a series name (Goodreads, DNB 490/830, Open Library, Amazon "Book 1 of 7: X",
  Kobo "Buch 1 - X") are grouped by the normalized series name into one candidate per series: title =
  series name; cover, year, authors and summary from the lowest-numbered volume found; volume count
  where a result says it. A result without a series name becomes a candidate for a one-volume series
  titled like the book (`from_book`). At most 10 candidates.
- **IDs.** `series:<name>|book:<book id>` or `book:<book id>` (the name is a hint, cut at 80
  characters). It is stored as the provider ID of the series and confirmed, set by hand and
  refreshed like any other ID.
- **Fetch (`GetSeries`).** One `GetBook` call for the book in the ID. Title = series name (from the ID,
  else the book's own series name) or the book title; authors, genres, publisher, language, year and
  cover from the book. The **summary is the first volume's**, because there is no series-level text;
  the total number of volumes and the volume list are unknown. The external IDs of the book at other
  services are not copied to the series.
- **Scoring.** A series candidate scores like any series by its title. A `from_book` candidate's score
  is multiplied by 0.95, so it is applied automatically only when its title is nearly identical
  (base score of 0.95 or more against the 0.90 limit); otherwise it goes to review.
- **Jobs.** Libraries with such providers get series match jobs. Volumes inside series are still
  matched one by one unless a provider with a native series search is enabled.

## Editing by hand

Librarians and admins can correct metadata in the web UI: **Edit metadata** on a series page, and the
pencil on a volume. Readers see none of it and the server answers 403 to them. Everything below
respects library access and age limits (404 for entries a user may not see).

**Origin of a value.** `metadata_field_sources` has a `kind` column (migration 0009):

| Origin shown | Stored as | Meaning |
|---|---|---|
| a provider name | row, kind `provider` | written by that provider; may be replaced on refresh |
| NFO | row, kind `nfo` | read from `series.nfo` (the scanner records it, per field) |
| Manual | row, kind `manual` | edited in the UI |
| a provider name | row, kind `pick`, column `provider` = the provider | a provider value taken by hand (compare sheet, field search) |
| File, or a provider name | row, kind `keep`, column `provider` = the previous owner or `''` | a provider value declined; the current value stays, also an empty one |
| File | no row (or provider `''`) | read by the scanner from the file, folder or file name |

Only `provider` rows count as "owned by a provider" in the merge; `nfo`, `manual` and no row are all
local, so the precedence rules above are unchanged. `pick` and `keep` (migration 0040) are decisions of
a person: the merge (`MergeInput.Kept`) leaves such a field alone like a locked one, **even when it is
empty**. They are local for everything else (write-back treats a picked cover like a manual one;
the volume editor shows a picked total like a manual one). A `keep` row is shown as the origin of
its previous owner while the field has a value, else as File. **Reset** deletes the row, so providers
may fill the field again; a PATCH edit turns the field into `manual`. The scanner does not record "file" per field
(too costly for books): a non-empty value without a row is shown as File. When a file is read again
it clears the volume's rows; when `series.nfo` is read again it sets the rows of its fields to `nfo`
and replaces the locks with its `<lockedfield>` entries.

**Edit.** Only fields whose value differs from the current one are written, so a form can send
everything. They become `manual` and providers never overwrite them. Clearing a field to empty
makes it replaceable again (use a lock to keep it empty). **Locks** can be set per field (`locked`),
also while empty; a reset keeps the lock. **Reset** removes the value so providers may fill it again
and queues a refresh; a title goes back to the folder or file name and becomes replaceable. Resetting
a cover removes it (a series gets `cover.jpg` of its folder back at the next scan).

**Cover.** An uploaded image (JPEG, PNG or WebP, 10 MiB at most, checked by content) or a candidate's
cover is stored like provider covers and becomes a manual value. Candidate covers shown in the UI
are loaded through our server (`candidate-cover`), because the page's CSP allows images from our own
origin only. They are not fetched through the provider's rate limited page/API client (a result list
would load serially) but by a dedicated image fetcher: own HTTP client (15 s timeout, browser User-Agent),
5 requests/s per host (burst 10), at most 8 downloads at once, 10 MiB at most. Only enabled providers
may ask, only http(s) hosts that do not resolve to private addresses are fetched, and every redirect
hop is checked again. Only JPEG, PNG and WebP are accepted (by content). Images are cached in
`metadata_cache` (pseudo provider `images`, keyed by URL) for 7 days, missing ones (4xx) for 1 hour;
expired rows are deleted by the regular cache cleanup. Simultaneous requests for one URL share a
download. The same fetcher serves the covers of the requests page. A provider whose images need
extra headers can implement `ImageHeaderProvider`.

**Identify.** A live search at one enabled provider (the query defaults to what the matcher uses).
Choosing a candidate opens the compare sheet (see below), which takes the checked fields and records
the match (`apply` with `match: true`). Choosing the match alone (`POST .../match` with `set`) stores it
and queues a high priority refresh; that fills fields that are empty or provider-owned, while values
from files, the NFO or manual edits stay. Every enabled provider of the library's media type is listed,
also for a series (see "Series through book search"); with more than three providers the picker is a
row of chips that scrolls sideways.

**Compare and take (field by field).** After choosing a hit in the Identify dialog, the sheet "Compare
and take" shows each field the provider offers next to the current value, with a checkbox per field.
It uses:

- `GET {p}/proposal?provider=<id>&id=<external_id>` with `p` = `/series/{id}/metadata` or
  `/books/{id}/metadata`. The record is built exactly like the refresh job builds the source of a
  provider (`Service.fetchRecord`: `GetSeries` in the language of the entry, `Fields()` with blurbs
  cleaned), through the provider's cached, rate-limited client. Answer: `provider`, `provider_name`,
  `external_id`, `values` (same keys and JSON shapes as `values` of `GET {p}`, only fields the
  provider has a value for; `cover` is `true` when there is a cover), `summary_kind` (`plot`, `blurb`
  or `""`) and `cover_url` (shown through the candidate-cover proxy).
- `POST {p}/apply` with `{"provider", "external_id", "take": [{"field", "mode"}], "keep": [field], "match"}`.
  Everything is written in one transaction. Each `take` field gets the provider value and the row
  `pick`; `mode` `add` (lists `genres`, `tags`, `alt_titles`, `authors` only) writes the union of the
  current and the new entries (current first, case-insensitive), the default `replace` replaces. `cover`
  downloads the provider cover like `PUT .../cover` with provider and URL and marks it `pick`. Each
  `keep` field gets a `keep` row (previous owner as provider, `''` if empty), unless it holds a value
  from the files, the NFO or a manual edit, or was decided before (`pick`, `keep`): those stay as they
  are. Fields that can be used: the editable ones except `reading_direction` and `number`. A locked
  field in `take` answers 409 and nothing is written; an unknown field, a take and keep of the same
  field, a field the provider has no value for, or an empty request answer 400. With `match: true` the
  match is recorded after that like `Resolve` with action `set` (confirmed, other pending suggestions
  declined, provider ID stored, refresh queued; the refresh fills only fields nobody decided). With
  `match: false` nothing else is recorded and no refresh is queued. Write-back is queued like for an
  edit. The answer is the entry like `GET {p}`.

**Field search.** The magnifier on a field of the edit sheet asks all providers for that one field:
`GET {p}/field-search?field=<field>&q=<text>[&provider=<id>]`. Searchable fields are, for series,
`summary`, `original_title`, `alt_titles`, `publisher`, `year`, `status`, `total_volumes`, `genres`,
`tags`, `authors`, `age_rating`, `language`, and for books `summary`, `publisher`, `release_date`,
`year`, `isbn`, `authors`, `age_rating`, `language` (others: 400). All enabled providers
that can search for the type (or only `provider`) are asked in parallel, each through its rate-limited
client, within 25 s overall; per-provider errors are collected in `failed`. The search and the scoring
are those of the manual search (`searchQuery`, `searchProvider`), so scores are comparable. Per provider
the best three hits with a score of at least 0.5 are fetched in full (`proposal`) and the field is read.
Equal values are grouped: text ignoring case and spacing, numbers by value, lists as case-insensitive
sets, authors by name. Answer: `field`, `current` (`value`, `origin`), `groups` (`value`,
`summary_kind` where a plot summary wins over a blurb, `sources` with provider, external ID, title,
score and language, `providers` = distinct providers, `best_score`, `same_as_current`; sorted by
providers, then best score; at most 10), `asked`, `failed`. A group is taken with `POST {p}/apply`,
`match: false`, `take: [{field}]` and provider and ID of its best source.

**Review queue.** `/library/{id}/review` lists the entries with pending matches, one item per series or book, with its cover next to the
candidates of all providers that suggested something, best first (cover, title, year, people, provider, score as a bar). Actions: confirm the best one,
use another candidate, search manually, edit, or "Not this one" (rejects the suggestions of all providers).
Confirming a candidate settles the entry: the other providers' pending suggestions are dropped. The list loads on demand;
the library header and the metadata settings page link to it with the number waiting.

## Writing metadata to files

Metadata also lives in the files: the OPF inside EPUB, `ComicInfo.xml` inside CBZ, and `series.nfo` /
`author.nfo` in the series and author folders ([NFO format](nfo.md)). This happens **only in libraries
in mode `managed`**; `readonly` libraries are never touched. Admins can switch it off per library (default
on): `PATCH /api/v1/libraries/{id}` with `{"writeback": false}`, or the switch under **Metadata, Write
metadata to files**.

**What is written**

| File | Content |
|---|---|
| EPUB 2 and 3 | OPF edited in place: title (and sort title where the file has none), creators with role and `file-as`, description, publisher, date, language, ISBN, provider IDs (`<dc:identifier opf:scheme="GOODREADS">`; EPUB 3: `<meta property="dcterms:identifier">goodreads:123</meta>`), subjects (genres and tags of the series), series as `calibre:series` / `calibre:series_index` and, in EPUB 3, `belongs-to-collection` with `group-position`. The cover is replaced only if it is a manual or provider value and differs; it keeps the entry (and name) of the existing cover, so the book's own cover page shows it too: the same image type is copied as received, another one is re-encoded into the entry's type (PNG, JPEG at quality 92, GIF). If that is impossible (the entry is WebP or SVG) or the book has no cover, a new `tsundoku-cover.*` entry becomes the manifest cover and `src`/`href`/`xlink:href` references to the old image in the first five spine documents are pointed to it (the old image stays, other pages may use it). Files written by earlier versions, whose manifest cover is such an entry while the first picture page of the spine still shows another image, are repaired the same way (the first two linear spine documents, a page with one image and almost no text) |
| CBZ | `ComicInfo.xml` written or replaced: Title, Series, Number, Count, Volume (manga), Summary, Year/Month/Day, Writer, Penciller, Inker, Colorist, Letterer, CoverArtist, Editor, Translator, Publisher, Genre, Tags, Web (AniList, MangaDex), PageCount (if missing), LanguageISO, Manga (`YesAndRightToLeft`), AgeRating, GTIN (ISBN). Pages and fields we do not manage stay |
| `series.nfo` | series fields, genres, tags, provider IDs as `<uniqueid>`, locked fields as `<lockedfield>`; unknown elements of an existing file are kept. Created only when there is something to say beyond the folder name; series without a folder of their own (`meta:` series) get none |
| `author.nfo` | name, sort name, biography, born, died, website (book libraries, the author folder of the series). Written if it exists or the database has more than the folder name tells. Authors have no provider IDs in the database; existing `<uniqueid>` and unknown elements stay |

**Not written, and why.** CBR (RAR) and CB7 (7z) cannot be rewritten in pure Go; MOBI/AZW and PDF are out of
scope. Their metadata stays in the database (and the series NFO). DRM protected EPUBs (encrypted content,
`rights.xml`) and signed ones (`signatures.xml`) are skipped and logged, as is anything unreadable. Series
and book covers are not written into CBZ files or `cover.jpg`. The EPUB cover is
written in its **original resolution**, never as the 400 px thumbnail: manual uploads and provider
downloads are also kept as received under `covers/original/books/<id>` (the thumbnail stays for the UI);
the original goes away when the cover is reset or replaced, and with the book. A cover without an original
(stored before this existed, or read from the file) is not written; the file keeps its own.

**Additive.** Empty values never remove something from a file, and genres, tags and provider IDs are only
added to. The series NFO is the exception: it mirrors the database (a cleared genre disappears).

**Safety.** Files are written atomically: a temporary file in the same folder, `fsync`, rename. There is no
`.bak`; the rename means open readers keep the old file and a crash leaves either the old or the new one.
EPUBs and CBZs are rewritten with `archive/zip`'s raw copy: every entry but the OPF (or `ComicInfo.xml`) is
copied **byte for byte, without recompression**, in the original order, so `mimetype` stays first and stored.
Permissions and owner are kept, symbolic links are followed. Nothing is written if the file already says
the same (compared by meaning, not text: an HTML description that reads the same stays as it is); then not
even the modification time changes. A file that changes while its copy is prepared is left alone and tried
again later. A missing sort name alone never causes a rewrite, and either series notation (calibre or
EPUB 3) that is already correct is enough.

**When.** A job of kind `writeback` (own workers, 2 at a time, `WritebackWorkers`) is queued after a
refresh or match that changed something, and after a manual edit or cover upload. It runs 30 s
(`WritebackDelay`) after the *last* change of the entry, so a burst of edits is written once; a change while
the job is writing makes it run again. Changing a series also queues its volumes (embedded series name,
genres). One job per entry also holds for write-back jobs: a lookup job replaces a queued write-back (and
queues a write-back itself when it changed something). **Write to files now** (`POST
/api/v1/libraries/{id}/metadata/writeback`, librarian or admin, `409` for read-only libraries or write-back off)
queues every EPUB, CBZ and series folder of the library to run at once; files that already match are not
touched, and a database/file pair that did not change since the last look is skipped without opening the
file (`books.writeback_spec` plus size and modification time).

**Scanner interplay.** After a write the database row gets the new size, modification time and fingerprint
in the same step (the fingerprint is stored before the rename, the rest after), so the scanner does not see
an external change. If it reads the file anyway (a forced scan, a touched file), it computes
`media.Fingerprint` of what it read (metadata and cover). If it equals `books.writeback_fp`, the fingerprint
of what we wrote, the change is our own: the database wins (it may even be newer than the file), only size,
modification time and hash are taken over, and **field origins stay**: a provider value written to the OPF
is still a provider value that a later refresh may replace, a manual one stays manual. Any other content is
an external change as before: the file wins, origins are reset, the fingerprint is cleared. `series.nfo`
works the same with `series.nfo_hash` (SHA-1 of the bytes we wrote); a hand edit changes the hash and is read
as NFO values. If the database is lost, rescanned files and NFOs count as file and NFO values.

## Which value wins (precedence)

Per field, highest first:

1. **Locked fields** are never changed. `<lockedfield>` in `series.nfo` ends up in
   `series_locked_fields` (`book_locked_fields` for volumes).
2. **Values from files, `series.nfo` or manual edits, and decisions taken in the compare sheet or the
   field search** (kinds `pick` and `keep`, also for empty fields). A non-empty value that a provider
   did not write is never overwritten. This includes the title the folder name gave a series.
3. **Providers**, in the configured priority for the media type: the first non-empty value wins per
   field. Lists (genres, tags, alternative titles, authors) are taken whole from that provider.
   Exception: the summary, see "Plot summaries and blurbs" (a plot summary comes first).

Who wrote a value is recorded in `metadata_field_sources` (entry, field, provider). A field with a
value and **no row there is treated as local**. Only fields with a row can be replaced on refresh,
which is how a provider that moves up in the priority list takes over. When the scanner reads a
changed file or `series.nfo`, it deletes the rows of the fields it sets, so those values become local
again, and marks the entry for a new lookup. Fields: `title`, `sort_title`, `original_title`,
`alt_titles`, `summary`, `publisher`, `release_date`, `year`, `language`, `genres`, `tags`,
`age_rating`, `status`, `total_volumes`, `authors`, `cover`, `isbn`, `number`.

The page count is not a metadata field: it is read from the file (see
[Page count](scanning.md#page-count)) and cannot be edited, locked, picked or searched. The page count a
provider reports is only shown on search hits and used to recognise the edition.

Series metadata can list volumes. Volumes of the series are matched by number and get ISBN, release
date and cover under the same rules.

**Covers** are downloaded through the provider's rate-limited client, scaled to the usual thumbnail
size and stored next to the others in `covers/`. A cover is only fetched if the entry has none (a
series counts as having one if a volume has a cover), and not again while the URL is unchanged.

## Requests: rate limits, retries, cache

All providers use one HTTP client wrapper:

- **Rate limit**: a token bucket per provider, shared by all workers. Defaults come from the provider;
  admins can override `rate_per_second` and `burst` in the provider's settings.
- **429 / 503**: `Retry-After` (seconds or date) is honored; all requests of that provider wait. If
  the wait is longer than 30 seconds the job is put back into the queue for that time instead of
  blocking a worker, and the provider is left out of other jobs for that time (the same goes for a
  provider that was told to wait long by `Client.Classify`, see "For provider authors"). Requests
  made while such a long pause is on fail at once instead of sleeping. Other temporary errors (5xx, network) are retried with exponential backoff and
  jitter (1 s, 2 s, 4 s, ... up to 30 s, 3 retries). 4xx errors are not retried.
- **Blocks**: a pause after HTTP 403, a captcha or another refused page is remembered as a block, not
  a rate limit; the log says "refused our request" and the web interface names it as such.
- **Timeouts**: 30 seconds per request, responses over 16 MiB are refused.
- **User-Agent**: `Tsundoku/<version> (+https://github.com/tsundoku-shelf/tsundoku)`.
- **Cache**: responses are stored in `metadata_cache` for 24 hours by default (`cache_ttl_hours`
  setting; `0` disables caching; "not found" is kept 1/8 of that, at least a minute). The key is a
  SHA-256 of method, normalized URL and body. Headers are never part of it, and providers name the
  query parameters that carry API keys so they are left out as well. Expired rows are pruned hourly.
  Retrying a failed job or refreshing twice therefore costs no requests.
- Credentials and API keys do not appear in error messages and logs.

## Jobs

Jobs live in the table `metadata_jobs` and survive restarts: jobs that were running when the server
stopped are queued again at startup. There is at most one job per series or book; enqueueing one that
is already queued upgrades it (a refresh replaces a match, the higher priority wins).

| Kind | Does |
|---|---|
| `match` | searches providers that have no match for the entry yet, then fetches and applies metadata |
| `refresh` | additionally searches again where nothing was found or decided (`none`, `pending`), and re-reads matched entries |
| `writeback` | writes metadata into the files of a managed library, see "Writing metadata to files" |

A small pool of workers (4) takes jobs by priority: requests from people (10) before new entries (0)
before periodic refreshes (-1). Searching and downloading happen without a database transaction; the
result of a job is written in one short transaction, so the UI is never blocked.

A failed job is retried after 30 s, 1 min, 2 min, ... (up to 1 h, with jitter). After 5 attempts, or
at once for errors that retrying cannot fix (for example a provider that rejects the credentials: it
is also paused for 15 minutes; only providers that have credentials stored can reject them, so a 401 or 403
from one without, such as MangaUpdates, is just an error), the job is parked as `failed` with its error and deleted after a week.
Requesting a refresh revives it. When the server shuts down, running jobs are put back without
counting an attempt.

Jobs are created:

- **after a scan**, for series and volumes that were never looked up (`metadata_refreshed_at IS NULL`),
  if a provider is enabled for the library's media type; one SQL statement, regardless of library size
- **on request** (API below)
- **periodically** for entries older than `TSUNDOKU_METADATA_REFRESH_INTERVAL`, oldest first, at most
  2,000 per library and hour

Enabling a provider later does not queue anything by itself; use the library refresh, or wait for the
periodic refresh.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `TSUNDOKU_METADATA_REFRESH_INTERVAL` | `168h` | age after which fetched metadata is refreshed (`24h`, `7d`; `0` disables the periodic refresh) |

## API

Admin only:

| Request | Description |
|---|---|
| `GET /api/v1/metadata/providers` | providers with `id`, `name`, `media_types`, `capabilities`, `enabled`, `requires_credentials`, `description`, `key_url`, `paid`, `default_enabled`, `credentials_set`, `credential_fields` (`name`, `label`, `secret`), `scraper` (reads web pages), `setting_fields` (`name`, `default`, `options` with `value` and `label`), `settings`, `default_rate` and `priority` (position per media type, 0 = first). Never the credentials |
| `PUT /api/v1/metadata/providers/{id}` | `{"enabled"?, "settings"?, "credentials"?}`; omitted fields stay, `"credentials": ""` removes them. For a provider with several credential fields `credentials` is a JSON object (as a string) with all of them, else 400 |
| `PUT /api/v1/metadata/priority/{book\|manga\|comic}` | `{"providers": ["anilist", "mangadex"]}` |
| `GET /api/v1/metadata/settings`, `PUT /api/v1/metadata/settings` | `{"prefer_plot_summaries": bool}` (default true), admin only |

Admin and librarian (only for libraries they may see; others answer 404):

| Request | Description |
|---|---|
| `POST /api/v1/series/{id}/metadata/refresh`, `POST /api/v1/books/{id}/metadata/refresh` | queue a refresh; `202`, or `409` if no provider is enabled |
| `POST /api/v1/libraries/{id}/metadata/refresh` | queue a refresh of the whole library |
| `POST /api/v1/libraries/{id}/metadata/writeback` | queue writing the library's metadata into its files; `202` with `queued`, `409` if the library is read-only or write-back is off. Admin only: `PATCH /api/v1/libraries/{id}` `{"writeback": bool}` |
| `GET /api/v1/libraries/{id}/metadata/review?limit=&offset=` | entries waiting for a decision, one item each with `providers` and the merged `candidates`; served from a partial index |
| `GET /api/v1/series/{id}/metadata/matches`, `GET /api/v1/books/{id}/metadata/matches` | stored matches of one entry |
| `POST /api/v1/series/{id}/metadata/match`, `POST /api/v1/books/{id}/metadata/match` | `{"provider", "action": "confirm" \| "set" \| "reject", "external_id"}`: `confirm` accepts a stored candidate, `set` any ID entered by hand, `reject` says none fits; with an empty `provider` it rejects the pending suggestions of every provider of the entry. Confirming and setting also drop the other providers' pending suggestions and queue a refresh that applies the metadata |
| `GET /api/v1/series/{id}/metadata`, `GET /api/v1/books/{id}/metadata` | `values`, `origins` (`file`, `nfo`, `manual` or provider ID, only for fields with a value), `locked`, `fields`, `roles`, `search_providers`, `cover_url` |
| `PATCH` the same | edit fields (`title`, `sort_title`, `original_title`, `alt_titles`, `summary`, `publisher`, `year`, `language`, `status`, `total_volumes`, `age_rating`, `reading_direction`, `genres`, `tags`, `authors` [`{name, role}`] for series; `title`, `number` (null clears), `isbn`, `release_date`, ... for books) and `"locked": {"field": true\|false}`; 400 with `error` and `field` if invalid; answers like GET |
| `POST .../metadata/reset/{field}` | drop the value (see above), queue a refresh; answers like GET |
| `GET .../metadata/search?provider=&q=` | live search; `{"items": [candidates with score, cover_url, cover_proxy, year, authors, summary]}`; 503 if the provider is paused, busy or unreachable, 502 if it failed, see [Provider errors](#provider-errors) |
| `GET .../metadata/candidate-cover?provider=&url=` | the image of a candidate through the provider's client |
| `PUT /api/v1/series/{id}/cover`, `PUT /api/v1/books/{id}/cover` | image as body (`image/*`) or multipart field `file`, or JSON `{"provider", "url"}` |
| `GET /api/v1/metadata/jobs` | queue counts: `queued`, `delayed`, `running`, `failed` |

### Provider errors

A request that fails because of a provider answers with `error` (text), `provider` (its name) and a
`code`; `Retry-After` (seconds) is set when the length of the pause is known. A provider that is
enabled but paused answers the same way instead of "not enabled".

| `code` | Status | Meaning |
|---|---|---|
| `provider_blocked` | 503 | it refuses our requests (HTTP 403, captcha or another unexpected page, rejected credentials) and is paused |
| `provider_busy` | 503 | rate limit or quota |
| `provider_unreachable` | 503 | network error, timeout or 5xx |
| `provider_failed` | 502 | any other error |

The field search answers 200 and lists the providers that did not answer in `failed`, each with
`code` and `retry_after` (seconds).

## For provider authors

A provider implements `metadata.Provider` and is registered with a `metadata.Factory` (info and a
constructor that receives the shared client, the decrypted credentials and the settings). It must do
all requests through `Env.Client`, naming API-key query parameters in `Request.SecretParams`, and
return `metadata.ErrNotFound` / `ErrUnsupported` where fitting. `internal/metadata/metadatatest`
contains an in-memory provider for tests. A provider can set `Client.Classify` (in its factory) to
recognise error answers that the status alone does not explain, e.g. an exhausted daily quota
(429 without `Retry-After`), and return how long the provider should be left alone. A non-temporary
status (403) that `Classify` gives a pause longer than 30 seconds ends in a `RateLimitedError` as well.

Providers that read web pages (`internal/metadata/scrape`) set `Client.UserAgent` to
`scrape.BrowserUserAgent` and a `Client.Check` that refuses 2xx answers without the expected markers by
returning `scrape.Blocked(site, reason, pause)`. That error unwraps to a `RateLimitedError`: the client
holds back all further requests of the provider for the pause (a `Check` error is returned as it is
and never cached), the job runner queues the job for later and the registry suspends the provider.
The package also has a small tree search on top of `golang.org/x/net/html` (`Find`, `FindAll` with
predicates, `Text`, `InnerHTML`), `Date` for English and German dates and `Language` for language
names. A provider with a fixed choice (a store, a language) declares `Info.SettingFields`; the admin
page renders them and `PUT` rejects values that are not listed.

## Volume list of the details sheet

The volumes ("Bände") of a series candidate are cleaned up in `seriesVolumes` for all providers: box sets,
collections, bundles and audio editions are dropped (one documented regexp), volumes whose language is known and
differs from the preferred language are dropped (never emptying the list), and there is one entry per volume number
(preferring the preferred language, else the provider's order). The preferred language is the series language, else
the most common language of its books, else the optional `lang` query parameter of
`GET /api/v1/{series|books}/{id}/metadata/candidate` (the web UI sends its interface language). Providers read it with
`metadata.LanguageFrom(ctx)`.

Hardcover lists a series like its website does (`distinct_on: position`, most shelved book per position, no
canonical duplicates, partial books or compilations). For a preferred language other than English a separate query
fetches the most shelved edition title of each volume in that language; if it fails, the original titles are kept.

## Known volumes in the language of the series

When a series is identified, the volume lists of its providers go through the same cleanup as the details sheet
(`filterVolumes`/`CleanVolumes`: no box sets, collections or audio editions; volumes of another language only while
none in the series' language remain; one entry per number, the one in the series' language preferred) before they are
stored in `series_known_volumes` (new column `language`; migration `0035_volume_lookups.sql`).

Volumes that are not in the library and whose title is not in the series' language (the provider gave another
language, or none and is not DNB/Buecherserien, or there is no title) are looked up one by one after the job
(`Service.LocalizeVolumes`, in the background, one run at a time): a book search with the series title, volume number,
language and authors on the enabled book providers (for German DNB, Buecherserien, Thalia, Google Books, Open Library first). Thalia is
asked with the media type of the library; the other providers that serve books are asked for a book.
A candidate counts if its `SeriesIndex` equals the number (so 0.5 works for extras), its language (or, without one, its
ISBN group, 978-3 for German) is the series' language, it belongs to the series and is no box set or audio edition.
Title (cleaned), date, ISBN and cover are stored in `series_volume_lookups` with the provider. At most 30 volumes per
series and run; a volume, found or not, is not asked again for 30 days. A busy provider ends the run.
`requests.Store.SeriesVolumes` lays the lookups over the known volumes; volumes-status has `title_sources`.

## Renumbering volumes by title

After a series lookup (first match, manual pick in the Identify dialog, or a refresh) the library's books
of that series are matched to the volumes the providers know, by title, and a book whose number differs
from the number of its clearly matching volume gets that number. Example: Hunger Games volumes 4 and 5 in
the library as 0.0 and 0.5 become 4 and 5. Code: `internal/metadata/renumber.go`.

- Titles are compared with `TitleSimilarity` after the series name and the volume marker are cut off
  (`CleanVolumeTitle`; the number the title shows, the stored one and every provider volume number are
  tried). The volume side is the cleaned title of `series_known_volumes` plus the localized title of
  `series_volume_lookups`. The run is repeated after `LocalizeVolumes` has stored those titles.
- Only confident moves: similarity at least 0.92, the best volume ahead of the second by 0.08, at most
  one book per volume (two equal claimants: nobody moves), and the target number is not held by a book that
  stays (a swap of two books is fine). Generic titles ("Band 4", "Series 4") are never matched.
- Not touched: books with a locked `number` field (`book_locked_fields`, alias `index` included), a manual
  or NFO number (`metadata_field_sources.kind <> 'provider'`) and books whose series was chosen by hand
  (`series_manual`).
- The new number is stored as written by the provider (`metadata_field_sources`, kind `provider`, the
  provider of the volume). The scanner's file-name number correction skips such fields, so rescans keep it;
  a later run may correct it again, a manual edit replaces it.
- The change counts as changed metadata: the series is queued for write-back (managed libraries with
  write-back on write the number into OPF/ComicInfo). Renaming files by the new number is the normal
  organise flow (preview and apply); nothing is renamed automatically.
- Each move is logged (`metadata: volume renumbered by title`) and listed in `Job.Renumbered` (book, from,
  to, provider), from which a UI can say "2 volumes renumbered".
