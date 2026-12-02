// Phone layout of the book reader: bottom sheets (display settings, contents) and their content.
import { useRef, type CSSProperties, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { FONTS, type BookSettings, type Scope } from '../settings'
import type { ReaderSettingsApi } from '../useReaderSettings'
import { FONT_DEFS } from './fonts'
import { FONT_SIZES, mix, paperOf, PAPER_DEFS, sheetHeights } from './style'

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

/** Segmented choice (up to three options) in the sheet. */
function PSeg<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: { value: T; label: string }[]; onChange: (v: T) => void }) {
  return (
    <div className="ph-item" role="group" aria-label={label}>
      <span className="ph-label">{label}</span>
      <div className="ph-seg ph-seg-lg">
        {options.map((o) => (
          <button key={o.value} type="button" aria-pressed={o.value === value} onClick={() => onChange(o.value)}>
            {o.label}
          </button>
        ))}
      </div>
    </div>
  )
}

/** Two-by-two tiles for four options. */
function Tiles<T extends string>({ label, value, options, onChange, note }: { label: string; value: T; options: { value: T; label: string }[]; onChange: (v: T) => void; note?: string }) {
  return (
    <div className="ph-item" role="group" aria-label={label}>
      <span className="ph-label">{label}</span>
      <div className="bk-tiles">
        {options.map((o) => (
          <button key={o.value} type="button" aria-pressed={o.value === value} onClick={() => onChange(o.value)}>
            {o.label}
          </button>
        ))}
      </div>
      {note && <span className="ph-note">{note}</span>}
    </div>
  )
}

function PSwitch({ label, hint, checked, onChange }: { label: string; hint: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <button type="button" role="switch" aria-checked={checked} className="ph-switch" onClick={() => onChange(!checked)}>
      <span className="ph-switch-text">
        <span>{label}</span>
        <span className="ph-hint">{hint}</span>
      </span>
      <span className="ph-switch-track" aria-hidden="true">
        <span className="ph-switch-knob" />
      </span>
    </button>
  )
}

const LINE_GAPS = { tight: 2, normal: 4, wide: 6 } as const

