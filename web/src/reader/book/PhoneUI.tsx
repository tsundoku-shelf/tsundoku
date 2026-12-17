// Phone layout of the book reader: bottom sheets (display settings, contents) and their content.
import { useEffect, useRef, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { BookSettings, Scope } from '../settings'
import type { ReaderSettingsApi } from '../useReaderSettings'
import { segStyle } from '../../components/seg'
import { sheetHeights } from './style'
import { useBackClose } from '../../components/useBackClose'
import { useSheetHidden } from '../phone/useSheetHidden'

export type Snap = 'closed' | 'half' | 'full'
/**
 * Bottom sheet that snaps between closed, half and full height. Dragging the top part moves the sheet
 * with the finger (only its transform is written); on release the velocity picks the snap.
 */
export function Sheet({ snap, onSnap, snaps, viewH, label, top, children }: { snap: Snap; onSnap: (s: Snap) => void; snaps: Snap[]; viewH: number; label: string; top: ReactNode; children: ReactNode }) {
  const { t } = useTranslation()
  useBackClose(snap !== 'closed', () => onSnap('closed'))
  const el = useRef<HTMLDivElement>(null)
  const drag = useRef<{ id: number; y0: number; base: number; last: number; t: number; v: number; moved: boolean; handle: boolean } | null>(null)
  const body = useRef<HTMLDivElement>(null)
  const heights = sheetHeights(viewH)
  const fullH = heights.full
  // translateY that shows `heights[s]` px.
  const yOf = (s: Snap) => fullH - heights[s] + (s === 'closed' ? 24 : 0)
  useSheetHidden(el, snap, yOf('half'))

  const down = (e: ReactPointerEvent) => {
    const tgt = e.target as HTMLElement
    if (tgt.closest('button:not(.bk-sheet-handle), input, a, [role="tab"]')) return
    e.currentTarget.setPointerCapture(e.pointerId)
    drag.current = { id: e.pointerId, y0: e.clientY, base: yOf(snap), last: e.clientY, t: e.timeStamp, v: 0, moved: false, handle: !!tgt.closest('.bk-sheet-handle') }
  }
  const move = (e: ReactPointerEvent) => {
    const d = drag.current
    if (!d || d.id !== e.pointerId) return
    const dy = e.clientY - d.y0
    if (Math.abs(dy) > 4) d.moved = true
    const dt = e.timeStamp - d.t
    if (dt > 0) d.v = 0.6 * d.v + 0.4 * ((e.clientY - d.last) / dt)
    d.last = e.clientY
    d.t = e.timeStamp
    const lo = Math.min(...snaps.map(yOf))
    const hi = Math.max(...snaps.map(yOf))
    if (el.current && d.moved) {
      el.current.style.transition = 'none'
      el.current.style.transform = `translate3d(0,${Math.min(hi, Math.max(lo, d.base + dy))}px,0)`
    }
  }
  const up = (e: ReactPointerEvent) => {
    const d = drag.current
    if (!d || d.id !== e.pointerId) return
    drag.current = null
    const node = el.current
    if (!node) return
    if (!d.moved) {
      // A tap on the handle toggles between half and full. Pointer capture retargets the up event to
      // the top part, so where the press started is remembered on down.
      if (d.handle && snaps.includes('half') && snaps.includes('full')) onSnap(snap === 'full' ? 'half' : 'full')
      return
    }
    const dy = e.clientY - d.y0
    const idle = e.timeStamp - d.t > 120
    const proj = d.base + dy + (idle ? 0 : d.v * 180)
    const target = snaps.reduce((best, s) => (Math.abs(yOf(s) - proj) < Math.abs(yOf(best) - proj) ? s : best), snaps[0])
    node.style.transition = ''
    node.style.transform = `translate3d(0,${yOf(target)}px,0)`
    onSnap(target)
  }

  // The next open starts at the top again.
  useEffect(() => {
    if (snap === 'closed' && body.current) body.current.scrollTop = 0
  }, [snap])
  // Scrolling the half-height sheet down grows it to full height.
  const grow = () => {
    if (snap === 'half' && snaps.includes('full') && body.current && body.current.scrollTop > 24) onSnap('full')
  }

  const closed = snap === 'closed'
  return (
    <div
      ref={el}
      className="bk-sheet"
      role="dialog"
      aria-label={label}
      aria-hidden={closed}
      inert={closed}
      data-snap={snap}
      style={{ height: fullH, transform: `translate3d(0,${yOf(snap)}px,0)`, visibility: closed ? undefined : 'visible' }}
    >
      <div className="bk-sheet-top" onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up} style={{ touchAction: 'none' }}>
        <button type="button" className="bk-sheet-handle" aria-label={t(snap === 'full' ? 'reader.book.phone.collapse' : 'reader.book.phone.expand')}>
          <i />
        </button>
        {top}
      </div>
      <div ref={body} className="bk-sheet-body" onScroll={grow}>{children}</div>
    </div>
  )
}

/** Header of the settings sheet: title and the "applies to" switch. */
export function SettingsHeader({ api }: { api: ReaderSettingsApi<BookSettings> }) {
  const { t } = useTranslation()
  const scopes: { value: Scope; label: string }[] = [
    { value: 'type', label: t('reader.scope.books') },
    ...(api.hasSeries ? [{ value: 'series' as Scope, label: t('reader.scope.series') }] : []),
    { value: 'book', label: t('reader.scope.bookOnly') },
  ]
  return (
    <div className="ph-head">
      <h2>{t('reader.book.display')}</h2>
      <div className="seg fill scope-seg ph-scope" role="group" aria-label={t('reader.scope.label')} style={segStyle(scopes.length, scopes.findIndex((o) => o.value === api.scope))}>
        {scopes.map((o) => (
          <button key={o.value} type="button" aria-pressed={o.value === api.scope} onClick={() => api.setScope(o.value)}>
            {o.label}
          </button>
        ))}
      </div>
    </div>
  )
}
