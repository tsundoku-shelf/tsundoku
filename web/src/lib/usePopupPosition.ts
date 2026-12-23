import { useCallback, useEffect, useRef, type RefObject } from 'react'

// Placement of the popup lists: fixed boxes in a portal, below their anchor or above it when there is no room.

/** Free space kept to the edges of the viewport. */
export const POPUP_MARGIN = 8
/** Space between the anchor and the popup. */
const GAP = 6

export type PopupPlacement = { above: boolean; maxHeight: number; top?: number; bottom?: number }

/**
 * The vertical placement: above only if the popup does not fit below and there is more room above.
 * `natural` is the height the content asks for; `minHeight` is kept even when the room is smaller.
 */
export function popupPlacement(anchor: { top: number; bottom: number }, natural: number, viewportHeight: number, { minHeight, maxHeight }: { minHeight: number; maxHeight: number }): PopupPlacement {
  const wanted = Math.min(maxHeight, natural)
  const below = viewportHeight - anchor.bottom - GAP - POPUP_MARGIN
  const over = anchor.top - GAP - POPUP_MARGIN
  const above = wanted > below && over > below
  return { above, maxHeight: Math.max(minHeight, Math.min(maxHeight, above ? over : below)), ...(above ? { bottom: viewportHeight - anchor.top + GAP } : { top: anchor.bottom + GAP }) }
}

/** The left edge of a popup of `width` that starts at the anchor but stays inside the viewport. */
export function popupLeft(anchorLeft: number, width: number, viewportWidth: number): number {
  return Math.min(Math.max(anchorLeft, POPUP_MARGIN), Math.max(POPUP_MARGIN, viewportWidth - POPUP_MARGIN - width))
}

/** Natural height of a panel: content plus the border (scrollHeight leaves it out). */
export const naturalHeight = (panel: HTMLElement) => panel.scrollHeight + (panel.offsetHeight - panel.clientHeight)

/**
 * Keeps an open popup in place: the returned `place` measures and hands the result of `compute` to
 * `setPos`; it runs again on scroll (not inside the panel) and resize, and `onOutside` is called for a
 * pointer down outside anchor and panel. The caller calls `place` when it opens or its content changes.
 * `compute` must be stable.
 */
export function usePopupPosition<P>(open: boolean, anchor: RefObject<HTMLElement | null>, panel: RefObject<HTMLElement | null>, compute: (anchor: DOMRect, panel: HTMLElement) => P, setPos: (pos: P) => void, onOutside: () => void) {
  const outside = useRef(onOutside)
  useEffect(() => {
    outside.current = onOutside
  })

  const place = useCallback(() => {
    const a = anchor.current
    const p = panel.current
    if (!a || !p) return
    setPos(compute(a.getBoundingClientRect(), p))
  }, [anchor, panel, compute, setPos])

  useEffect(() => {
    if (!open) return
    const onScroll = (e: Event) => {
      if (panel.current && e.target instanceof Node && panel.current.contains(e.target)) return
      place()
    }
    const onDown = (e: PointerEvent) => {
      const n = e.target as Node
      if (!panel.current?.contains(n) && !anchor.current?.contains(n)) outside.current()
    }
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', place)
    document.addEventListener('pointerdown', onDown)
    return () => {
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', place)
      document.removeEventListener('pointerdown', onDown)
    }
  }, [open, anchor, panel, place])

  return place
}
