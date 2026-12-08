# Library search

The Library page and every library page have a search field. It searches series and volumes (books)
as you type and shows the hits as shelves: a "Series" section with the series bundles and a
"Volumes" section with the covers. Press `/` anywhere to jump into the field, `Esc` to clear it.
The text is kept in the address (`?q=`), so Back from a hit returns to the results.

- On the Library page the search covers every library you may see and follows the media type
  filter (book, manga, comic).
- On a library page it covers that library only.
- A volume of a series opens its detail on the series page, a standalone book opens its own page.

What is searched:

| Entry  | Matched fields |
|--------|----------------|
| Series | title, original title and alternative titles, authors, genres and tags, publisher |
| Volume | title, authors, title of its series (so the series name finds all its volumes), ISBN, publisher |

Every word of the query must match, each as a prefix (`dra rid` finds "Dragon Rider"). Case and
diacritics are ignored (`Tranen` finds "Tränen" and the other way round). A query that looks like an
ISBN (ten or more digits, with or without hyphens or spaces) matches the ISBN of a volume exactly.
Titles weigh more than authors, authors more than tags, publishers and ISBNs.

## API

`GET /api/v1/search?q=<text>&library=<id>&kind=<book|manga|comic>&limit=<n>&offset=<n>`

- `q` is required (at most 200 characters, 8 words; text without a letter or digit is rejected with 400).
- `library` limits the search to one library (404 if you may not see it), `kind` to one media type.
- `limit` defaults to 30, at most 100. `limit` and `offset` apply to both lists.

```json
{
  "series": { "total": 3, "items": [ /* as in GET /libraries/{id}/series */ ] },
  "books":  { "total": 12, "items": [ /* as in GET /libraries/{id}/books, with series_id and series_title, and progress */ ] }
}
```

Only what the signed-in user may see is returned (library access and age limit, like everywhere else).

## Index

Migration `0025_search.sql` creates the FTS5 table `search_fts` (columns `title`, `alt`, `people`,
`extra`; tokenizer `unicode61 remove_diacritics 2`; prefix indexes for 2 and 3 characters). Its rowid is
`series.id * 2` for a series and `books.id * 2 + 1` for a book. The views `search_series_doc` and
`search_book_doc` define what is indexed for an entry. Triggers keep the index current: changes to
series, books, their authors and tags refresh only the affected rows; renaming a series refreshes
the rows of its volumes, renaming an author the rows they are credited on. The migration fills the
index from the existing data.

The OPDS search keeps using `books_fts` and is not affected.
