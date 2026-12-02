// Phone layout of the book reader: bottom sheets (display settings, contents) and their content.
import { useRef, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { FONTS, type BookSettings, type Scope } from '../settings'
import { Seg, Switch } from '../ui'
import type { ReaderSettingsApi } from '../useReaderSettings'
import { FONT_DEFS } from './fonts'
import { FONT_SIZES, paperOf, PAPER_DEFS, sheetHeights } from './style'

export type Snap = 'closed' | 'half' | 'full'
/**
 * Bottom sheet that snaps between closed, half and full height. Dragging the top part moves the sheet
 * with the finger (only its transform is written); on release the velocity picks the snap.
 */
export function Sheet({ snap, onSnap, snaps, viewH, label, top, children }: { snap: Snap; onSnap: (s: Snap) => void; snaps: Snap[]; viewH: number; label: string; top: ReactNode; children: ReactNode }) {
  const { t } = useTranslation()
  const el = useRef<HTMLDivElement>(null)
  const drag = useRef<{ id: number; y0: number; base: number; last: number; t: number; v: number; moved: boolean } | null>(null)
  const heights = sheetHeights(viewH)
  const fullH = heights.full
  // translateY that shows `heights[s]` px.
  const yOf = (s: Snap) => fullH - heights[s] + (s === 'closed' ? 24 : 0)

  const down = (e: ReactPointerEvent) => {
    const tgt = e.target as HTMLElement
    if (tgt.closest('button:not(.bk-sheet-handle), input, a, [role="tab"]')) return
    e.currentTarget.setPointerCapture(e.pointerId)
    drag.current = { id: e.pointerId, y0: e.clientY, base: yOf(snap), last: e.clientY, t: e.timeStamp, v: 0, moved: false }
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
      // A tap on the handle toggles between half and full.
      if ((e.target as HTMLElement).closest('.bk-sheet-handle') && snaps.includes('half') && snaps.includes('full')) onSnap(snap === 'full' ? 'half' : 'full')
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
      <div className="bk-sheet-body">{children}</div>
    </div>
  )
}

/** Display settings for the sheet: the essentials at half height, everything when expanded. */
export function PhoneSettings({ api, ink, snap, onSnap, canGutter }: { api: ReaderSettingsApi<BookSettings>; ink: boolean; snap: Snap; onSnap: (s: Snap) => void; canGutter: boolean }) {
  const { t } = useTranslation()
  const s = api.values
  const set = api.update
  const full = snap === 'full'
  const papers = Object.keys(PAPER_DEFS) as (keyof typeof PAPER_DEFS)[]
  const custom = paperOf({ paper: 'custom', customPaper: s.customPaper }, ink)
  return (
    <div className="bk-ph">
      <div className="bk-ph-row">
        <div className="rd-field" role="group" aria-label={t('reader.book.size')}>
          <span className="rd-label">{t('reader.book.size')}</span>
          <div className="bk-ph-size">
            <button type="button" aria-label={t('reader.book.smaller')} disabled={s.fontSize <= 0} onClick={() => set({ fontSize: s.fontSize - 1 })}>
              <span aria-hidden="true" style={{ fontSize: 14 }}>A</span>
            </button>
            <span aria-live="polite">{FONT_SIZES[s.fontSize]}</span>
            <button type="button" aria-label={t('reader.book.larger')} disabled={s.fontSize >= FONT_SIZES.length - 1} onClick={() => set({ fontSize: s.fontSize + 1 })}>
              <span aria-hidden="true" style={{ fontSize: 22 }}>A</span>
            </button>
          </div>
        </div>
        <Seg
          label={t('reader.book.spacing.label')}
          value={s.lineSpacing}
          onChange={(lineSpacing) => set({ lineSpacing })}
          options={[
            { value: 'tight', label: t('reader.book.spacing.tight') },
            { value: 'normal', label: t('reader.book.spacing.normal') },
            { value: 'wide', label: t('reader.book.spacing.wide') },
          ]}
        />
      </div>

      <div className="rd-field" role="group" aria-label={t('reader.book.paper.label')}>
        <span className="rd-label">{t('reader.book.paper.label')}</span>
        <div className="bk-hrow">
          {papers.map((p) => {
            const d = paperOf({ paper: p, customPaper: s.customPaper }, ink)
            return (
              <button key={p} type="button" className="bk-hswatch" aria-pressed={s.paper === p} aria-label={t(`reader.book.paper.${p}`)} style={{ background: d.bg, color: d.fg }} onClick={() => set({ paper: p })}>
                Aa
              </button>
            )
          })}
          <label className="bk-custom bk-hswatch" data-on={s.paper === 'custom'} style={s.paper === 'custom' ? { background: custom.bg, color: custom.fg } : undefined}>
            <span aria-hidden="true">{s.paper === 'custom' ? 'Aa' : '+'}</span>
            <input type="color" value={s.customPaper} aria-label={t('reader.book.paper.custom')} onChange={(e) => set({ paper: 'custom', customPaper: e.target.value })} />
          </label>
        </div>
      </div>

      <div className="rd-field" role="group" aria-label={t('reader.book.font.label')}>
        <span className="rd-label">{t('reader.book.font.label')}</span>
        <div className="bk-hrow">
          {FONTS.map((f) => (
            <button key={f} type="button" className="bk-hfont" aria-pressed={s.font === f} onClick={() => set({ font: f })}>
              {t(`reader.book.font.${f}`)}
              <small>{t(`reader.book.font.kind.${FONT_DEFS[f].kind}`)}</small>
            </button>
          ))}
        </div>
      </div>

      {!full && (
        <button type="button" className="rd-link bk-ph-all" onClick={() => onSnap('full')}>
          {t('reader.book.phone.allSettings')}
        </button>
      )}

      {full && (
        <>
          <section className="bk-ph-group">
            <h3>{t('reader.book.phone.page')}</h3>
            <Seg
              label={t('reader.book.margins.label')}
              value={s.margins}
              onChange={(margins) => set({ margins })}
              options={[
                { value: 'narrow', label: t('reader.book.margins.narrow') },
                { value: 'normal', label: t('reader.book.margins.normal') },
                { value: 'wide', label: t('reader.book.margins.wide') },
              ]}
            />
            <Seg
              label={t('reader.book.view.label')}
              value={s.view}
              onChange={(view) => set({ view })}
              options={[
                { value: 'pages', label: t('reader.book.view.pages') },
                { value: 'scroll', label: t('reader.book.view.scroll') },
              ]}
            />
          </section>
          {s.view === 'pages' && (
            <section className="bk-ph-group">
              <h3>{t('reader.turn.label')}</h3>
              <Tiles
                label={t('reader.book.phone.pageChange')}
                value={s.pageTurn}
                onChange={(pageTurn) => set({ pageTurn })}
                options={[
                  { value: 'auto', label: t('reader.turn.auto') },
                  { value: 'curl', label: t('reader.turn.curl') },
                  { value: 'slide', label: t('reader.turn.slide') },
                  { value: 'off', label: t('reader.turn.off') },
                ]}
              />
              <p className="rd-hint">{t('reader.book.phone.turnNote')}</p>
              <Tiles
                label={t('reader.book.status.label')}
                value={s.statusLine}
                onChange={(statusLine) => set({ statusLine })}
                options={[
                  { value: 'page', label: t('reader.book.status.page') },
                  { value: 'percent', label: t('reader.book.status.percent') },
                  { value: 'time', label: t('reader.book.status.time') },
                  { value: 'off', label: t('reader.book.status.off') },
                ]}
              />
            </section>
          )}
          <section className="bk-ph-group">
            <h3>{t('reader.book.phone.text')}</h3>
            <div className="rd-switches">
              <Switch label={t('reader.book.justify')} checked={s.justify} onChange={(justify) => set({ justify })} />
              <p className="rd-hint">{t('reader.book.phone.justifyNote')}</p>
              <Switch label={t('reader.book.hyphenation')} checked={s.hyphenation} onChange={(hyphenation) => set({ hyphenation })} />
              <p className="rd-hint">{t('reader.book.phone.hyphenNote')}</p>
              {s.view === 'pages' && canGutter && (
                <>
                  <Switch label={t('reader.book.edge')} checked={s.gutter} onChange={(gutter) => set({ gutter })} />
                  <p className="rd-hint">{t('reader.book.phone.edgeNote')}</p>
                </>
              )}
            </div>
          </section>
          {api.overridden[api.scope] && (
            <button type="button" className="rd-link" onClick={api.reset}>
              {t(api.scope === 'type' ? 'reader.scope.resetType' : 'reader.scope.reset')}
            </button>
          )}
        </>
      )}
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
    <div className="bk-ph-head">
      <h2>{t('reader.settings.title')}</h2>
      <Seg label={t('reader.scope.label')} value={api.scope} onChange={api.setScope} options={scopes} />
    </div>
  )
}

function Tiles<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: { value: T; label: string }[]; onChange: (v: T) => void }) {
  return (
    <div className="rd-field" role="group" aria-label={label}>
      <span className="rd-label">{label}</span>
      <div className="bk-tiles">
        {options.map((o) => (
          <button key={o.value} type="button" aria-pressed={o.value === value} onClick={() => onChange(o.value)}>
            {o.label}
          </button>
        ))}
      </div>
    </div>
  )
}
