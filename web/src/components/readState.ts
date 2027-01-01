import { useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { markRead, markSeriesRead, type Book, type Series } from '../api/books'
import { duringMark, tidyReadSoon } from '../offline/removeRead'
import type { AuthorPageData } from './authors/authors'
import type { LibraryItem } from './shelf/entries'

type SeriesData = { series: unknown; books: Book[] }

/** Same keys the reader invalidates on exit: everything that shows progress. */
export function refresh(qc: QueryClient) {
  for (const key of ['books', 'series', 'book', 'library', 'spotlight', 'author', 'reading', 'home']) void qc.invalidateQueries({ queryKey: [key] })
  tidyReadSoon()
}

/** The shelf lists of the libraries (not their author lists): queryKey ['library', id, 'all', ...]. */
const shelfLists = { queryKey: ['library'], predicate: (q: { queryKey: readonly unknown[] }) => q.queryKey[2] === 'all' }

/** Stops running reads of what applyRead is about to write, so they cannot overwrite it. */
export function cancelReads(qc: QueryClient) {
  return Promise.all([...['book', 'series', 'author'].map((key) => qc.cancelQueries({ queryKey: [key] })), qc.cancelQueries(shelfLists)])
}

/** Writes the new progress into the cached books, series and shelf lists so the UI flips at once; returns the undo.
 * `ids` are the books (null: every volume of the series). */
export function applyRead(qc: QueryClient, ids: Set<number> | null, seriesId: number | null, read: boolean) {
  const progress = { percent: read ? 1 : 0, updated_at: new Date().toISOString() }
  const undo: (() => void)[] = []
  const patchBook = (b: Book): Book => (ids === null || ids.has(b.id) ? { ...b, progress } : b)
  for (const [key, data] of qc.getQueriesData<Book>({ queryKey: ['book'] })) {
    if (data && (ids === null ? data.series_id === seriesId : ids.has(data.id))) {
      qc.setQueryData<Book>(key, patchBook(data))
      undo.push(() => qc.setQueryData<Book>(key, data))
    }
  }
  for (const [key, data] of qc.getQueriesData<SeriesData>({ queryKey: ['series'] })) {
    if (data?.books && data.books.some((b) => ids === null || ids.has(b.id)) && (seriesId === null || key[1] === seriesId)) {
      qc.setQueryData<SeriesData>(key, { ...data, books: data.books.map(patchBook) })
      undo.push(() => qc.setQueryData<SeriesData>(key, data))
    }
  }
  // Shelves: standalone books, one-shots and the progress of the volumes of a series bundle. A single volume of a
  // longer series is not found in volume_progress (no ids there); the refetch brings that up to date.
  const percent = progress.percent
  const patchSeries = (s: Series): Series => {
    const one = s.one_shot
    if (one) {
      if (ids === null ? s.id !== seriesId : !ids.has(one.id)) return s
      return { ...s, one_shot: patchOne(one), volume_progress: [percent] }
    }
    if (ids !== null || s.id !== seriesId) return s
    return { ...s, volume_progress: Array<number>(s.volume_colors?.length ?? s.book_count).fill(percent) }
  }
  const patchOne = (b: Book): Book => ({ ...b, progress })
  const patchItems = (items: LibraryItem[]) => {
    let changed = false
    const next = items.map((it): LibraryItem => {
      if (it.type === 'book') {
        if (!ids?.has(it.book.id)) return it
        changed = true
        return { ...it, book: patchOne(it.book) }
      }
      const series = patchSeries(it.series)
      if (series === it.series) return it
      changed = true
      return { ...it, series }
    })
    return changed ? next : items
  }
  for (const [key, data] of qc.getQueriesData<LibraryItem[]>(shelfLists)) {
    const next = data && patchItems(data)
    if (next && next !== data) {
      qc.setQueryData<LibraryItem[]>(key, next)
      undo.push(() => qc.setQueryData<LibraryItem[]>(key, data))
    }
  }
  for (const [key, data] of qc.getQueriesData<AuthorPageData>({ queryKey: ['author'] })) {
    const next = data && patchItems(data.items)
    if (data && next && next !== data.items) {
      qc.setQueryData<AuthorPageData>(key, { ...data, items: next })
      undo.push(() => qc.setQueryData<AuthorPageData>(key, data))
    }
  }
  return () => undo.forEach((fn) => fn())
}

/** Marks one book as read or unread, optimistically. */
export function useMarkRead(book: Book) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (read: boolean) =>
      duringMark(
        () => markRead(book.id, read),
        () => (read ? { read: [book.id] } : { unread: [book.id] }),
      ),
    onMutate: async (read) => {
      await cancelReads(qc)
      return { undo: applyRead(qc, new Set([book.id]), book.series_id, read) }
    },
    onError: (_e, _read, ctx) => ctx?.undo(),
    onSettled: () => refresh(qc),
  })
}

/** Marks every volume of a series as read or unread, optimistically. */
export function useMarkSeriesRead(seriesId: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (read: boolean) =>
      duringMark(
        () => markSeriesRead(seriesId, read),
        ({ previous }) => {
          const ids = previous.map((p) => p.book_id)
          return read ? { read: ids } : { unread: ids }
        },
      ),
    onMutate: async (read) => {
      await cancelReads(qc)
      return { undo: applyRead(qc, null, seriesId, read) }
    },
    onError: (_e, _read, ctx) => ctx?.undo(),
    onSettled: () => refresh(qc),
  })
}
