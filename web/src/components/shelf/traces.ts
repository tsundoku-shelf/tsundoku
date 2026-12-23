import type { Book, Series } from '../../api/books'

/** Where a volume stands for the reader: untouched, being read (a ribbon), finished (dog-ear, worn edges). */
export type ReadState = 'unread' | 'started' | 'read'

export function readState(book: Pick<Book, 'progress'>): ReadState {
  return stateOf(book.progress?.percent ?? 0)
}

/** readState of a bare percentage (0..1), as in Series.volume_progress. */
export function stateOf(p: number): ReadState {
  return p >= 0.999 ? 'read' : p > 0 ? 'started' : 'unread'
}

/** Manga reads right to left: the spine is on the right, so the ribbon, the dog-ear and the other traces switch sides.
 * A series can say so itself (reading_direction), otherwise the kind of the library decides. */
export function isRtl(book: Pick<Book, 'library_kind'>, series?: Pick<Series, 'reading_direction'> | null) {
  const dir = series?.reading_direction
  if (dir === 'rtl') return true
  if (dir === 'ltr') return false
  return book.library_kind === 'manga'
}

/** A tilt below one degree, derived from the id so a volume always stands the same way. */
export function tiltOf(id: number): number {
  let h = Math.imul(id ^ 0x9e3779b9, 0x85ebca6b)
  h ^= h >>> 13
  h = Math.imul(h, 0xc2b2ae35)
  h ^= h >>> 16
  return (((h >>> 0) % 1000) / 1000 - 0.5) * 1.4 // -0.7 .. 0.7 degrees
}

/** Black or white text for a background colour ("#rrggbb"), by its luminance. Unknown colours give undefined. */
export function inkOn(hex: string | undefined): string | undefined {
  const m = hex && /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(hex)
  if (!m) return undefined
  const [r, g, b] = [m[1], m[2], m[3]].map((x) => parseInt(x, 16) / 255)
  return 0.2126 * r + 0.7152 * g + 0.0722 * b > 0.55 ? '#22211f' : '#f7f5f0'
}

/** A usable cover colour from the server, or undefined. */
export function validColor(hex: string | undefined): string | undefined {
  return hex && /^#[0-9a-f]{6}$/i.test(hex) ? hex : undefined
}
