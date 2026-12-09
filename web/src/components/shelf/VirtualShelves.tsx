import { useWindowVirtualizer, defaultRangeExtractor, type Range } from '@tanstack/react-virtual'
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode, type RefObject } from 'react'
import { useNavigationType } from 'react-router'
import { splitRows, useWidth } from './rows'
import { recallScroll, rememberScroll } from './scrollMemory'
import { Shelf, type ShelfEntry } from './Shelf'
import { COMPACT_QUERY, shelfMetrics, useMedia } from './spines'

/** One block of the page: an optional header, then its items on shelves (or a note / a placeholder while loading). */
export type ShelfSection<T> = {
  key: string | number
  head?: ReactNode
  /** Accessible name of the shelves of the section. */
  label?: string
  /** undefined while loading. */
  items?: T[]
  /** Shown instead of the shelves (an error, "nothing here"). */
  note?: ReactNode
}

type Row<T> =
  | { kind: 'head'; key: string; node: ReactNode; first: boolean }
  | { kind: 'note'; key: string; node: ReactNode }
  | { kind: 'wait'; key: string }
  | { kind: 'shelf'; key: string; label?: string; items: T[] }

/** Heights measured so far, per kind of row and breakpoint: later rows are estimated with them, so the scrollbar is
 * right (and a restored scroll position lands where it was) before they are rendered. */
const known = new Map<string, number>()

/** What a parent can ask of the shelves: bring the head of a section to the top of the window. */
export type ShelvesHandle = { scrollToSection: (key: string | number) => void }
const FALLBACK: Record<string, number> = { shelf: 292, head: 44, note: 40, wait: 292 }
const sizeKey = (kind: string, compact: boolean, tiles: boolean) => `${tiles ? 't' : ''}${kind}${compact ? 'c' : 'd'}`

/**
 * Shelves of any number of items (and sections) for a page that scrolls the window. Only the rows near the viewport
 * exist in the DOM; the rest is a correctly sized empty space, so 10,000 items scroll like 10. Rows are absolutely
 * placed and never clip: a fanned series bundle reaches over its neighbours, and the row under the pointer stacks
 * above the others.
 */
