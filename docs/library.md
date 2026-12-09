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
  `{ "<scope>": { "sort": "...", "order": "..." } }`. The scope is a library id or `all`.
- `PUT /api/v1/library-sort/{scope}` with `{ "sort", "order" }` saves a choice (`order` may be left out for the
  default). The scope must be `all` or a library the user can see.
- `DELETE /api/v1/library-sort/{scope}` resets the scope to the default.

All of them are open to every signed-in role; the changing requests need the CSRF header like other
requests. The extra sort values are loaded with one query per field and library, respecting what the
user may see (library assignment, age limit).
