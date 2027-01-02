// A vertical swipe along the left edge of the page changes how dark the night light is (touch and pen).
// It only watches: nothing is stopped, and the page turner ignores a vertical drag by itself.
import { useEffect } from 'react'
import { flushNight, getOn, getPrefs, swipeDim, swipeNight } from './night'

const EDGE = 64
const EDGE_SHARE = 0.15
const TOP = 40
/** Like the page turner: the direction is decided at this distance. */
const SLOP = 8
/** A finger resting this long is a long press, not a swipe. */
const HOLD_MS = 450
/** Things of their own, places that scroll natively, a zoomed page and text selection. */
const NOT_HERE = 'button, a, input, .turn-root.scroll, .webtoon, .bk-scroll, .rd-sp, [data-zoomed], .reader[data-select="true"]'

/** `onValue` gets the value while swiping, and null when the swipe ends. */
export function useEdgeSwipe(onValue: (value: number | null) => void) {
  useEffect(() => {
    let g: { id: number; x: number; y: number; t: number; target: Element; swipe: { start: number; keep: number; last: number } | null } | null = null
    const end = () => {
      if (g?.swipe) {
        flushNight()
        onValue(null)
      }
      g = null
    }
    const down = (e: PointerEvent) => {
      // Also when a second finger comes down: the swipe ends, what it has set stays.
      end()
      if (!e.isPrimary || (e.pointerType !== 'touch' && e.pointerType !== 'pen')) return
      if (e.clientX > Math.min(EDGE, window.innerWidth * EDGE_SHARE) || e.clientY <= TOP) return
      const target = e.target as Element
      if (!target.closest?.('.rd-stage') || target.closest(NOT_HERE)) return
      g = { id: e.pointerId, x: e.clientX, y: e.clientY, t: e.timeStamp, target, swipe: null }
    }
    const move = (e: PointerEvent) => {
      if (!g || g.id !== e.pointerId) return
      const dx = e.clientX - g.x
      const dy = e.clientY - g.y
      if (!g.swipe) {
        if (Math.hypot(dx, dy) < SLOP) return
        // Asked again here: a long press may have started text selection in the meantime.
        if (e.timeStamp - g.t > HOLD_MS || Math.abs(dy) <= Math.abs(dx) * 1.2 || g.target.closest(NOT_HERE)) {
          g = null
          return
        }
        const { dim } = getPrefs()
        const start = getOn() ? dim : 0
        g.swipe = { start, keep: dim, last: start }
      }
      const s = g.swipe
      const value = swipeDim(s.start, dy, window.innerHeight)
      if (value !== s.last) swipeNight(value, s.keep)
      s.last = value
      onValue(value)
    }
    const up = (e: PointerEvent) => {
      if (g?.id === e.pointerId) end()
    }
    const options = { capture: true, passive: true }
    window.addEventListener('pointerdown', down, options)
    window.addEventListener('pointermove', move, options)
    window.addEventListener('pointerup', up, options)
    window.addEventListener('pointercancel', up, options)
    return () => {
      window.removeEventListener('pointerdown', down, options)
      window.removeEventListener('pointermove', move, options)
      window.removeEventListener('pointerup', up, options)
      window.removeEventListener('pointercancel', up, options)
    }
  }, [onValue])
}
