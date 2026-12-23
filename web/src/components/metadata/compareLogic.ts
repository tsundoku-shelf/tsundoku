import type { Person } from '../../api/metadata'

/** Pure helpers of the compare sheet and the field search. */

export const LIST_FIELDS = ['genres', 'tags', 'alt_titles', 'authors']
export type ListMode = 'replace' | 'add'

export function isEmptyValue(v: unknown): boolean {
  return v == null || v === '' || v === 0 || (Array.isArray(v) && v.length === 0)
}

const norm = (s: string) => s.trim().replace(/\s+/g, ' ').toLowerCase()
const itemKey = (x: unknown) => norm(typeof x === 'string' ? x : ((x as Person).name ?? ''))

/** Whether two field values mean the same: texts ignoring case and spacing, numbers by value, lists as sets, people by name. */
export function sameValue(a: unknown, b: unknown): boolean {
  if (isEmptyValue(a) || isEmptyValue(b)) return isEmptyValue(a) && isEmptyValue(b)
  if (Array.isArray(a) && Array.isArray(b)) {
    const x = new Set(a.map(itemKey))
    const y = new Set(b.map(itemKey))
    return x.size === y.size && [...x].every((k) => y.has(k))
  }
  if (typeof a === 'number' || typeof b === 'number') return Number(a) === Number(b)
  return norm(String(a)) === norm(String(b))
}

/** Checked at first: the field is empty now, or its value comes from a provider (not from a file, an NFO or the person). */
export function defaultChecked(current: unknown, origin: string | undefined): boolean {
  if (isEmptyValue(current)) return true
  if (!origin) return false
  return !['file', 'nfo', 'manual'].includes(origin)
}

/** Union of current and new items, current first, duplicates (case-insensitive) dropped. */
export function mergeList<T>(current: T[], incoming: T[]): T[] {
  const out = [...current]
  const seen = new Set(current.map(itemKey))
  for (const x of incoming) {
    const k = itemKey(x)
    if (k && !seen.has(k)) {
      seen.add(k)
      out.push(x)
    }
  }
  return out
}

/** The items a list gains in "add" mode, i.e. the incoming ones the current list does not have. */
export function addedItems<T>(current: T[], incoming: T[]): T[] {
  const seen = new Set(current.map(itemKey))
  return incoming.filter((x) => {
    const k = itemKey(x)
    if (!k || seen.has(k)) return false
    seen.add(k)
    return true
  })
}

/** Add for the tag-like lists when there is something to add to, replace for people. */
export function defaultMode(field: string, current: unknown): ListMode {
  return field !== 'authors' && Array.isArray(current) && current.length > 0 ? 'add' : 'replace'
}

export const itemLabel = (x: unknown) => (typeof x === 'string' ? x : (x as Person).name)