/** Display settings for the sheet: the essentials at half height, everything when expanded. */
export function PhoneSettings({ api, ink, snap, onSnap, canGutter }: { api: ReaderSettingsApi<BookSettings>; ink: boolean; snap: Snap; onSnap: (s: Snap) => void; canGutter: boolean }) {
  const { t, i18n } = useTranslation()
  const s = api.values
  const set = api.update
  const full = snap === 'full'
  const papers = Object.keys(PAPER_DEFS) as (keyof typeof PAPER_DEFS)[]
  const custom = paperOf({ paper: 'custom', customPaper: s.customPaper }, ink)
  const dark = paperOf(s, ink).dark
  const size = new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 2 }).format(FONT_SIZES[s.fontSize])
  const paperName = s.paper === 'custom' ? t('reader.book.paper.custom') : t(`reader.book.paper.${s.paper}`)
  // Swatch outline and selection ring as in the design.
  const swBorder = (on: boolean, d: { bg: string; dark: boolean }) =>
    ink ? (on ? `3px solid ${dark ? '#f4f1ea' : '#111111'}` : `2px solid ${dark ? '#6b665e' : '#111111'}`) : `1px solid ${d.dark ? mix(d.bg, '#ffffff', 0.18) : mix(d.bg, '#000000', 0.14)}`
  const ring = (on: boolean): CSSProperties['boxShadow'] => (on ? (ink ? '4px 4px 0 #ff6a2b' : '0 0 0 2px var(--pop-bg), 0 0 0 4px var(--rd-accent)') : 'none')
  return (
    <div className="ph">
      <div className="ph-row">
        <div className="ph-size" role="group" aria-label={t('reader.book.size')}>
          <button type="button" aria-label={t('reader.book.smaller')} disabled={s.fontSize <= 0} onClick={() => set({ fontSize: s.fontSize - 1 })}>
            <span aria-hidden="true" style={{ fontSize: 15 }}>A</span>
          </button>
          <span aria-live="polite">{size} pt</span>
          <button type="button" aria-label={t('reader.book.larger')} disabled={s.fontSize >= FONT_SIZES.length - 1} onClick={() => set({ fontSize: s.fontSize + 1 })}>
            <span aria-hidden="true" style={{ fontSize: 22 }}>A</span>
          </button>
        </div>
        <div className="ph-seg ph-lh" role="group" aria-label={t('reader.book.spacing.label')}>
          {(['tight', 'normal', 'wide'] as const).map((v) => (
            <button key={v} type="button" aria-label={t(`reader.book.spacing.${v}`)} aria-pressed={s.lineSpacing === v} style={{ gap: LINE_GAPS[v] }} onClick={() => set({ lineSpacing: v })}>
              <i />
              <i />
              <i />
            </button>
          ))}
        </div>
      </div>

      <div className="ph-item" role="group" aria-label={t('reader.book.paper.label')}>
        <div className="ph-labelrow">
          <span className="ph-label">{t('reader.book.paper.label')}</span>
          <span className="ph-name">{paperName}</span>
        </div>
        <div className="ph-hscroll ph-swatches">
          {papers.map((p) => {
            const d = paperOf({ paper: p, customPaper: s.customPaper }, ink)
            const on = s.paper === p
            return (
              <button key={p} type="button" className="ph-swatch" aria-pressed={on} aria-label={t(`reader.book.paper.${p}`)} title={t(`reader.book.paper.${p}`)} style={{ background: d.bg, color: d.fg, border: swBorder(on, d), boxShadow: ring(on) }} onClick={() => set({ paper: p })}>
                Aa
              </button>
            )
          })}
          <label
            className="ph-swatch ph-custom"
            title={t('reader.book.paper.custom')}
            style={{
              background: s.paper === 'custom' ? custom.bg : ink ? '#ffffff' : 'transparent',
              color: s.paper === 'custom' ? custom.fg : 'var(--pop-fg)',
              border: ink ? 'var(--ctl-border)' : `1px dashed ${dark ? '#6b665e' : '#b9b2a3'}`,
              boxShadow: ring(s.paper === 'custom'),
            }}
          >
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true">
              <path d="M12 5v14M5 12h14" />
            </svg>
            <input type="color" value={s.customPaper} aria-label={t('reader.book.paper.custom')} onChange={(e) => set({ paper: 'custom', customPaper: e.target.value })} />
          </label>
        </div>
      </div>

      <div className="ph-item" role="group" aria-label={t('reader.book.font.label')}>
        <span className="ph-label">{t('reader.book.font.label')}</span>
        <div className="ph-hscroll ph-fonts">
          {FONTS.map((f) => (
            <button key={f} type="button" aria-pressed={s.font === f} style={{ fontFamily: FONT_DEFS[f].family || 'Georgia, serif' }} onClick={() => set({ font: f })}>
              <span>{t(`reader.book.font.${f}`)}</span>
              <small>{t(`reader.book.font.kind.${FONT_DEFS[f].kind}`)}</small>
            </button>
          ))}
        </div>
      </div>

      {!full && (
        <button type="button" className="ph-all bk-ph-all" onClick={() => onSnap('full')}>
          {t('reader.book.phone.allSettings')}
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M6 15l6-6 6 6" />
          </svg>
        </button>
      )}

      {full && (
        <>
          <section className="ph-group">
            <h3>{t('reader.book.phone.page')}</h3>
            <PSeg
              label={t('reader.book.margins.label')}
              value={s.margins}
              onChange={(margins) => set({ margins })}
              options={[
                { value: 'narrow', label: t('reader.book.margins.narrow') },
                { value: 'normal', label: t('reader.book.margins.normal') },
                { value: 'wide', label: t('reader.book.margins.wide') },
              ]}
            />
            <PSeg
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
            <section className="ph-group">
              <h3>{t('reader.turn.label')}</h3>
              <Tiles
                label={t('reader.book.phone.pageChange')}
                value={s.pageTurn}
                onChange={(pageTurn) => set({ pageTurn })}
                note={t('reader.book.phone.turnNote')}
                options={[
                  { value: 'auto', label: t('reader.turn.auto') },
                  { value: 'curl', label: t('reader.turn.curl') },
                  { value: 'slide', label: t('reader.turn.slide') },
                  { value: 'off', label: t('reader.turn.off') },
                ]}
              />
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
          <section className="ph-group ph-switches">
            <h3>{t('reader.book.phone.text')}</h3>
            {s.view === 'pages' && canGutter && <PSwitch label={t('reader.book.edge')} hint={t('reader.book.phone.edgeNote')} checked={s.gutter} onChange={(gutter) => set({ gutter })} />}
            <PSwitch label={t('reader.book.justify')} hint={t('reader.book.phone.justifyNote')} checked={s.justify} onChange={(justify) => set({ justify })} />
            <PSwitch label={t('reader.book.hyphenation')} hint={t('reader.book.phone.hyphenNote')} checked={s.hyphenation} onChange={(hyphenation) => set({ hyphenation })} />
          </section>
          {api.overridden[api.scope] && (
            <button type="button" className="ph-all" onClick={api.reset}>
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
    <div className="ph-head">
      <h2>{t('reader.settings.title')}</h2>
      <div className="ph-seg ph-scope" role="group" aria-label={t('reader.scope.label')}>
        {scopes.map((o) => (
          <button key={o.value} type="button" aria-pressed={o.value === api.scope} onClick={() => api.setScope(o.value)}>
            {o.label}
          </button>
        ))}
      </div>
    </div>
  )
}
