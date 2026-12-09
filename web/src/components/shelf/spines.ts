import { useEffect, useState } from 'react'
import type { Series } from '../../api'

/** Number of colour pairs a theme defines as --spine-N-bg / --spine-N-fg. */
export const SPINE_PALETTE = 8
/** Volumes of a series: one spine each. */
export function spineCount(series: Series) {
  return Math.max(1, series.book_count)
}

/** Longer series do not fan out on hover (too many 3D layers and covers); the bundle only lifts. */
export const FAN_MAX = 12

/** Spacing assumed between spines when packing (the widest theme gap). */
const SPINE_GAP = 3

/** How a series is drawn so it fits one shelf row: spine width in px and number of spines (the last one reads "+N" if fewer than volumes). */
export type SpineFit = { sw: number; shown: number }

/** Fits n volumes into `avail` px: natural spine width if it fits (undefined), else narrower spines down to a minimum, else as many minimum-width spines as fit with "+N" on the last. */
export function fitSpines(n: number, avail: number, compact: boolean): SpineFit | undefined {
  const m = shelfMetrics(compact)
  if (avail <= 0 || n * m.spine + (n - 1) * SPINE_GAP <= avail) return undefined
  const min = compact ? 8 : 10
  const w = Math.floor((avail - (n - 1) * SPINE_GAP) / n)
  if (w >= min) return { sw: w, shown: n }
  const shown = Math.max(1, Math.min(n, Math.floor((avail + SPINE_GAP) / (min + SPINE_GAP))))
  return { sw: Math.max(min, Math.floor((avail - (shown - 1) * SPINE_GAP) / shown)), shown }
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
