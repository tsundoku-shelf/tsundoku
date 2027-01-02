# Library shelves

## Sorting

The shelves of a library (and the rows on the overview page) can be ordered with the sort control
next to the search field: a select for the field and a button that flips the direction. The control
is hidden while a search is active, since results have their own order.

| Field | Orders by | Default direction |
| --- | --- | --- |
| `title` | sort title, leading articles ignored, case-insensitive | ascending |
| `author` | series author, or the first author of a standalone volume (sort name if the author has one) | ascending |
| `added` | series: its newest visible volume; volume: when it was added | descending |
| `read` | when the signed-in user last read it (a series: its most recently read volume) | descending |
| `year` | series: its year, else its earliest volume; volume: its year, else the year of its release date | descending |

Series and standalone volumes stay mixed. Items without a value (no author, never read, no year) come
last in both directions. Ties go to the title, then series before volume, then id.

Each user's choice is saved per library, plus one choice for the overview page (it applies to every
row), and follows the user to other devices. Choosing a field resets the direction to the field's default.

### API

- `GET /api/v1/libraries/{id}/items?sort=title|author|added|read|year&order=asc|desc` answers
  `{ "total", "sort", "order", "items" }` with the effective sort and order. A missing or unknown `sort`
  means `title`; a missing or unknown `order` means the field's default direction.
- `GET /api/v1/library-sort` returns the saved choices of the current user:
  `{ "<scope>": { "sort": "...", "order": "...", "hide_read": false } }`. The scope is a library id or `all`.
- `PUT /api/v1/library-sort/{scope}` with `{ "sort", "order", "hide_read" }` saves a choice (`order` may be left out for the
  default; without `hide_read` the saved value is kept, and a new choice starts with `false`). The scope must be `all` or a library the user can see.
- `DELETE /api/v1/library-sort/{scope}` resets the scope to the default.

All of them are open to every signed-in role; the changing requests need the CSRF header like other
requests. The extra sort values are loaded with one query per field and library, respecting what the
user may see (library assignment, age limit).

## Boards

A board is a user's own named shelf. It holds series, single volumes of a series and standalone books of all
libraries, in an order the user chooses. Boards are private: another user's board answers 404
`board not found`. Lists and counts only show what the user may see (library assignment, age limit); hidden
entries stay on the board.

All endpoints are under `/api/v1` and open to every signed-in role:

- `GET /boards` answers `[{ "id", "name", "item_count", "contains" }]` in board order. `item_count` counts
  visible entries. `contains` is only there with `?series={id}` or `?book={id}`.
- `POST /boards` with `{ "name", "series_id" | "book_id" }` (the item is optional) answers 201 and the board.
- `PATCH /boards/{id}` with `{ "name" }` renames; `DELETE /boards/{id}` removes.
- `PUT /boards/order` with `{ "ids": [...] }` orders the boards; boards left out follow in their old order.
- `GET /boards/{id}/items?sort=own|title|author|added|read|year&order=asc|desc` answers like the library items
  endpoint. `own` (the default, also for unknown values) is the board's order, ascending unless `desc` is asked.
  A volume of a series sorts by title as its series title and number.
- `PUT /boards/{id}/items` with `{ "series_id" }` or `{ "book_id" }` appends an entry (nothing happens if it is
  there); `DELETE /boards/{id}/items/series/{itemID}` and `.../items/book/{itemID}` remove one.
- `PUT /boards/{id}/items/order` with `{ "items": [{ "type": "series" | "book", "id" }] }` orders the entries;
  entries left out follow in their old order, unknown ones are ignored.

Names are trimmed, 1 to 60 characters without control characters, and unique per user regardless of case
(409). A user has at most 100 boards, a board at most 2000 entries. The sort choice is saved with
`PUT /library-sort/boards`, which also accepts `own`.

The tables are `boards` and `board_items` (migration 0049). An entry refers to a series or a book, not both,
and goes with it: a deleted series or book leaves the boards. A series on a board does not keep an emptied
series from being removed.


## Hiding read books

An eye button next to the sort control hides what the signed-in user has read. It is off by default and saved
like the sort: per library, plus once for the overview page.

Hidden are standalone volumes that are read, one-shot series whose volume is read, and series whose volumes at
hand are all read. Partly read series stay, and so do series without volumes. "Read" means a progress of 99.9 %
or more. A hidden series comes back when an unread volume arrives.

