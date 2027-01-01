// The cached lists of the home page and the refetch after a read toggle (type-only imports, so node can test them).
import type { QueryClient } from '@tanstack/react-query'

type Progress = { percent: number; updated_at: string }
type Entry = { id: number; series_id: number | null; progress?: Progress }
type Change = (e: Entry) => Entry

/** The home page's query keys: ['books', name] and ['spotlight', seed]. */
const HOME_KEYS = ['books', 'spotlight']

/** Applies `change` to the books of one home list: Book[], {items: Book[]} (by author), {book} (spotlight) or nothing.
 * Returns `data` itself if no book changed. */
export function mapHomeData(data: unknown, change: Change): unknown {
  if (Array.isArray(data)) {
    const next = (data as Entry[]).map(change)
    return next.some((e, i) => e !== data[i]) ? next : data
  }
  if (!data) return data
  const { items, book } = data as { items?: Entry[]; book?: Entry }
  if (items) {
    const next = mapHomeData(items, change)
    return next === items ? data : { ...data, items: next }
  }
  if (book) {
    const next = change(book)
    return next === book ? data : { ...data, book: next }
  }
  return data
}

function writeHomeLists(qc: QueryClient, change: Change) {
  for (const key of HOME_KEYS) {
    for (const [queryKey, data] of qc.getQueriesData({ queryKey: [key] })) {
      const next = mapHomeData(data, change)
      if (next !== data) qc.setQueryData(queryKey, next)
    }
  }
}

/** Writes new progress into the matching books of the home lists; returns the undo. The undo restores single books, not
 * whole lists, and leaves those a later toggle has written: nothing refetches these lists to mend them. */
export function applyHomeLists(qc: QueryClient, matches: (e: Entry) => boolean, progressOf: (id: number) => Progress) {
  const changed = new Map<number, { from?: Progress; to: Progress }>()
  writeHomeLists(qc, (e) => {
    if (!matches(e)) return e
    const to = progressOf(e.id)
    changed.set(e.id, { from: e.progress, to })
    return { ...e, progress: to }
  })
  return () =>
    writeHomeLists(qc, (e) => {
      const c = changed.get(e.id)
      return c && e.progress?.percent === c.to.percent && e.progress.updated_at === c.to.updated_at ? { ...e, progress: c.from } : e
    })
}

/** Stops running refetches of the home lists. A first load goes on: cancelled, its section would stay empty. */
export function cancelHomeLists(qc: QueryClient) {
  return Promise.all(HOME_KEYS.map((key) => qc.cancelQueries({ queryKey: [key], predicate: (q) => q.state.data !== undefined })))
}

/** Same keys the reader invalidates on exit: everything that shows progress. With `hold` the home lists are only marked
 * stale, so they are refetched the next time they are mounted. */
export function refetchRead(qc: QueryClient, hold = false) {
  for (const key of ['books', 'series', 'book', 'library', 'spotlight', 'author', 'reading', 'home']) {
    void qc.invalidateQueries({ queryKey: [key], refetchType: hold && HOME_KEYS.includes(key) ? 'none' : 'active' })
  }
}
