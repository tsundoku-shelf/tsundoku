import { useEffect, useState } from 'react'
import type { Series } from '../../api'

/** Number of colour pairs a theme defines as --spine-N-bg / --spine-N-fg. */
export const SPINE_PALETTE = 8
/** A series bundle shows one book per volume, at most this many. */
export const MAX_SPINES = 6

/** Spines shown for a series. */
export function spineCount(series: Series) {
  return Math.max(1, Math.min(MAX_SPINES, series.book_count))
}

/** Height of each spine relative to the shelf height; neighbours differ, volume 1 is the tallest. */
export const SPINE_HEIGHTS = [1, 0.933, 0.973, 0.907, 0.96, 0.92]

/** Phones and narrow windows: smaller books and a tighter fan (keep in sync with shelf.css). */
export const COMPACT_QUERY = '(max-width: 720px)'
/** Pointer devices that can hover, and no wish for reduced motion: the bundle turns and fans out. */
export const FAN_QUERY = '(hover: hover) and (prefers-reduced-motion: no-preference)'

/** Live result of a media query. */
export function useMedia(query: string) {
  const [match, setMatch] = useState(() => window.matchMedia(query).matches)
  useEffect(() => {
    const mq = window.matchMedia(query)
    const on = () => setMatch(mq.matches)
    on()
    mq.addEventListener('change', on)
    return () => mq.removeEventListener('change', on)
  }, [query])
  return match
}

/** Spine width, cover width and gaps in px at the default shelf height, for packing rows. */
export function shelfMetrics(compact: boolean) {
  return compact
    ? { spine: 20, cover: 75, gap: 10, pad: 16, minItem: 64 }
    : { spine: 26, cover: 100, gap: 18, pad: 32, minItem: 76 }
}
