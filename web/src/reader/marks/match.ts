// Pure helpers for bookmarks and notes in books made of pages (comics, PDF), and for showing marks in lists.
import type { Mark } from './mark.ts'

/** How long something removed can be brought back, and a message stays (ms). */
export const UNDO_MS = 6000

/** Page number of a mark in a comic or PDF (0 when the locator is not a page). */
export function pageOf(m: Pick<Mark, 'locator'>): number {
  return /^\d+$/.test(m.locator) ? Number(m.locator) : 0
}

/** The marks on the pages first..last. */
export function marksBetween(marks: readonly Mark[], first: number, last: number): Mark[] {
  return marks.filter((m) => {
    const n = pageOf(m)
    return n >= first && n <= last
  })
}

/** What lies on one page: a bookmark (the ribbon) and the notes. */
export type PageMarks = { bookmarked: boolean; notes: string[] }

/** The marked pages of a comic or PDF. Pages without marks are not in the map. */
export function marksByPage(bookmarks: readonly Mark[], notes: readonly Mark[]): Map<number, PageMarks> {
  const out = new Map<number, PageMarks>()
  const at = (n: number) => {
    let p = out.get(n)
    if (!p) out.set(n, (p = { bookmarked: false, notes: [] }))
    return p
  }
  for (const m of bookmarks) if (pageOf(m) > 0) at(pageOf(m)).bookmarked = true
  for (const m of notes) if (pageOf(m) > 0) at(pageOf(m)).notes.push(m.id)
  return out
}

/** Progress at the start of a page, so that marks sort in reading order. */
export const pageStart = (page: number, total: number) => (total > 0 ? Math.min(1, Math.max(0, (page - 1) / total)) : 0)

/** The time of a mark: the server stores "YYYY-MM-DD HH:MM:SS" in UTC. */
export function markDate(s: string): Date | null {
  const d = new Date(/^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d$/.test(s) ? `${s.replace(' ', 'T')}Z` : s)
  return Number.isNaN(d.getTime()) ? null : d
}

/** Puts removed marks back at their place in a sorted list (for the undo line in the list). */
export function withRemoved(marks: readonly Mark[], removed: readonly Mark[]): { mark: Mark; removed: boolean }[] {
  const live = new Set(marks.map((m) => m.id))
  return [...marks.map((mark) => ({ mark, removed: false })), ...removed.filter((m) => !live.has(m.id)).map((mark) => ({ mark, removed: true }))].sort(
    (a, b) => a.mark.percent - b.mark.percent || (a.mark.created_at < b.mark.created_at ? -1 : a.mark.created_at > b.mark.created_at ? 1 : 0),
  )
}
