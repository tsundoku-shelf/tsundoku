/** A rectangle on screen, in viewport coordinates. */
export type Box = { left: number; top: number; right: number; bottom: number }
export type Place = { left: number; top: number; above: boolean; origin: string }

const GAP = 10
export const PLACE_MARGIN = 8

/** Puts a card of w x h px above or below `rect`, whichever has room, and keeps it on screen. */
export function place(rect: Box, w: number, h: number): Place {
  const vw = window.innerWidth
  const vh = window.innerHeight
  const cx = (rect.left + rect.right) / 2
  const left = Math.max(PLACE_MARGIN, Math.min(cx - w / 2, vw - w - PLACE_MARGIN))
  const roomAbove = rect.top - GAP - PLACE_MARGIN
  const roomBelow = vh - rect.bottom - GAP - PLACE_MARGIN
  const above = h <= roomAbove || roomAbove > roomBelow
  const top = above ? Math.max(PLACE_MARGIN, rect.top - GAP - h) : Math.min(vh - h - PLACE_MARGIN, rect.bottom + GAP)
  return { left, top: Math.max(PLACE_MARGIN, top), above, origin: `${Math.round(cx - left)}px ${above ? '100%' : '0%'}` }
}
