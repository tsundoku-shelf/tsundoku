import { useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { markRead, markSeriesRead, type Book } from '../api'

type SeriesData = { series: unknown; books: Book[] }

/** Same keys the reader invalidates on exit: everything that shows progress. */
function refresh(qc: QueryClient) {
  for (const key of ['books', 'series', 'book', 'library', 'spotlight', 'reading', 'home']) void qc.invalidateQueries({ queryKey: [key] })
}

/** Writes the new progress into the cached book and series so the UI flips at once; returns the undo. */
function applyRead(qc: QueryClient, ids: Set<number> | null, seriesId: number | null, read: boolean) {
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
  return () => undo.forEach((fn) => fn())
}

/** Marks one book as read or unread, optimistically. */
export function useMarkRead(book: Book) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (read: boolean) => markRead(book.id, read),
    onMutate: async (read) => {
      await Promise.all([qc.cancelQueries({ queryKey: ['book', book.id] }), qc.cancelQueries({ queryKey: ['series', book.series_id] })])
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
    mutationFn: (read: boolean) => markSeriesRead(seriesId, read),
    onMutate: async (read) => {
      await Promise.all([qc.cancelQueries({ queryKey: ['book'] }), qc.cancelQueries({ queryKey: ['series', seriesId] })])
      return { undo: applyRead(qc, null, seriesId, read) }
    },
    onError: (_e, _read, ctx) => ctx?.undo(),
    onSettled: () => refresh(qc),
  })
}
