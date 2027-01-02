// Pinch and double-tap zoom for the phone page view. One element (the zoom layer) carries the
// transform; during gestures only its style is written, React never re-renders per frame.
//
// The wrapper listens in the capture phase and keeps the pointers it uses away from the page turner:
//  - at 1x a single finger passes through (swipe and tap zones of the turner), except for the second
//    tap of a double tap in the middle zone;
//  - a second finger cancels the turner's drag and starts a pinch;
//  - while zoomed, one finger pans and page turning is off.
import { useEffect, useLayoutEffect, useRef, type ReactNode } from 'react'

const ZMAX = 4
const RUBBER_MAX = 5
const RUBBER_MIN = 0.8
const SNAP = 1.1
const DOUBLE_TAP_ZOOM = 2
const TAP_MS = 350
const DOUBLE_MS = 300
const SLOP = 10
const EASE = 'cubic-bezier(.2,.8,.2,1)'

/** Scale during a pinch: free between 1 and 4, increasingly stiff towards 0.8 and 5. */
const rubberScale = (r: number) => {
  if (r < 1) return 1 - (1 - RUBBER_MIN) * (1 - Math.exp(-(1 - r) * 5))
  if (r > ZMAX) return ZMAX + (RUBBER_MAX - ZMAX) * (1 - Math.exp(-(r - ZMAX)))
  return r
}
/** Distance beyond an edge shown while panning. */
const soft = (over: number) => 60 * (1 - Math.exp(-over / 120))

type Props = {
  enabled: boolean
  /** Page box in px, centred in the layer: panning is clamped to it. */
  boxW: number
  boxH: number
  /** The zoom resets when this changes (another page). */
  resetKey: unknown
  reduced: boolean
  /** A single tap while zoomed (the caller delays it like the middle tap of the turner). */
  onTap: () => void
  /** A second tap is following: drop the pending single tap. */
  onCancelTap: () => void
  onZoomed: (zoomed: boolean) => void
  /** The scale after a gesture has settled (not during a pinch); engines that draw vectors re-render sharper. */
  onScale?: (scale: number) => void
  children: ReactNode
}

type Mode = 'idle' | 'free' | 'pan' | 'pinch' | 'dead'
type Pt = { x: number; y: number }

