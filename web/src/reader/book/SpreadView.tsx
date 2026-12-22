import { memo, type CSSProperties, type ReactNode, useLayoutEffect, useState, useRef, useSyncExternalStore } from 'react'
import { PageCorner, type OpenNotes } from '../marks/MarkParts'
import type { BookController, PlacedMark, SpreadMarks } from './controller'

/** Halftone dots of the Ink theme: bigger and closer towards the spine, mirrored on the other side. */
const dots = (color: string) => {
  const side = ([[12, 0.5, 2], [10, 0.65, 2], [8, 0.8, 2], [7, 0.95, 2], [6, 1.1, 1], [5, 1.25, 1], [4, 1.4, 1], [3.5, 1.5, 1]] as const).map(([spacing, r, m]) => ({
    w: spacing * m,
    background: `radial-gradient(${color} ${r}px, transparent ${r + 0.5}px) 0 0/${spacing}px ${spacing}px`,
  }))
  return [...side, ...side.slice().reverse()]
}
const DOTS_LIGHT = dots('rgba(17,17,17,0.3)')
// One-sided strip for the book edge on phones: densest at the spine on the left.
const half = (d: ReturnType<typeof dots>) => d.slice(0, d.length / 2).reverse()
const EDGE_LIGHT = half(DOTS_LIGHT)
const EDGE_DARK = half(dots('rgba(244,241,234,0.32)'))
const DOTS_DARK = dots('rgba(244,241,234,0.32)')

/** Shading at the spine: soft shadow (Paper), halftone dots and a hairline crease (Ink). */
function Gutter({ ink, dark }: { ink: boolean; dark: boolean }) {
  return (
    <div className="bk-gutter" aria-hidden="true">
      {ink &&
        (dark ? DOTS_DARK : DOTS_LIGHT).map((d, i) => <span key={i} className="bk-dot" style={{ width: d.w, background: d.background }} />)}
      {ink && <span className="bk-crease" />}
    </div>
  )
}

/**
 * The closed book: the cover alone, in its own proportions (full page height, at most the page width), on the page where the
 * right-hand page would be. `start` keeps its spine edge at the left edge of that page; otherwise it is centred.
 */
function Cover({ url, start, corner }: { url: string; start: boolean; corner?: ReactNode }) {
  const [ar, setAr] = useState(0)
  const done = (img: HTMLImageElement | null) => {
    if (img?.complete && img.naturalWidth > 0 && img.naturalHeight > 0) setAr((a) => a || img.naturalWidth / img.naturalHeight)
  }
  return (
    <>
      <div className="bk-cover" data-start={start} aria-hidden="true">
        <div className="bk-book" style={{ '--ar': ar || 0.667, opacity: ar ? 1 : 0 } as CSSProperties}>
          <img ref={done} src={url} alt="" draggable={false} onLoad={(e) => done(e.currentTarget)} />
        </div>
      </div>
      {corner && ar > 0 && (
        // Above the shield, in the same place as the picture.
        <div className="bk-cover bk-cover-marks" data-start={start}>
          <div className="bk-cover-box" style={{ '--ar': ar } as CSSProperties}>
            {corner}
          </div>
        </div>
      )}
    </>
  )
}

export type LookProps = {
  /** Phone layout: a single right-hand page with a book edge instead of a gutter. */
  phone: boolean
  /** Phone: width in px of the book-edge shading at the left, so it ends before the text. */
  spine: number
  /** Room beside the text at the left and right edge (page-edge stacks); the numbers centre between them. */
  inL: number
  inR: number
  cols: 1 | 2
  rtl: boolean
  gutter: boolean
  ink: boolean
  dark: boolean
  status: 'page' | 'percent' | 'time' | 'off'
  /** Text of the status line (percent or time left) for the given progress. */
  statusText: (fraction: number, minutes: number | null) => string
  /** Height of the margin above the text: ribbon and note marker stay inside it. */
  padY: number
  onNotes: OpenNotes
}

/** Ribbon and note marker of a spread, on the page each mark is on. One page: the right corner. */
function Corners({ marks, look, place, only, plain }: { marks: SpreadMarks; look: LookProps; place: string; only?: 'left' | 'right'; plain?: boolean }) {
  const on = (side: 'left' | 'right') => (m: PlacedMark) => m.side === side
  return (['left', 'right'] as const)
    .filter((side) => (only ? side === only : look.cols === 2 || side === 'right'))
    .map((side) => (
      <div
        key={side}
        className="bk-corner"
        data-side={plain ? undefined : side}
        style={{ '--mk-h': `${Math.min(46, look.padY - 10)}px`, '--mk-edge': `${(plain ? 0 : side === 'left' ? look.inL : look.inR) + (look.phone ? 14 : 20)}px` } as CSSProperties}
      >
        <PageCorner side={side} place={place} bookmarked={marks.bookmarks.some(on(side))} notes={marks.notes.filter(on(side)).map((m) => m.mark.id)} onNotes={look.onNotes} />
      </div>
    ))
}

