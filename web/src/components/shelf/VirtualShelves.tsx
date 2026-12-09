import { useWindowVirtualizer, defaultRangeExtractor, type Range } from '@tanstack/react-virtual'
import { memo, useCallback, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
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
const FALLBACK: Record<string, number> = { shelf: 262, head: 44, note: 40, wait: 262 }
const sizeKey = (kind: string, compact: boolean) => `${kind}${compact ? 'c' : 'd'}`

/**
 * Shelves of any number of items (and sections) for a page that scrolls the window. Only the rows near the viewport
 * exist in the DOM; the rest is a correctly sized empty space, so 10,000 items scroll like 10. Rows are absolutely
 * placed and never clip: a fanned series bundle reaches over its neighbours, and the row under the pointer stacks
 * above the others.
 */
export function VirtualShelves<T>({ sections, size, keyOf, entry, restoreKey }: { sections: ShelfSection<T>[]; size: (item: T, compact: boolean) => number; keyOf: (item: T) => string | number; entry: (item: T) => ShelfEntry; restoreKey: string }) {
  const box = useRef<HTMLDivElement>(null)
  const width = useWidth(box)
  const compact = useMedia(COMPACT_QUERY)

  const rows = useMemo(() => {
    const out: Row<T>[] = []
    // Nothing is split before the width is known (everything would land on one row).
    if (!width) return out
    const m = shelfMetrics(compact)
    sections.forEach((s, i) => {
      if (s.head) out.push({ kind: 'head', key: `h${s.key}`, node: s.head, first: i === 0 })
      if (s.note) out.push({ kind: 'note', key: `n${s.key}`, node: s.note })
      else if (!s.items) out.push({ kind: 'wait', key: `w${s.key}` })
      else for (const row of splitRows(s.items, width, (it) => size(it, compact), m.gap, m.pad)) out.push({ kind: 'shelf', key: `${s.key}:${keyOf(row[0])}`, label: s.label, items: row })
    })
    return out
  }, [sections, width, compact, size, keyOf])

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
    estimateSize: (i) => known.get(sizeKey(rows[i].kind, compact)) ?? FALLBACK[rows[i].kind],
    getItemKey: (i) => rows[i].key,
    overscan: 5,
    scrollMargin: margin,
    rangeExtractor,
    measureElement: (el, entry) => {
      const h = Math.round(entry?.borderBoxSize?.[0]?.blockSize ?? el.getBoundingClientRect().height)
      const kind = (el as HTMLElement).dataset.kind
      if (kind && h > 0) known.set(sizeKey(kind, compact), h)
      return h
    },
  })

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
    <div ref={box} className="vshelves" style={{ height: v.getTotalSize() }}>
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