The filter runs in the web app over the loaded list (the items endpoint always returns everything), so marking
something as read or undoing it takes effect at once. It applies to the shelves only: search results, the authors
and gaps views, author pages and the series page stay complete. The page head of a library and the count link of
each row on the overview say how many entries are hidden.

## Spine heights

In a series bundle manga and comic volumes are equally tall, the volumes of a book series are staggered. The per-user
preference `users.even_spines` (`PATCH /api/v1/auth/me {"even_spines": true}`, off by default) makes them equal too.

## Authors: editing and merging

Authors are global rows (`authors`), linked by `book_authors`, `series_authors` and `series.author_id`. Table
`author_aliases (name NOCASE primary key, author_id)` holds other spellings of an author: the old names of a
rename and the names of merged authors. Everything that finds an author by name (scanner, metadata edits and
refreshes, author.nfo, author portraits) goes through `library.ResolveAuthor` / `library.FindOrCreateAuthor`,
which ask the aliases first. So a rescan of files that still say "FURUDATE Haruichi" files them under the merged
author, in read-only libraries as well. The cleanup of authors without works keeps authors that have aliases.

Spellings that only differ in word order ("Stephen King", "King, Stephen", "KING Stephen") are unified without a
click. `library.OrderKey` is the lower-cased words of a name, without punctuation, sorted (accents are kept, so
"José" and "Jose" stay a suggestion). `authors.order_key` and `author_aliases.order_key` (migration 0041) hold it.
`FindOrCreateAuthor` files an unknown name with the same key under the existing author as a new alias, and
`library.UnifyAuthorOrder` merges authors that already exist in two spellings (at startup and after every scan;
it fills the NULL keys first). The survivor is the author with the most works (ties: lowest id); its name is a
spelling without a comma, and its sort name, if not edited, a spelling with one comma. Nothing is written to files.

The order a library shows author names in is its `naming_author` (see [conversion](conversion.md)): authors in
book and series JSON carry `display_name` next to the stored `name`, and `series.author` is already in that order.
The authors views of all libraries use "Last, First" only if every library of the author says so.

All endpoints below need the librarian role, and the author must have a work the user can see. A librarian who does not have access to all libraries the author appears in gets 403 with `"code": "author_in_other_library"` (admins are exempt); `GET /authors/{id}` reports this as `can_edit`.

- `PATCH /api/v1/authors/{id}` with any of `name`, `sort_name`, `biography`, `born`, `died`, `website` (empty
  clears; `website` must be http or https). A new name makes the old one an alias; a sort name that was derived from
  the old name follows. If the name belongs to another author (ignoring case) or to one of their aliases it answers
  `409 {"code": "author_exists", "author_id", "name"}` and changes nothing.
- `POST /api/v1/authors/{id}/merge` with `{"from": [ids], "name": "optional"}` merges the authors in `from` into
  `{id}` in one transaction: links move (duplicates of a credit are dropped, roles and order are kept), names and
  aliases of the sources become aliases of the target, empty fields and the portrait are taken over, the sources and
  their portrait files are deleted. `name` makes one of the spellings the name of the survivor.
- `DELETE /api/v1/authors/{id}/aliases/{name}` removes a spelling (the name URL-escaped).
- `GET /api/v1/authors/{id}/duplicates` lists likely duplicates (`match`: `same` for the same words in any order,
  ignoring case, accents and punctuation; `similar` for spelling variants such as "Marc-Uwe" and "Mark-Uwe", "Müller" and "Mueller", a missing
  middle name or a small typo; `initials` for the same surname with agreeing initials). With counts and libraries, the
  sure ones first, then `similar`, then `initials`.
- `GET /api/v1/libraries/{id}/authors/duplicates` answers `{"groups": [{"likely", "authors": [...]}]}` for the authors of one library.
- `GET /api/v1/authors/search?q=` finds authors by name or spelling (at most 30).
- `GET /api/v1/authors/{id}` also returns `aliases`.

After a rename or merge the files of the author's series and volumes in libraries that are managed and have
write-back on are queued for the normal write-back (OPF, ComicInfo.xml, series.nfo, author.nfo under the new name).
Other libraries are never queued. Folders and files are not renamed; Organise does that with the new name.