export function ZoomLayer(props: Props) {
  const wrap = useRef<HTMLDivElement>(null)
  const layer = useRef<HTMLDivElement>(null)
  const P = useRef(props)
  useLayoutEffect(() => {
    P.current = props
  })
  const T = useRef({ s: 1, x: 0, y: 0 })
  const reset = useRef<() => void>(() => {})

  useLayoutEffect(() => {
    reset.current()
  }, [props.resetKey, props.enabled])

  useEffect(() => {
    const el = wrap.current
    const lay = layer.current
    if (!el || !lay || !props.enabled) return
    const ptr = new Map<number, Pt>()
    let mode: Mode = 'idle'
    let rect = el.getBoundingClientRect()
    let tap: { id: number; x: number; y: number; t: number; moved: boolean; dbl: boolean } | null = null
    let last: { t: number; x: number; y: number } | null = null
    let pan = { x: 0, y: 0, tx: 0, ty: 0 }
    let pinch = { dist: 1, s: 1, ax: 0, ay: 0 }
    let zoomed = false
    let injecting = false

    const write = () => {
      const { s, x, y } = T.current
      lay.style.transform = s === 1 && x === 0 && y === 0 ? '' : `translate3d(${x}px,${y}px,0) scale(${s})`
    }
    const notify = () => {
      const z = T.current.s > 1.001
      if (z !== zoomed) {
        zoomed = z
        el.toggleAttribute('data-zoomed', z)
        P.current.onZoomed(z)
      }
    }
    const set = (s: number, x: number, y: number, animate: boolean) => {
      T.current = { s, x, y }
      if (animate && !P.current.reduced) {
        lay.style.transition = `transform 280ms ${EASE}`
        const done = () => {
          lay.style.transition = ''
          lay.removeEventListener('transitionend', done)
        }
        lay.addEventListener('transitionend', done)
      } else lay.style.transition = ''
      write()
      notify()
      P.current.onScale?.(s)
    }
    reset.current = () => {
      ptr.clear()
      tap = null
      last = null
      mode = 'idle'
      set(1, 0, 0, false)
    }

    /** Allowed range of the translation for a scale: the page box may not leave the screen. */
    const bounds = (s: number) => {
      const W = el.clientWidth
      const H = el.clientHeight
      const { boxW, boxH } = P.current
      const axis = (size: number, box: number) => {
        if (s * box <= size) {
          const c = (size / 2) * (1 - s)
          return [c, c] as const
        }
        const lo = (size - box) / 2
        return [size - s * (lo + box), -s * lo] as const
      }
      return { x: axis(W, boxW), y: axis(H, boxH) }
    }
    const clamp = (v: number, [lo, hi]: readonly [number, number]) => Math.min(hi, Math.max(lo, v))
    const rubber = (v: number, [lo, hi]: readonly [number, number]) => (v < lo ? lo - soft(lo - v) : v > hi ? hi + soft(v - hi) : v)

    const settle = () => {
      const { s, x, y } = T.current
      if (s < SNAP) return set(1, 0, 0, true)
      const ns = Math.min(ZMAX, s)
      const b = bounds(ns)
      // Keep the point under the screen centre fixed when the scale snaps back.
      const k = ns / s
      const cx = el.clientWidth / 2
      const cy = el.clientHeight / 2
      set(ns, clamp(cx - (cx - x) * k, b.x), clamp(cy - (cy - y) * k, b.y), true)
    }

    const toggle = (px: number, py: number) => {
      if (T.current.s > 1.001) return set(1, 0, 0, true)
      const b = bounds(DOUBLE_TAP_ZOOM)
      set(DOUBLE_TAP_ZOOM, clamp(px - DOUBLE_TAP_ZOOM * px, b.x), clamp(py - DOUBLE_TAP_ZOOM * py, b.y), true)
    }

    const stop = (e: Event) => e.stopPropagation()

    /** Tell the page turner that its pointer is gone, so it drops a drag it already started. */
    const cancelTurner = (id: number) => {
      const t = el.querySelector('.turn-root')
      if (!t) return
      injecting = true
      t.dispatchEvent(new PointerEvent('pointercancel', { pointerId: id, pointerType: 'touch', bubbles: true }))
      injecting = false
    }

    const onDown = (e: PointerEvent) => {
      if (injecting || (e.pointerType === 'mouse' && e.button !== 0)) return
      if ((e.target as HTMLElement).closest('button, a, input, select, textarea')) return
      lay.style.transition = ''
      rect = el.getBoundingClientRect()
      const p = { x: e.clientX - rect.left, y: e.clientY - rect.top }
      ptr.set(e.pointerId, p)
      if (ptr.size >= 2) {
        if (mode === 'free' && tap) cancelTurner(tap.id)
        if (mode !== 'pinch') {
          const [a, b] = [...ptr.values()]
          const { s, x, y } = T.current
          const mx = (a.x + b.x) / 2
          const my = (a.y + b.y) / 2
          pinch = { dist: Math.max(1, Math.hypot(a.x - b.x, a.y - b.y)), s, ax: (mx - x) / s, ay: (my - y) / s }
        }
        mode = 'pinch'
        tap = null
        last = null
        P.current.onCancelTap()
        stop(e)
        return
      }
      const f = p.x / Math.max(1, rect.width)
      const zoomedNow = T.current.s > 1.001
      const near = !!last && e.timeStamp - last.t < DOUBLE_MS && Math.hypot(p.x - last.x, p.y - last.y) < 40
      const dbl = near && (zoomedNow || (f >= 0.3 && f <= 0.7))
      tap = { id: e.pointerId, x: p.x, y: p.y, t: e.timeStamp, moved: false, dbl }
      if (dbl) P.current.onCancelTap()
      if (dbl || zoomedNow) {
        mode = 'pan'
        pan = { x: p.x, y: p.y, tx: T.current.x, ty: T.current.y }
        try {
          el.setPointerCapture(e.pointerId)
        } catch {
          // not capturable
        }
        stop(e)
      } else mode = 'free'
    }

    const onMove = (e: PointerEvent) => {
      const p = ptr.get(e.pointerId)
      if (!p || injecting) return
      p.x = e.clientX - rect.left
      p.y = e.clientY - rect.top
      if (mode === 'pinch') {
        stop(e)
        if (ptr.size < 2) return
        const [a, b] = [...ptr.values()]
        const mx = (a.x + b.x) / 2
        const my = (a.y + b.y) / 2
        const s = rubberScale((pinch.s * Math.hypot(a.x - b.x, a.y - b.y)) / pinch.dist)
        T.current = { s, x: mx - s * pinch.ax, y: my - s * pinch.ay }
        write()
        return
      }
      if (tap && tap.id === e.pointerId && Math.hypot(p.x - tap.x, p.y - tap.y) > SLOP) tap.moved = true
      if (mode === 'pan') {
        stop(e)
        const s = T.current.s
        if (s <= 1.001) return
        const b = bounds(s)
        T.current = { s, x: rubber(pan.tx + p.x - pan.x, b.x), y: rubber(pan.ty + p.y - pan.y, b.y) }
        write()
      } else if (mode === 'dead') stop(e)
    }

    const onUp = (e: PointerEvent) => {
      if (injecting || !ptr.has(e.pointerId)) return
      const p = ptr.get(e.pointerId)!
      ptr.delete(e.pointerId)
      if (mode === 'pinch') {
        stop(e)
        if (ptr.size >= 2) return
        settle()
        const rest = [...ptr.values()][0]
        if (rest && T.current.s > 1.001) {
          mode = 'pan'
          pan = { x: rest.x, y: rest.y, tx: T.current.x, ty: T.current.y }
        } else mode = ptr.size ? 'dead' : 'idle'
        return
      }
      if (mode === 'dead') {
        stop(e)
        if (ptr.size === 0) mode = 'idle'
        return
      }
      const was = mode
      if (was === 'pan') stop(e)
      const t = tap
      tap = null
      mode = ptr.size ? 'dead' : 'idle'
      if (!t || t.id !== e.pointerId) {
        if (was === 'pan' && T.current.s > 1.001) settle()
        return
      }
      const isTap = e.type === 'pointerup' && !t.moved && e.timeStamp - t.t < TAP_MS
      if (isTap) {
        if (t.dbl) {
          last = null
          toggle(t.x, t.y)
        } else {
          const f = p.x / Math.max(1, rect.width)
          last = was === 'pan' || (f >= 0.3 && f <= 0.7) ? { t: e.timeStamp, x: t.x, y: t.y } : null
          if (was === 'pan') P.current.onTap()
        }
      } else {
        last = null
        if (was === 'pan' && T.current.s > 1.001) settle()
      }
    }

    el.addEventListener('pointerdown', onDown, true)
    el.addEventListener('pointermove', onMove, true)
    el.addEventListener('pointerup', onUp, true)
    el.addEventListener('pointercancel', onUp, true)
    return () => {
      el.removeEventListener('pointerdown', onDown, true)
      el.removeEventListener('pointermove', onMove, true)
      el.removeEventListener('pointerup', onUp, true)
      el.removeEventListener('pointercancel', onUp, true)
      reset.current = () => {}
      T.current = { s: 1, x: 0, y: 0 }
      lay.style.transition = ''
      lay.style.transform = ''
      el.removeAttribute('data-zoomed')
      if (zoomed) P.current.onZoomed(false)
    }
  }, [props.enabled])

  return (
    <div ref={wrap} className="ph-zoom">
      <div ref={layer} className="ph-zoom-layer">
        {props.children}
      </div>
    </div>
  )
}
