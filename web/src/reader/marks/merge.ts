// Pure helpers of the marks: applying changes that are not on the server yet to its list.
import type { Mark, QueuedMark } from './mark.ts'

/** The server's order: percent, then created_at, then id. */
export function compareMarks(a: Mark, b: Mark): number {
  return a.percent - b.percent || cmp(a.created_at, b.created_at) || cmp(a.id, b.id)
}
const cmp = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0)

/**
 * The list with the changes applied in the given order, sorted. A change of an existing mark keeps
 * its created_at. With `keepNewer` a put that is older than the listed mark is left out, as the server
 * does for changes that are sent later (times are "YYYY-MM-DD HH:MM:SS" in UTC).
 */
export function applyOps(marks: readonly Mark[], ops: readonly QueuedMark[], keepNewer = false): Mark[] {
  const byId = new Map(marks.map((m) => [m.id, m]))
  for (const op of ops) {
    const old = byId.get(op.id)
    if (op.op === 'delete') byId.delete(op.id)
    else if (op.mark && !(keepNewer && old && old.updated_at > op.mark.updated_at))
      byId.set(op.id, old ? { ...op.mark, created_at: old.created_at } : op.mark)
  }
  return [...byId.values()].sort(compareMarks)
}

const FIELDS = ['id', 'kind', 'locator', 'percent', 'label', 'quote', 'text', 'created_at', 'updated_at'] as const

export function sameMarks(a: readonly Mark[], b: readonly Mark[]): boolean {
  return a.length === b.length && a.every((m, i) => m === b[i] || FIELDS.every((f) => m[f] === b[i][f]))
}

/** Cuts a string to at most `bytes` bytes of UTF-8, between characters. */
export function clip(s: string, bytes: number): string {
  const enc = new TextEncoder()
  if (enc.encode(s).length <= bytes) return s
  let out = ''
  let size = 0
  for (const ch of s) {
    size += enc.encode(ch).length
    if (size > bytes) break
    out += ch
  }
  return out
}

/** A random UUID (v4). crypto.randomUUID only exists on https and localhost. */
export function newMarkId(): string {
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID()
  const b = crypto.getRandomValues(new Uint8Array(16))
  b[6] = (b[6] & 0x0f) | 0x40
  b[8] = (b[8] & 0x3f) | 0x80
  const hex = Array.from(b, (n) => n.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}
