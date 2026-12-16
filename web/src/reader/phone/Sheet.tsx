// Bottom sheet of the phone layouts: snaps between closed, half and full height. Adapted from the
// book reader's sheet (book/PhoneUI.tsx) so that the comic reader does not depend on the book chunk.
import { useRef, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { sheetHeights } from './heights'
import './phone.css'
import { useSheetHidden } from './useSheetHidden'
import { useBackClose } from '../../components/useBackClose'

export type Snap = 'closed' | 'half' | 'full'

type Props = {
  snap: Snap
  onSnap: (s: Snap) => void
  snaps: Snap[]
  viewH: number
  label: string
  top: ReactNode
  /** The content scrolls by itself (a virtualised list) instead of the sheet body. */
  bare?: boolean
  children: ReactNode
}

/**
 * Dragging the top part moves the sheet with the finger (only its transform is written); on
 * release the velocity picks the snap.
 */
export function Sheet({ snap, onSnap, snaps, viewH, label, top, bare, children }: Props) {
  const { t } = useTranslation()
  const el = useRef<HTMLDivElement>(null)
  const drag = useRef<{ id: number; y0: number; base: number; last: number; t: number; v: number; moved: boolean; handle: boolean } | null>(null)
  const heights = sheetHeights(viewH)
  const fullH = heights.full
  // translateY that shows `heights[s]` px.
  const yOf = (s: Snap) => fullH - heights[s] + (s === 'closed' ? 24 : 0)
  useSheetHidden(el, snap, bare ? 0 : yOf('half'))

  const canExpand = snaps.includes('half') && snaps.includes('full')
  useBackClose(snap !== 'closed', () => onSnap('closed'))
  const tapHandle = () => onSnap(canExpand ? (snap === 'full' ? 'half' : 'full') : 'closed')

  const down = (e: ReactPointerEvent) => {
    const tgt = e.target as HTMLElement
    if (tgt.closest('button:not(.ph-sheet-handle), input, a, [role="tab"]')) return
    e.currentTarget.setPointerCapture(e.pointerId)
    drag.current = { id: e.pointerId, y0: e.clientY, base: yOf(snap), last: e.clientY, t: e.timeStamp, v: 0, moved: false, handle: !!tgt.closest('.ph-sheet-handle') }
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
      // A tap on the handle toggles between half and full (or closes a sheet that has no half height).
      if (d.handle) tapHandle()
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

  const closed = snap === 'closed'
  return (
    <div
      ref={el}
      className="ph-sheet"
      role="dialog"
      aria-label={label}
      aria-hidden={closed}
      inert={closed}
      data-snap={snap}
      style={{ height: fullH, transform: `translate3d(0,${yOf(snap)}px,0)`, visibility: closed ? undefined : 'visible' }}
    >
      <div className="ph-sheet-top" onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up}>
        <button type="button" className="ph-sheet-handle" aria-label={canExpand ? t(snap === 'full' ? 'reader.cp.collapse' : 'reader.cp.expand') : t('reader.cp.close')} onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault()
              tapHandle()
            }
          }}
        >
          <i />
        </button>
        {top}
      </div>
      <div className={bare ? 'ph-sheet-body bare' : 'ph-sheet-body'}>{children}</div>
    </div>
  )
}
