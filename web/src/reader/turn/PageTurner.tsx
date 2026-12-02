// Page-turn engine. Content-agnostic: it positions "spreads" (one or two page slots of a fixed
// size), turns between them and handles taps, swipes and drags. What a spread contains is up to
// the caller (page images now, EPUB columns or PDF pages later) through renderSpread/renderFace.
//
// Performance rules: React renders the spreads index-1..index+1 and the curl layers once when a
// turn starts and once when it ends. While a finger drags or an animation runs, only transforms
// and clip paths of a handful of layers are written straight to the DOM in requestAnimationFrame.
import { useImperativeHandle, useLayoutEffect, useRef, useState, type CSSProperties, type PointerEvent as ReactPointerEvent, type ReactNode, type Ref, type RefObject } from 'react'
import { clampPoint, curlFrame, easeInOut, easeOut, type CurlSetup, type Pt } from './curl'

export type TurnSetting = 'auto' | 'curl' | 'slide' | 'off'
type Resolved = 'curl' | 'slide' | 'off'
export type Side = 'left' | 'right'

export type TurnerHandle = {
  /** Animated turn by whole spreads (+1 = forward in reading order). */
  turn: (delta: number) => void
  /** Instant jump. */
  goTo: (index: number) => void
}

export type TurnerProps = {
  ref?: Ref<TurnerHandle>
  count: number
  index: number
  onIndexChange: (index: number) => void
  /** Reading direction; reverses taps, swipes and the order of the cells. */
  rtl: boolean
  mode: TurnSetting
  /** No animation at all (prefers-reduced-motion). */
  reducedMotion: boolean
  /** 1 = one page, 2 = two pages side by side meeting at the spine. */
  slots: (index: number) => 1 | 2
  pageW: number
  pageH: number
  /** Height of the scrollable content when taller than the viewport (fit width); default: viewport. */
  contentH?: number
  /** Distance of the pages from the top of the content; default: centred. */
  top?: number
  renderSpread: (index: number) => ReactNode
  /** One page slot of a spread, drawn on the curling sheet. For a single page both sides return the page. */
  renderFace: (index: number, side: Side) => ReactNode
  /** Shade near the spine on curl faces (matches the gutter of the resting spread). */
  gutter: boolean
  /** Tap in the middle 40 %. */
  onMiddleTap: () => void
  /** A panel is open: the next tap only dismisses it. */
  blocked?: boolean
  onBlockedTap?: () => void
  labels: { prev: string; next: string }
  className?: string
}

type Drag = {
  id: number
  x: number
  y: number
  rect: DOMRect
  phase: 'pending' | 'slide' | 'curl' | 'ignore'
  sg: 1 | -1
  delta: number
  follow: boolean
  edge: boolean
  vx: number
  lastX: number
  lastT: number
  dx: number
}

type CurlState = { setup: CurlSetup; from: number; to: number; tap: boolean }
type Layers = {
  reveal?: HTMLElement | null
  front?: HTMLElement | null
  back?: HTMLElement | null
  matrix?: HTMLElement | null
  cast?: HTMLElement | null
  sheen?: HTMLElement | null
}

const SLIDE_MS = 340
const MOVE_SLOP = 8

function tween(ms: number, ease: (t: number) => number, frame: (e: number) => void, done: () => void) {
  const t0 = performance.now()
  let id = 0
  const tick = (now: number) => {
    const t = Math.min(1, (now - t0) / ms)
    frame(ease(t))
    if (t < 1) id = requestAnimationFrame(tick)
    else done()
  }
  id = requestAnimationFrame(tick)
  return () => cancelAnimationFrame(id)
}

const tx = (px: number) => `translate3d(${px}px,0,0)`

