// How the "On this device" page orders its books: one group per series, then the books without one.
import type { Follow, OfflineBook } from './idb'

export type SeriesGroup = {
  key: string
  /** Unknown for books saved before the series was stored with them. */
  seriesId: number | null
  title: string
  /** By volume number; empty for a followed series that only waits. */
  books: OfflineBook[]
  follow?: Follow
}

/**
 * Books are grouped by series ID. Those without one (saved before it was stored) join the series or follow of
 * the same title, else they are grouped by title. A follow without saved books only appears while it is held.
 * `books` is in the order of the index, newest first.
 */
export function groupBooks(books: OfflineBook[], follows: Follow[], locale: string): { series: SeriesGroup[]; singles: OfflineBook[] } {
  const compare = new Intl.Collator(locale, { numeric: true, sensitivity: 'base' }).compare
  const groups: SeriesGroup[] = []
  const singles: OfflineBook[] = []
  const byId = (id: number) => groups.find((g) => g.seriesId === id)
  const byTitle = (title: string) => groups.find((g) => g.title === title || g.books.some((b) => b.series === title))
  const add = (seriesId: number | null, title: string) => {
    const group: SeriesGroup = { key: seriesId === null ? `t:${title}` : `s:${seriesId}`, seriesId, title, books: [] }
    groups.push(group)
    return group
  }

  for (const b of books) {
    if (b.seriesId != null) (byId(b.seriesId) ?? add(b.seriesId, b.series ?? b.title)).books.push(b)
  }
  const older = books.filter((b) => b.seriesId == null)
  for (const b of older) {
    if (!b.series) {
      singles.push(b)
      continue
    }
    let group = byTitle(b.series)
    if (!group) {
      const follow = follows.find((f) => f.title === b.series)
      group = (follow && byId(follow.seriesId)) ?? add(follow?.seriesId ?? null, b.series)
    }
    group.books.push(b)
  }

  for (const follow of follows) {
    let group = byId(follow.seriesId)
    if (!group && follow.hold) group = add(follow.seriesId, follow.title)
    if (!group) continue
    group.follow = follow
    // The follow has the title as of the last check.
    group.title = follow.title
  }

  for (const g of groups) g.books.sort((a, b) => (a.number ?? Infinity) - (b.number ?? Infinity) || compare(a.title, b.title))
  groups.sort((a, b) => compare(a.title, b.title))
  singles.sort((a, b) => compare(a.title, b.title))
  return { series: groups, singles }
}
