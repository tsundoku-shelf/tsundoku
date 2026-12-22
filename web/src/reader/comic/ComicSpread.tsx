import { memo, type ReactNode } from 'react'
import { PageCorner, type OpenNotes } from '../marks/MarkParts'
import type { PageMarks } from '../marks/match'
import type { PageInfo } from '../types'
import { ComicPage } from './ComicPage'
import { isArt, type Spread } from './layout'

/** Halftone dots of the Ink theme: bigger and closer towards the spine, mirrored on the other side. */
const DOTS = (() => {
  const side = ([[12, 0.5, 2], [10, 0.65, 2], [8, 0.8, 2], [7, 0.95, 2], [6, 1.1, 1], [5, 1.25, 1], [4, 1.4, 1], [3.5, 1.5, 1]] as const).map(([spacing, r, m]) => ({
    w: spacing * m,
    background: `radial-gradient(rgba(17,17,17,0.2) ${r}px, transparent ${r + 0.5}px) 0 0/${spacing}px ${spacing}px`,
  }))
  return [...side, ...side.slice().reverse()]
})()

type Props = {
  bookId: number
  spread: Spread
  rtl: boolean
  gutter: boolean
  /** Read share before this spread, 0..1: the page-edge stacks follow it. */
  done: number
  /** Phone: the page fills the screen; a double-page artwork sits whole on the background. */
  phone?: boolean
  /** Page numbers under (phone: on) the pages; on by default. */
  numbers?: boolean
  /** Draws one page (or one half of a wide page); the comic image by default, PDF pages for the PDF engine. */
  renderPage?: (page: PageInfo, half?: 'left' | 'right') => ReactNode
  marks?: Map<number, PageMarks>
  onNotes?: OpenNotes
  /** Width / height of a page when `spread` does not have the real size (PDF). */
  ratioOf?: (n: number) => number
}

/** Ribbon and note marker of page `n`; `ratio`: the picture lies in the middle of a box of another shape. */
export function PageMark({ n, side, marks, onNotes, ratio }: { n: number; side: 'left' | 'right'; marks?: Map<number, PageMarks>; onNotes?: OpenNotes; ratio?: number }) {
  if (!marks) return null
  const m = marks.get(n)
  const corner = <PageCorner side={side} place={n} bookmarked={!!m?.bookmarked} notes={m?.notes ?? []} onNotes={onNotes} />
  return ratio ? (
    <div className="mk-fit">
      <div style={{ aspectRatio: String(ratio) }}>{corner}</div>
    </div>
  ) : (
    corner
  )
}

/**
 * A resting spread. Two pages meet exactly at the spine (no gap, no line); the gutter is only a
 * very light shade over them. Page-edge stacks at the outer edges grow with the reading progress.
 */
export const ComicSpread = memo(function ComicSpread({ bookId, spread, rtl, gutter, done, phone, numbers = true, renderPage, marks, onNotes, ratioOf }: Props) {
  const draw = renderPage ?? ((p: PageInfo, half?: 'left' | 'right') => <ComicPage bookId={bookId} page={p} half={half} numbers={numbers} />)
  const two = spread.slots === 2 && !spread.blank
  const ordered = spread.pages.length === 2 && rtl ? [spread.pages[1], spread.pages[0]] : spread.pages
  const mark = (p: PageInfo, side: 'left' | 'right') => <PageMark n={p.n} side={side} marks={marks} onNotes={onNotes} ratio={phone && isArt(spread) ? (ratioOf?.(p.n) ?? p.width / p.height) : undefined} />
  const read = Math.round(2 + done * 12)
  const rest = Math.round(2 + (1 - done) * 12)
  return (
    <div className={spread.blank ? 'cspread cspread-closed' : phone ? (isArt(spread) ? 'cspread cspread-phone cspread-art' : 'cspread cspread-phone') : 'cspread'}>
      <div className="cspread-pages">
        {spread.blank ? (
          // A lone page of a two-page layout: the other side is bare desk.
          <>
            {spread.blank === 'left' && <div className="cslot cslot-empty" />}
            <div className="cslot cslot-solo">
              {draw(spread.pages[0])}
              {mark(spread.pages[0], spread.blank === 'left' ? 'right' : 'left')}
            </div>
            {spread.blank === 'right' && <div className="cslot cslot-empty" />}
          </>
        ) : spread.half ? (
          <div className="cslot">
            {draw(spread.pages[0], spread.half)}
            {mark(spread.pages[0], 'right')}
          </div>
        ) : spread.wide ? (
          <div className="cslot cslot-wide">
            {draw(spread.pages[0])}
            {mark(spread.pages[0], 'right')}
          </div>
        ) : (
          ordered.map((p, i) => (
            <div key={p.n} className="cslot">
              {draw(p)}
              {mark(p, ordered.length === 2 && i === 0 ? 'left' : 'right')}
            </div>
          ))
        )}
      </div>
      {two && gutter && (
        <>
          <div className="cgutter" aria-hidden="true">
            {DOTS.map((d, i) => (
              <span key={i} className="cdot" style={{ width: d.w, background: d.background }} />
            ))}
          </div>
          <span className="cedge l" aria-hidden="true" style={{ width: rtl ? rest : read }} />
          <span className="cedge r" aria-hidden="true" style={{ width: rtl ? read : rest }} />
        </>
      )}
    </div>
  )
})