export function PageTurner(props: TurnerProps) {
  const { count, index, rtl, slots, pageW, pageH, contentH, top, renderSpread, renderFace, gutter, labels } = props
  const root = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const track = useRef<HTMLDivElement>(null)
  const layers = useRef<Layers>({})
  const [curl, setCurl] = useState<CurlState | null>(null)

  // Latest props for the event handlers, which live outside of React's render cycle.
  const P = useRef(props)
  useLayoutEffect(() => {
    P.current = props
  })
  const curlRef = useRef<CurlState | null>(null)
  const point = useRef<Pt>([0, 0])
  const frame = useRef(0)
  const cancelAnim = useRef<(() => void) | null>(null)
  const drag = useRef<Drag | null>(null)
  const sliding = useRef(false)
  const busy = useRef(false)

  const resolve = (from: number, to: number): Resolved => {
    const { mode, reducedMotion, slots: sl } = P.current
    if (reducedMotion || mode === 'off') return 'off'
    if (mode === 'slide') return 'slide'
    const a = sl(from)
    return a === sl(to) && (mode === 'curl' || a === 2) ? 'curl' : 'slide'
  }

  const apply = (p: Pt) => {
    const c = curlRef.current
    const L = layers.current
    if (!c || !L.front) return
    const fr = curlFrame(c.setup, p[0], p[1])
    if (L.reveal) L.reveal.style.clipPath = fr.revealClip
    L.front.style.clipPath = fr.frontClip
    if (L.back) L.back.style.clipPath = fr.backClip
    if (L.matrix) L.matrix.style.transform = fr.backMatrix
    if (L.cast) {
      L.cast.style.transform = fr.castTransform
      L.cast.style.opacity = String(fr.amount)
    }
    if (L.sheen) {
      L.sheen.style.transform = fr.sheenTransform
      L.sheen.style.opacity = String(fr.amount)
    }
  }
  const schedule = () => {
    if (frame.current) return
    frame.current = requestAnimationFrame(() => {
      frame.current = 0
      apply(point.current)
    })
  }

  const finish = (to: number) => {
    cancelAnim.current = null
    sliding.current = false
    busy.current = false
    drag.current = null
    curlRef.current = null
    setCurl(null)
    P.current.onIndexChange(to)
  }

  const startCurl = (sg: 1 | -1, delta: number, bottom: boolean, tap: boolean) => {
    const el = content.current
    if (!el) return
    const { pageW: W, pageH: H, top: topPx, index: from, slots: sl } = P.current
    const cw = el.clientWidth
    const setup: CurlSetup = {
      sg,
      W,
      H,
      X0: sl(from) === 2 ? cw / 2 : cw / 2 - (sg * W) / 2,
      T: topPx ?? (el.clientHeight - H) / 2,
      cy: bottom ? H : 0,
    }
    const st: CurlState = { setup, from, to: from + delta, tap }
    curlRef.current = st
    busy.current = true
    point.current = [W - 0.6, setup.cy]
    setCurl(st)
  }

  const settleCurl = (complete: boolean, ms: number, ease: (t: number) => number, arc = 0) => {
    const c = curlRef.current
    if (!c) return
    const { W, cy } = c.setup
    const from = point.current
    const to: Pt = complete ? [-W, cy] : [W, cy]
    cancelAnim.current = tween(
      ms,
      ease,
      (e) => {
        point.current = clampPoint(from[0] + (to[0] - from[0]) * e, from[1] + (to[1] - from[1]) * e + arc * Math.sin(Math.PI * e), c.setup)
        apply(point.current)
      },
      () => {
        if (complete) finish(c.to)
        else {
          cancelAnim.current = null
          busy.current = false
          drag.current = null
          curlRef.current = null
          setCurl(null)
        }
      },
    )
  }

  // Slide: animate the whole track; neighbours already sit next to the current spread.
  const settleSlide = (fromX: number, toX: number, commit: number | null) => {
    const t = track.current
    if (!t) return
    sliding.current = true
    busy.current = true
    const a = t.animate([{ transform: tx(fromX) }, { transform: tx(toX) }], {
      duration: SLIDE_MS,
      easing: 'cubic-bezier(.22,.8,.24,1)',
      fill: 'forwards',
    })
    cancelAnim.current = () => a.cancel()
    a.onfinish = () => {
      t.style.transform = tx(toX)
      a.cancel()
      if (commit !== null) finish(commit)
      else {
        sliding.current = false
        busy.current = false
        drag.current = null
        cancelAnim.current = null
        t.style.transform = ''
      }
    }
  }

  const turn = (delta: number, tap = true, bottom = true) => {
    const { index: from, count: n, rtl: r } = P.current
    const to = from + delta
    if (busy.current || to < 0 || to >= n || delta === 0) return
    const how = resolve(from, to)
    if (how === 'off') return finish(to)
    if (how === 'curl') return startCurl((delta > 0) !== r ? 1 : -1, delta, bottom, tap)
    const w = root.current?.clientWidth ?? 0
    settleSlide(0, (r ? 1 : -1) * delta * w, to)
  }

  useImperativeHandle(props.ref, () => ({
    turn: (d) => turn(d),
    goTo: (i) => {
      if (busy.current || i === P.current.index || i < 0 || i >= P.current.count) return
      P.current.onIndexChange(i)
    },
  }))

  // After every render of the turner: make the track show the right spread, start curl layers.
  useLayoutEffect(() => {
    const t = track.current
    if (!t) return
    if (curl) {
      // The resting layer shows the target; the curl layers draw the old page on top of it.
      const w = root.current?.clientWidth ?? 0
      t.style.transform = tx((rtl ? 1 : -1) * (curl.to - curl.from) * w)
      apply(point.current)
      if (curl.tap) {
        const bottom = curl.setup.cy > 0
        settleCurl(true, 540, easeInOut, (bottom ? -1 : 1) * curl.setup.H * 0.14)
      }
    } else if (!sliding.current) {
      t.style.transform = ''
    }
  }, [curl, index, rtl])

  useLayoutEffect(
    () => () => {
      cancelAnim.current?.()
      cancelAnimationFrame(frame.current)
    },
    [],
  )

  // ---- pointer input ----
  const down = (e: ReactPointerEvent) => {
    if (busy.current || drag.current || (e.pointerType === 'mouse' && e.button !== 0)) return
    if ((e.target as HTMLElement).closest('button, a, input, select, textarea')) return
    const r = root.current
    if (!r) return
    try {
      r.setPointerCapture(e.pointerId)
    } catch {
      // not capturable
    }
    drag.current = {
      id: e.pointerId, x: e.clientX, y: e.clientY, rect: r.getBoundingClientRect(), phase: 'pending',
      sg: 1, delta: 1, follow: true, edge: false, vx: 0, lastX: e.clientX, lastT: e.timeStamp, dx: 0,
    }
  }

  const move = (e: ReactPointerEvent) => {
    const g = drag.current
    if (!g || g.id !== e.pointerId || g.phase === 'ignore') return
    const dx = e.clientX - g.x
    const dy = e.clientY - g.y
    const dt = e.timeStamp - g.lastT
    if (dt > 0) g.vx = 0.6 * g.vx + 0.4 * ((e.clientX - g.lastX) / dt)
    g.lastX = e.clientX
    g.lastT = e.timeStamp
    g.dx = dx
    const p = P.current

    if (g.phase === 'pending') {
      if (Math.hypot(dx, dy) < MOVE_SLOP || p.blocked) return
      if (Math.abs(dy) > Math.abs(dx) * 1.2) {
        g.phase = 'ignore' // a vertical scroll
        return
      }
      g.sg = dx < 0 ? 1 : -1
      g.delta = (g.sg > 0) !== p.rtl ? 1 : -1
      const to = p.index + g.delta
      g.edge = to < 0 || to >= p.count
      const how = g.edge ? 'slide' : resolve(p.index, to)
      if (how === 'curl') {
        g.phase = 'curl'
        const y = e.clientY - g.rect.top + (root.current?.scrollTop ?? 0) - (p.top ?? (content.current!.clientHeight - p.pageH) / 2)
        startCurl(g.sg, g.delta, y > p.pageH / 2, false)
      } else {
        g.phase = 'slide'
        g.follow = how === 'slide'
      }
    }
    if (g.phase === 'curl') {
      const c = curlRef.current
      if (!c) return
      point.current = clampPoint(c.setup.W + c.setup.sg * dx * 1.15, c.setup.cy + dy, c.setup)
      schedule()
    } else if (g.phase === 'slide' && g.follow && !busy.current) {
      sliding.current = true
      const x = g.edge ? dx * 0.25 : dx
      const t = track.current
      if (t && !frame.current) {
        frame.current = requestAnimationFrame(() => {
          frame.current = 0
          t.style.transform = tx(x)
        })
      }
    }
  }

  const up = (e: ReactPointerEvent) => {
    const g = drag.current
    if (!g || g.id !== e.pointerId) return
    const p = P.current
    const canceled = e.type === 'pointercancel'
    if (g.phase === 'pending' && !canceled) {
      drag.current = null
      if (p.blocked) return p.onBlockedTap?.()
      const f = (e.clientX - g.rect.left) / g.rect.width
      if (f >= 0.3 && f <= 0.7) return p.onMiddleTap()
      const right = f > 0.7
      const y = e.clientY - g.rect.top + (root.current?.scrollTop ?? 0) - (p.top ?? (content.current!.clientHeight - p.pageH) / 2)
      return turn((right !== p.rtl ? 1 : -1), true, y > p.pageH / 2)
    }
    cancelAnimationFrame(frame.current)
    frame.current = 0
    if (g.phase === 'curl') {
      const c = curlRef.current
      if (!c) {
        drag.current = null
        return
      }
      // Turning moves the pointer towards the spine; velocity in that direction decides a flick.
      const v = -c.setup.sg * g.vx
      const idle = e.timeStamp - g.lastT > 120
      const flick = idle ? 0 : v
      const complete = !canceled && (flick > 0.5 || (point.current[0] < c.setup.W * 0.5 && flick > -0.5))
      settleCurl(complete, complete ? 260 : 200, easeOut)
    } else if (g.phase === 'slide') {
      const w = root.current?.clientWidth ?? 1
      const flick = e.timeStamp - g.lastT > 120 ? 0 : g.vx * -g.sg
      const along = -g.sg * g.dx // positive when moving in the turning direction
      const complete = !canceled && !g.edge && (along > w * 0.22 || flick > 0.45) && flick > -0.45
      const x = g.edge ? g.dx * 0.25 : g.dx
      if (!g.follow) {
        drag.current = null
        if (!canceled && !g.edge && along > 40) turn(g.delta)
        return
      }
      if (complete) settleSlide(x, (p.rtl ? 1 : -1) * g.delta * w, p.index + g.delta)
      else settleSlide(x, 0, null)
    } else {
      drag.current = null
    }
  }

  const n = pageW
  const topCss = top ?? undefined
  const cells: number[] = []
  for (let i = Math.max(0, index - 1); i <= Math.min(count - 1, index + 1); i++) cells.push(i)
  const scrollable = contentH !== undefined
  const style: CSSProperties = { touchAction: scrollable ? 'pan-y' : 'none' }

  return (
    <div ref={root} className={`turn-root${scrollable ? ' scroll' : ''}${props.className ? ` ${props.className}` : ''}`} style={style} onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up}>
      <div ref={content} className="turn-content" style={{ height: contentH ?? '100%' }}>
        <div ref={track} className="turn-track">
          {cells.map((i) => {
            const w = n * slots(i)
            const off = (rtl ? -1 : 1) * (i - index) * 100
            return (
              <div key={i} className="turn-cell" style={off ? { transform: `translate3d(${off}%,0,0)` } : undefined} inert={i !== index} aria-hidden={i !== index}>
                <div
                  className="turn-spread"
                  style={{ width: w, height: pageH, left: `calc(50% - ${w / 2}px)`, ...(topCss !== undefined ? { top: topCss } : { top: '50%', marginTop: -pageH / 2 }) }}
                >
                  {renderSpread(i)}
                </div>
              </div>
            )
          })}
        </div>
        {curl && <CurlLayers curl={curl} layers={layers} renderFace={renderFace} slots={slots} gutter={gutter} />}
      </div>
      <div className="turn-sr">
        <button type="button" onClick={() => turn(rtl ? 1 : -1, false)}>
          {labels.prev}
        </button>
        <button type="button" onClick={() => turn(rtl ? -1 : 1, false)}>
          {labels.next}
        </button>
      </div>
    </div>
  )
}