export function VirtualShelves<T>({
  sections,
  size,
  keyOf,
  entry,
  restoreKey,
  tile,
  fit,
  handle,
  scrollPad = 0,
  onActive,
}: {
  sections: ShelfSection<T>[]
  size: (item: T, compact: boolean) => number
  keyOf: (item: T) => string | number
  entry: (item: T) => ShelfEntry
  restoreKey: string
  /** Items are tiles of one width: `tile(compact)` is the least width in px. As many as fit stand on a board, each widened to
   * fill it (CSS: `var(--tile-w)`), so the boards are full and the columns line up. `size` is not used then. */
  tile?: (compact: boolean) => number
  /** Adapts an item to the board width (a long series narrows its spines) before rows are packed. */
  fit?: (item: T, width: number, compact: boolean) => T
  /** Filled with commands for the parent. */
  handle?: RefObject<ShelvesHandle | null>
  /** Height in px of what sticks to the top of the window above the rows (the jump bar), so a jump does not hide under it. */
  scrollPad?: number
  /** Told the key of the section whose head was passed last while scrolling. */
  onActive?: (key: string) => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const width = useWidth(box)
  const compact = useMedia(COMPACT_QUERY)

  // Tiles: how many fit a board, and how wide each one is then.
  const tileW = useMemo(() => {
    if (!tile || !width) return 0
    const m = shelfMetrics(compact)
    const min = tile(compact)
    const n = Math.max(1, Math.floor((width - m.pad + m.gap) / (min + m.gap)))
    return Math.max(min, Math.floor((width - m.pad - (n - 1) * m.gap) / n))
  }, [tile, width, compact])

  const rows = useMemo(() => {
    const out: Row<T>[] = []
    // Nothing is split before the width is known (everything would land on one row).
    if (!width) return out
    const m = shelfMetrics(compact)
    const sizeOf = tile ? () => tile(compact) : (it: T) => size(it, compact)
    sections.forEach((s, i) => {
      if (s.head) out.push({ kind: 'head', key: `h${s.key}`, node: s.head, first: i === 0 })
      if (s.note) out.push({ kind: 'note', key: `n${s.key}`, node: s.note })
      else if (!s.items) out.push({ kind: 'wait', key: `w${s.key}` })
      else for (const row of splitRows(fit ? s.items.map((it) => fit(it, width, compact)) : s.items, width, sizeOf, m.gap, m.pad)) out.push({ kind: 'shelf', key: `${s.key}:${keyOf(row[0])}`, label: s.label, items: row })
    })
    return out
  }, [sections, width, compact, size, keyOf, tile, fit])

  // Where the list starts in the document (the page head above it can wrap differently per width).
  const [margin, setMargin] = useState(0)
  useLayoutEffect(() => {
    const measure = () => {
      if (box.current) setMargin(Math.round(box.current.getBoundingClientRect().top + window.scrollY))
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(document.body)
    return () => ro.disconnect()
  }, [])

  // The row with keyboard focus stays rendered while it is scrolled out, so Tab and the focus ring survive.
  const focused = useRef(-1)
  const rangeExtractor = useCallback((r: Range) => {
    const list = defaultRangeExtractor(r)
    const f = focused.current
    if (f >= 0 && f < r.count && !list.includes(f)) list.push(f)
    return list.sort((a, b) => a - b)
  }, [])

  const v = useWindowVirtualizer({
    count: rows.length,
    estimateSize: (i) => known.get(sizeKey(rows[i].kind, compact, !!tile)) ?? FALLBACK[rows[i].kind],
    getItemKey: (i) => rows[i].key,
    overscan: 5,
    scrollMargin: margin,
    rangeExtractor,
    scrollPaddingStart: scrollPad,
    measureElement: (el, entry) => {
      const h = Math.round(entry?.borderBoxSize?.[0]?.blockSize ?? el.getBoundingClientRect().height)
      const kind = (el as HTMLElement).dataset.kind
      if (kind && h > 0) known.set(sizeKey(kind, compact, !!tile), h)
      return h
    },
  })

  useEffect(() => {
    if (!handle) return
    handle.current = {
      scrollToSection: (key) => {
        const i = rows.findIndex((r) => r.key === `h${key}`)
        if (i >= 0) v.scrollToIndex(i, { align: 'start' })
      },
    }
    return () => {
      handle.current = null
    }
  }, [handle, rows, v])

  useEffect(() => {
    if (!onActive) return
    const heads = rows.map((r, i) => (r.kind === 'head' ? i : -1)).filter((i) => i >= 0)
    if (heads.length === 0) return
    let raf = 0
    const calc = () => {
      raf = 0
      const y = window.scrollY + scrollPad + 8
      let cur = heads[0]
      for (const i of heads) {
        const m = v.measurementsCache[i]
        if (m && m.start <= y) cur = i
        else break
      }
      onActive(rows[cur].key.slice(1))
    }
    const on = () => {
      if (!raf) raf = requestAnimationFrame(calc)
    }
    calc()
    window.addEventListener('scroll', on, { passive: true })
    return () => {
      window.removeEventListener('scroll', on)
      cancelAnimationFrame(raf)
    }
  }, [onActive, rows, scrollPad, v])

  // Back from a series page: scroll to where the list was, once it has its height.
  const nav = useNavigationType()
  const restored = useRef(false)
  useLayoutEffect(() => {
    if (restored.current || rows.length === 0) return
    restored.current = true
    const y = nav === 'POP' ? recallScroll(restoreKey) : undefined
    if (y && window.scrollY < 10) {
      window.scrollTo(0, y)
      // The rows around it are measured in the next frames and may shift the page; put it back while the user has not scrolled.
      let n = 0
      const again = () => {
        if (Math.abs(window.scrollY - y) > 1) window.scrollTo(0, y)
        if (++n < 4) requestAnimationFrame(again)
      }
      requestAnimationFrame(again)
    }
  }, [rows.length, nav, restoreKey])
  // Remembered while scrolling, not read on unmount: by then the page may already be shorter and have clamped it.
  useLayoutEffect(() => {
    const save = () => rememberScroll(restoreKey, window.scrollY)
    window.addEventListener('scroll', save, { passive: true })
    return () => window.removeEventListener('scroll', save)
  }, [restoreKey])

  return (
    <div ref={box} className="vshelves" style={{ height: v.getTotalSize(), ...(tileW ? ({ '--tile-w': `${tileW}px` } as CSSProperties) : null) }}>
      {v.getVirtualItems().map((vi) => {
        const row = rows[vi.index]
        if (!row) return null
        return (
          <div
            key={vi.key}
            ref={v.measureElement}
            data-index={vi.index}
            data-kind={row.kind}
            className={`vrow vrow-${row.kind}${row.kind === 'head' && !row.first ? ' vrow-gap' : ''}`}
            style={{ transform: `translateY(${vi.start - v.options.scrollMargin}px)` }}
            onFocusCapture={() => (focused.current = vi.index)}
            onBlurCapture={() => (focused.current = -1)}
          >
            {row.kind === 'shelf' ? <ShelfRow items={row.items} label={row.label} entry={entry} /> : row.kind === 'wait' ? <div className="shelf-skeleton" aria-busy /> : row.node}
          </div>
        )
      })}
    </div>
  )
}

const ShelfRow = memo(function ShelfRow<T>({ items, label, entry }: { items: T[]; label?: string; entry: (item: T) => ShelfEntry }) {
  return <Shelf label={label} entries={items.map(entry)} />
}) as <T>(p: { items: T[]; label?: string; entry: (item: T) => ShelfEntry }) => ReactNode
