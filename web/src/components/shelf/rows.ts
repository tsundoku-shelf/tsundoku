import { useEffect, useState, type RefObject } from 'react'

/** Width of an element, kept up to date (0 until measured). */
export function useWidth(ref: RefObject<HTMLElement | null>) {
  const [width, setWidth] = useState(0)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const ro = new ResizeObserver(([e]) => setWidth(Math.floor(e.contentRect.width)))
    ro.observe(el)
    setWidth(Math.floor(el.clientWidth))
    return () => ro.disconnect()
  }, [ref])
  return width
}

/**
 * Splits items onto shelf rows that fit a width. `sizeOf` gives an item's width in px (an upper bound
 * is fine). Before the width is known everything lands on one row.
 */
export function splitRows<T>(items: T[], width: number, sizeOf: (item: T) => number, gap = 18, pad = 32, max = Infinity): T[][] {
  if (!width) return items.length ? [items] : []
  const rows: T[][] = []
  let row: T[] = []
  let used = pad
  for (const item of items) {
    const w = sizeOf(item)
    const next = row.length ? used + gap + w : used + w
    if (row.length && (next > width || row.length >= max)) {
      rows.push(row)
      row = []
      used = pad
    }
    used = row.length ? used + gap + w : used + w
    row.push(item)
  }
  if (row.length) rows.push(row)
  return rows
}
