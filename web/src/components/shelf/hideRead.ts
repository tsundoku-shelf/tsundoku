// The "hide read books" filter of the library shelves. It only takes the few fields it looks at (not the API types),
// so that the node tests can load it.
import { stateOf } from './state.ts'

type Volume = { progress?: { percent: number } | null }
type Bundle = { one_shot?: Volume | null; book_count: number; volume_progress?: number[] }
type Shelved = { type: 'book'; book: Volume } | { type: 'series'; series: Bundle }

/** How many volumes of a series are read, out of those at hand. */
export function readCounts(s: Bundle) {
  // volume_progress is absent while nothing has been read.
  const done = s.volume_progress?.filter((p) => stateOf(p) === 'read').length ?? 0
  const total = s.volume_progress?.length ?? s.book_count
  return { done, total }
}

const volumeRead = (v: Volume) => stateOf(v.progress?.percent ?? 0) === 'read'

/** A read volume, or a series with every volume at hand read. A series without volumes is never read. */
export function isRead(item: Shelved): boolean {
  if (item.type === 'book') return volumeRead(item.book)
  const s = item.series
  if (s.one_shot) return volumeRead(s.one_shot)
  if (s.book_count === 0) return false
  const { done, total } = readCounts(s)
  return total > 0 && done === total
}

/** The entries that stay on the shelf while the filter is `on`, and how many it hides. */
export function filterRead<T extends Shelved>(items: T[] | undefined, on: boolean) {
  const shown = on ? items?.filter((it) => !isRead(it)) : items
  return { shown, hidden: (items?.length ?? 0) - (shown?.length ?? 0) }
}
