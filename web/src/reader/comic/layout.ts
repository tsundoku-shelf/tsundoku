import type { PageInfo } from '../types'

/** What is shown at once: a page, two pages meeting at the spine, or one wide page across both. */
export type Spread = {
  /** Pages in reading order (ascending page number). */
  pages: PageInfo[]
  slots: 1 | 2
  /** One wide image (a double-page artwork) shown across both slots. */
  wide: boolean
  first: number
  last: number
  /** Phone, "separate": one half of a double-page artwork (the file is shown twice, half each). */
  half?: 'left' | 'right'
  /**
   * Double mode, a lone page: the screen side that stays empty (the desk shows there), so the spread keeps two
   * slots and turns like any other. A closed book: the cover on the front side, a lone last page on the back side.
   */
  blank?: 'left' | 'right'
}

export const isWide = (p: PageInfo) => p.width > p.height && p.height > 0
/** A whole double-page artwork on a single-page screen (phone, "together"). */
export const isArt = (s: Spread) => !s.half && s.pages.length === 1 && isWide(s.pages[0])

/**
 * Groups pages into spreads. Wide pages stand alone as a spread in double mode. With `split`
 * (phone, one page per screen) a wide page becomes two screens, in reading order. In double mode a lone page
 * keeps two slots with one side empty (`blank`): the cover lies on the front side of a closed book (right for
 * left to right, left for right to left), any other lone page on the side where it falls in a pair.
 */
export function buildSpreads(pages: PageInfo[], double: boolean, coverAlone: boolean, split?: { rtl: boolean }, rtl = false): Spread[] {
  const out: Spread[] = []
  const push = (ps: PageInfo[], wide = false, half?: 'left' | 'right', blank?: 'left' | 'right') =>
    out.push({ pages: ps, slots: wide || blank || ps.length === 2 ? 2 : 1, wide, first: ps[0].n, last: ps[ps.length - 1].n, ...(half ? { half } : {}), ...(blank ? { blank } : {}) })
  if (!double) {
    for (const p of pages) {
      if (split && isWide(p)) {
        const order = split.rtl ? (['right', 'left'] as const) : (['left', 'right'] as const)
        for (const half of order) push([p], false, half)
      } else push([p])
    }
    return out
  }
  let i = 0
  if (coverAlone && pages.length > 0 && !isWide(pages[0])) {
    push([pages[0]], false, undefined, rtl ? 'right' : 'left')
    i = 1
  }
  while (i < pages.length) {
    const p = pages[i]
    const next = pages[i + 1]
    if (isWide(p)) {
      push([p], true)
      i += 1
    } else if (next && !isWide(next)) {
      push([p, next])
      i += 2
    } else {
      push([p], false, undefined, rtl ? 'left' : 'right')
      i += 1
    }
  }
  return out
}

/** Typical width/height of a single page: the median of the portrait pages. */
export function pageRatio(pages: PageInfo[]): number {
  const r = pages.filter((p) => p.width > 0 && p.height > 0 && p.width <= p.height).map((p) => p.width / p.height)
  if (r.length === 0) return 0.7
  r.sort((a, b) => a - b)
  return r[Math.floor(r.length / 2)]
}

/** Index of the spread holding `page`; `sub` picks the second half of a split artwork. */
export function spreadIndexOf(spreads: Spread[], page: number, sub = 0): number {
  const i = spreads.findIndex((s) => page <= s.last)
  if (i < 0) return Math.max(0, spreads.length - 1)
  return sub > 0 && spreads[i + sub]?.first === spreads[i].first ? i + sub : i
}

export type Dimensions = {
  /** Page box (image area plus number strip) in px. */
  pageW: number
  pageH: number
  /** Set when the pages are taller than the viewport and the stage scrolls. */
  contentH?: number
  top?: number
}

/** Height of the strip under each page that holds the page number (none when numbers are off). */
export const NUM_H = 22

/** Size of one page box so that a spread of `slots` pages fits (fit height) or fills the width (fit width). */
export function pageDimensions(w: number, h: number, ratio: number, slots: 1 | 2, fit: 'height' | 'width', numbers = true): Dimensions {
  const numH = numbers ? NUM_H : 0
  const padX = w < 700 ? 0 : 24
  const padY = Math.round(Math.min(28, Math.max(8, h * 0.03)))
  const fitW = (w - 2 * padX) / slots
  if (fit === 'width') {
    const pageW = Math.max(120, Math.floor(fitW))
    const pageH = Math.round(pageW / ratio) + numH
    return pageH + 48 > h ? { pageW, pageH, contentH: pageH + 48, top: 24 } : { pageW, pageH }
  }
  const availH = Math.max(160, h - 2 * padY)
  let pageW = Math.floor((availH - numH) * ratio)
  if (pageW > fitW) pageW = Math.floor(fitW)
  pageW = Math.max(80, pageW)
  return { pageW, pageH: Math.round(pageW / ratio) + numH }
}

/** One page per screen on a phone: fitted to the width, or to the height when the page is taller than the screen. The page number lies on the page. */
export function phoneDimensions(w: number, h: number, ratio: number): Dimensions {
  const pageW = Math.max(80, Math.min(Math.floor(w), Math.floor(h * ratio)))
  return { pageW, pageH: Math.round(pageW / ratio) }
}