/** The sheet being turned: old page on top of the new spread, flap with the next page on its back. */
function CurlLayers({ curl, layers, renderFace, slots, gutter }: { curl: CurlState; layers: RefObject<Layers>; renderFace: TurnerProps['renderFace']; slots: TurnerProps['slots']; gutter: boolean }) {
  const { setup: s, from, to } = curl
  const double = slots(from) === 2
  const sheet: Side = s.sg > 0 ? 'right' : 'left'
  const opp: Side = s.sg > 0 ? 'left' : 'right'
  const sheetX = s.sg > 0 ? s.X0 : s.X0 - s.W
  const oppX = s.sg > 0 ? s.X0 - s.W : s.X0
  const face = (x: number, side: 'sheet' | 'opp', node: ReactNode, key: string) => (
    <div key={key} className="curl-face" style={{ left: x, top: s.T, width: s.W, height: s.H }}>
      {node}
      {double && gutter && <span className={`curl-spine ${(side === 'sheet' ? sheet : opp) === 'right' ? 'left' : 'right'}`} />}
    </div>
  )
  const set = (k: keyof Layers) => (el: HTMLElement | null) => {
    layers.current[k] = el
  }
  return (
    <div className="curl" aria-hidden="true" data-sg={s.sg}>
      {double && face(oppX, 'opp', renderFace(from, opp), 'cover')}
      <div className="curl-layer" ref={set('reveal')}>
        <div className="curl-cast" ref={set('cast')} />
      </div>
      <div className="curl-layer" ref={set('front')}>
        {face(sheetX, 'sheet', renderFace(from, sheet), 'front')}
      </div>
      <div className="curl-layer" ref={set('back')}>
        <div className="curl-layer" ref={set('matrix')}>
          {face(oppX, 'opp', double ? renderFace(to, opp) : null, 'back')}
        </div>
        <div className="curl-sheen" ref={set('sheen')} />
      </div>
    </div>
  )
}
