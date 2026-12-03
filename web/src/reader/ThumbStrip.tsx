import { useMemo, useRef, type CSSProperties, type ReactNode } from 'react'
import type { Spread } from './comic/layout'
import { useSize } from './useSize'

// Pixel sizes of the strip, also exposed to reader.css as custom properties so both stay in sync.
const THUMB_W = 18
const THUMB_H = 26
const PAD = 3
const PAGE_GAP = 1
const ITEM_GAP = 10
/** Spreads shown on each side of the current one until the width is known. */
const FALLBACK_SIDE = 5

const vars = {
  '--thumb-w': `${THUMB_W}px`,
  '--thumb-h': `${THUMB_H}px`,
  '--thumb-pad': `${PAD}px`,
  '--thumb-page-gap': `${PAGE_GAP}px`,
  '--thumb-gap': `${ITEM_GAP}px`,
} as CSSProperties

const spreadWidth = (pages: number) => pages * THUMB_W + (pages - 1) * PAGE_GAP + 2 * PAD

/**
 * Range [lo, hi) of spreads around `index` that fits into `width` px. It grows alternately to
 * both sides and keeps filling from the other side once one side runs out.
 */
function thumbWindow(spreads: Spread[], index: number, width: number): [number, number] {
  const n = spreads.length
  if (n === 0) return [0, 0]
  if (width <= 0) return [Math.max(0, index - FALLBACK_SIDE), Math.min(n, index + FALLBACK_SIDE + 1)]
  let lo = index
  let hi = index + 1
  let used = spreadWidth(spreads[index].pages.length)
  let left = true
  while (lo > 0 || hi < n) {
    const useLeft = lo > 0 && (left || hi >= n)
    const next = useLeft ? lo - 1 : hi
    const w = ITEM_GAP + spreadWidth(spreads[next].pages.length)
    if (used + w > width) break
    used += w
    if (useLeft) lo = next
    else hi = next + 1
    left = !left
  }
  return [lo, hi]
}

/** Thumbnail strip of the desktop bottom bar; shows as many spreads as fit, centred on the current one. */
export function ThumbStrip({
  spreads,
  index,
  label,
  goToLabel,
  onGo,
  renderThumb,
}: {
  spreads: Spread[]
  index: number
  label: string
  goToLabel: (n: number) => string
  onGo: (i: number) => void
  renderThumb: (n: number) => ReactNode
}) {
  const ref = useRef<HTMLUListElement>(null)
  const { w } = useSize(ref)
  const [lo, hi] = useMemo(() => thumbWindow(spreads, index, w), [spreads, index, w])
  return (
    <ul ref={ref} className="rd-thumbs" style={vars} aria-label={label}>
      {spreads.slice(lo, hi).map((sp, k) => {
        const i = lo + k
        return (
          <li key={sp.first}>
            <button type="button" aria-label={goToLabel(sp.first)} aria-current={i === index ? 'page' : undefined} onClick={() => onGo(i)}>
              {sp.pages.map((p) => (
                <span key={p.n} className="rd-thumb">
                  {renderThumb(p.n)}
                </span>
              ))}
            </button>
          </li>
        )
      })}
    </ul>
  )
}
