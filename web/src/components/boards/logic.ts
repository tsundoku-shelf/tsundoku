// The pure rules of the boards (named shelves of the user). Without runtime imports, so that the node tests can load it.

/** One entry of a board, as the API names it. */
export type BoardRef = { type: 'series' | 'book'; id: number }

/** The ref of a shelf item. */
export function refOf(item: { type: 'series'; series: { id: number } } | { type: 'book'; book: { id: number } }): BoardRef {
  return item.type === 'series' ? { type: 'series', id: item.series.id } : { type: 'book', id: item.book.id }
}

export const refKey = (r: BoardRef) => `${r.type}:${r.id}`

type Volume = { id: number; series_id: number | null; series_title: string | null; title: string; number: number | null }

/** "<series title> <number>" for a volume of a series; a standalone book (or a volume without a number) has its own title. */
export function volumeCaption(b: Omit<Volume, 'id'>): string {
  if (b.series_id === null || !b.series_title || b.number === null) return b.title
  return `${b.series_title} ${Number.isInteger(b.number) ? b.number : Math.round(b.number * 10) / 10}`
}

/** Where the cover of a book on a shelf leads: a volume of a series to its detail on the series page. */
export function bookTarget(b: Pick<Volume, 'id' | 'series_id'>): string {
  return b.series_id === null ? `/book/${b.id}` : `/series/${b.series_id}?band=${b.id}`
}

type Filed = { type: 'series'; series: { library_id: number } } | { type: 'book'; book: { library_id: number } }

/** The entries whose library has the chosen kind. */
export function filterKind<T extends Filed, K extends string>(items: T[], kind: K | 'all', libraries: { id: number; kind: K }[]): T[] {
  if (kind === 'all') return items
  const ids = new Set(libraries.filter((l) => l.kind === kind).map((l) => l.id))
  return items.filter((it) => ids.has(it.type === 'series' ? it.series.library_id : it.book.library_id))
}

/** The list with the entry at `from` moved to `to`; the list itself if that changes nothing. */
export function moveEntry<T>(list: T[], from: number, to: number): T[] {
  if (from === to || from < 0 || to < 0 || from >= list.length || to >= list.length) return list
  const next = [...list]
  next.splice(to, 0, next.splice(from, 1)[0])
  return next
}

const nameKey = (s: string) => s.toLowerCase().replace(/[^\p{L}\p{N}]|\u01C0/gu, '')

/** The server's rule for a one-shot (library.IsOneShot), for pages whose data does not say it. The server compares the
 * file name with the series name; here the title of the volume stands in for the file name. */
export function isOneShot(series: { title: string; status: string | null; total_volumes: number | null }, books: { title: string }[]): boolean {
  if (books.length !== 1) return false
  if (series.status === 'ongoing' || series.status === 'hiatus') return false
  if (series.status === 'ended' || series.status === 'cancelled' || series.total_volumes === 1) return true
  return !series.total_volumes && nameKey(books[0].title) !== '' && nameKey(books[0].title) === nameKey(series.title)
}

type Entry<B, S> = { type: 'series'; series: S } | { type: 'book'; book: B }

/** New reading state in the items of a shelf: the books `ids` (null: every volume of the series `seriesId`), and the
 * series bundles as `patchSeries` says. Returns `items` itself if nothing changed. */
export function patchShelfItems<B extends { id: number; series_id: number | null }, S, T extends Entry<B, S>>(
  items: T[],
  ids: Set<number> | null,
  seriesId: number | null,
  patchBook: (b: B) => B,
  patchSeries: (s: S) => S,
): T[] {
  let changed = false
  const next = items.map((it): T => {
    const entry: Entry<B, S> = it
    if (entry.type === 'book') {
      if (ids === null ? entry.book.series_id !== seriesId : !ids.has(entry.book.id)) return it
      changed = true
      return { ...it, book: patchBook(entry.book) }
    }
    const series = patchSeries(entry.series)
    if (series === entry.series) return it
    changed = true
    return { ...it, series }
  })
  return changed ? next : items
}