/** The numbers under the pages: page numbers, or the status on the outer/only page. */
function Numbers({ ctl, id, look }: { ctl: BookController; id: number; look: LookProps }) {
  const lab = ctl.labels(id)
  if (!lab || look.status === 'off') return null
  const { cols, rtl, status } = look
  const status2 = status === 'page' ? null : look.statusText(lab.fraction, lab.minutes)
  if (cols === 1) return <span className="bk-num bk-num-one">{status2 ?? lab.first}</span>
  // Visual order left to right; a right-to-left book has its first page on the right.
  const second = status2 ?? (lab.second || '')
  return (
    <>
      <span className="bk-num bk-num-l">{rtl ? second : lab.first}</span>
      <span className="bk-num bk-num-r">{rtl ? lab.first : second}</span>
    </>
  )
}

/**
 * A resting spread: the live paginator of a slot, gutter shading, page-edge stacks following the
 * reading progress, and the numbers under the pages. All of it lives in the same element, so it is
 * clipped and moved together when the page turns. The transparent shield above the iframes lets the
 * page turner see the pointer (an iframe would swallow it).
 */
export const SpreadView = memo(function SpreadView({ ctl, id, look }: { ctl: BookController; id: number; look: LookProps }) {
  useSyncExternalStore(ctl.subscribe, ctl.version)
  const host = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    ctl.mount(id, host.current!)
    return () => ctl.unmount(id)
  }, [ctl, id])
  const lab = ctl.labels(id)
  const done = lab ? lab.fraction : 0
  const read = Math.round(2 + done * 12)
  const rest = Math.round(2 + (1 - done) * 12)
  const two = look.cols === 2
  const cover = ctl.coverOf(id)
  const marks = ctl.marksOn(id)
  const place = ctl.placeKey(id)
  return (
    <div className="bk-spread" data-cover={cover ? '' : undefined} style={{ '--il': `${look.inL}px`, '--ir': `${look.inR}px`, '--sl': `${look.rtl ? rest : read}px`, '--sr': `${look.rtl ? read : rest}px`, ...(ctl.active(id) ? null : { visibility: 'hidden' }) } as CSSProperties}>
      <div ref={host} className="bk-host" />
      {cover && <Cover url={cover} start={two} corner={<Corners marks={marks} look={look} place={place} only={two && look.rtl ? 'left' : 'right'} plain />} />}
      {!cover && look.phone && look.gutter && (
        <>
          <div className="bk-spine" aria-hidden="true" style={{ '--spine': `${look.spine}px` } as CSSProperties}>
            {look.ink && (look.dark ? EDGE_DARK : EDGE_LIGHT).map((d, i) => <span key={i} className="bk-dot" style={{ width: d.w, background: d.background }} />)}
          </div>
          <span className="bk-edge r" aria-hidden="true" style={{ width: rest }} />
        </>
      )}
      {!cover && two && look.gutter && <Gutter ink={look.ink} dark={look.dark} />}
      {!cover && !look.phone && look.gutter && (
        <>
          <span className="bk-edge l" aria-hidden="true" />
          <span className="bk-edge r" aria-hidden="true" />
        </>
      )}
      {!cover && <Numbers ctl={ctl} id={id} look={look} />}
      <div className="bk-shield" />
      {!cover && <Corners marks={marks} look={look} place={place} />}
    </div>
  )
})

/** The back of the sheet that is being turned: one page of the spread that comes next. */
export function BackFace({ ctl, to, side, pageW, look }: { ctl: BookController; to: number; side: 'left' | 'right'; pageW: number; look: LookProps }) {
  useSyncExternalStore(ctl.subscribe, ctl.version)
  const host = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    ctl.mount(3, host.current!, look.cols === 1 ? 0 : side === 'left' ? 0 : -pageW)
    ctl.pointSpare(to)
    return () => ctl.unmount(3)
  }, [ctl, to, side, pageW, look.cols])
  const cover = ctl.coverOf(3)
  const lab = ctl.labels(3)
  // The spare has no marks of its own; the slot of the spread to come has them.
  const from = ctl.slotOf(to)
  const num = lab && look.cols === 2 && look.status !== 'off' ? ((look.rtl ? side === 'right' : side === 'left') ? lab.first : lab.second) : 0
  return (
    <div className={cover ? 'bk-back bk-back-cover' : look.cols === 1 ? 'bk-back bk-see-through' : 'bk-back'}>
      <div ref={host} className="bk-host" />
      {cover && <Cover url={cover} start={look.cols === 2} />}
      {!cover && look.cols === 2 && <Corners marks={ctl.marksOn(from)} look={look} place={ctl.placeKey(from)} only={side} />}
      {num ? <span className={`bk-num bk-num-${side === 'left' ? 'l' : 'r'} bk-num-face`} style={side === 'left' ? { left: look.inL, width: `calc(100% - ${look.inL}px)` } : { left: 0, width: `calc(100% - ${look.inR}px)` }}>{num}</span> : null}
    </div>
  )
}
