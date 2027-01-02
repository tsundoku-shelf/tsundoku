// Phone layout of the manga and comic reader: bottom bar, view settings sheet, page grid sheet.
import { useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode, type SVGProps } from 'react'
import { useTranslation } from 'react-i18next'
import { IconArrow, IconSliders } from '../icons'
import { NightButton } from '../night/NightPanel'
import type { ComicSettings, Scope } from '../settings'
import { useSize } from '../useSize'
import type { ReaderSettingsApi } from '../useReaderSettings'
import type { PageInfo } from '../types'
import { thumbUrl } from './preload'

const svg: SVGProps<SVGSVGElement> = { width: 20, height: 20, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', strokeWidth: 2, strokeLinecap: 'round', strokeLinejoin: 'round', 'aria-hidden': true }
const IconGrid = () => (
  <svg {...svg}>
    <rect x="4" y="4" width="6" height="7" />
    <rect x="14" y="4" width="6" height="7" />
    <rect x="4" y="14" width="6" height="7" />
    <rect x="14" y="14" width="6" height="7" />
  </svg>
)

type Dir = ComicSettings['direction']

/** Progress of a page on the track, 0..1 along the reading direction: (page - 1) / (pages - 1). */
const progressOf = (page: number, total: number) => (total > 1 ? (page - 1) / (total - 1) : 0)

type BarProps = {
  bookId: number
  total: number
  /** Page the book is at now. */
  page: number
  /** Page being scrubbed, or null. */
  scrub: number | null
  dir: Dir
  pageLabel: string
  onScrub: (n: number) => void
  onCommit: () => void
  onPages: () => void
  onView: () => void
  pagesOpen: boolean
  viewOpen: boolean
  /** Thumbnail in the scrub bubble; the page image thumbnail of the book by default. */
  thumb?: (n: number) => ReactNode
  /** Chapter ticks on the track, 0..1 in reading progress. */
  ticks?: number[]
  /** More toolbar buttons before Pages and View (contents, search). */
  extra?: ReactNode
}

/** Content of the bottom bar: direction and page, the progress track with its thumbnail bubble, the toolbar. */
export function PhoneBar(p: BarProps) {
  const { t } = useTranslation()
  const rtl = p.dir === 'rtl'
  const shown = p.scrub ?? p.page
  const frac = progressOf(shown, p.total)
  const at = (rtl ? 1 - frac : frac) * 100
  return (
    <div className="ph-bottom">
      <div className="ph-meta">
        <span className="ph-dir">
          <IconArrow width={16} height={16} style={{ transform: p.dir === 'rtl' ? undefined : p.dir === 'ltr' ? 'rotate(180deg)' : 'rotate(-90deg)' }} />
          {t(`reader.direction.${p.dir}`)}
        </span>
        <span className="ph-page" aria-live="polite">
          {p.pageLabel}
        </span>
      </div>
      <div className="ph-track">
        {p.scrub !== null && (
          <div className="ph-bubble" style={{ left: `clamp(46px, ${at}%, calc(100% - 46px))` }} role="status">
            <span className="ph-bubble-thumb">
              {p.thumb ? p.thumb(p.scrub) : <img src={thumbUrl(p.bookId, p.scrub)} alt="" decoding="async" draggable={false} />}
            </span>
            <span>{t('reader.cp.pageN', { n: p.scrub })}</span>
          </div>
        )}
        <input
          type="range"
          className="rd-range"
          dir={rtl ? 'rtl' : 'ltr'}
          aria-label={t('reader.position')}
          aria-valuetext={t('reader.cp.pageOne', { n: shown, total: p.total })}
          min={1}
          max={Math.max(2, p.total)}
          value={shown}
          style={{ '--fill': `${frac * 100}%` } as CSSProperties}
          onChange={(e) => p.onScrub(Number(e.target.value))}
          onPointerUp={p.onCommit}
          onPointerCancel={p.onCommit}
          onKeyUp={p.onCommit}
          onBlur={p.onCommit}
        />
        {p.ticks && p.ticks.length > 0 && (
          <div className="ph-ticks" aria-hidden="true">
            {p.ticks.map((f) => (
              <i key={f} style={{ [rtl ? 'right' : 'left']: `${f * 100}%` }} />
            ))}
          </div>
        )}
      </div>
      <div className="ph-toolbar">
        {p.extra}
        <button type="button" className="ph-btn" aria-haspopup="dialog" aria-expanded={p.pagesOpen} onClick={p.onPages}>
          <IconGrid />
          <span>{t('reader.cp.pages')}</span>
        </button>
        <NightButton toolbar />
        <button type="button" className="ph-btn" aria-haspopup="dialog" aria-expanded={p.viewOpen} onClick={p.onView}>
          <IconSliders />
          <span>{t('reader.cp.view')}</span>
        </button>
      </div>
    </div>
  )
}

/** Drawings of the reading directions (paths from the design): two pages and an arrow, or a column of pages. */
const DIR_ICON: Record<Dir, string> = {
  rtl: 'M4 2h15v20H4zM21 2h15v20H21zM31 27H9M13 23l-4 4 4 4',
  ltr: 'M4 2h15v20H4zM21 2h15v20H21zM9 27h22M27 23l4 4-4 4',
  vertical: 'M10 1h16v13H10zM10 17h16v13H10zM33 5v22M29 23l4 4 4-4',
}
function DirDrawing({ dir }: { dir: Dir }) {
  return (
    <svg width="44" height="34" viewBox="0 0 40 32" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={DIR_ICON[dir]} />
    </svg>
  )
}

/** Segmented choice: 44 px, or 34 px in the sheet header. */
function PSeg<T extends string>({ label, value, options, onChange, small }: { label: string; value: T; options: { value: T; label: string }[]; onChange: (v: T) => void; small?: boolean }) {
  return (
    <div className={small ? 'ph-seg small' : 'ph-seg'} role="group" aria-label={label}>
      {options.map((o) => (
        <button className="ph-btn" key={o.value} type="button" aria-pressed={o.value === value} onClick={() => onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  )
}

function Group({ title, note, children }: { title: string; note?: string; children: ReactNode }) {
  return (
    <div className="ph-group">
      <span className="ph-title">{title}</span>
      {children}
      {note && <span className="ph-note">{note}</span>}
    </div>
  )
}

function Tiles<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: { value: T; label: string }[]; onChange: (v: T) => void }) {
  return (
    <div className="ph-tiles" role="group" aria-label={label}>
      {options.map((o) => (
        <button className="ph-btn" key={o.value} type="button" aria-pressed={o.value === value} onClick={() => onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  )
}

/** Title and the "applies to" switch at the top of the view sheet. */
export function ViewHeader({ api, manga, typeLabel, bookLabel }: { api: ReaderSettingsApi<ComicSettings>; manga: boolean; typeLabel?: string; bookLabel?: string }) {
  const { t } = useTranslation()
  const scopes: { value: Scope; label: string }[] = [
    ...(api.hasSeries ? [{ value: 'series' as Scope, label: t('reader.scope.series') }] : []),
    { value: 'type', label: typeLabel ?? t(manga ? 'reader.scope.manga' : 'reader.scope.comics') },
    // A volume that already has its own settings keeps showing where they are stored.
    ...(api.scope === 'book' || api.overridden.book ? [{ value: 'book' as Scope, label: bookLabel ?? t('reader.scope.book') }] : []),
  ]
  return (
    <div className="ph-head">
      <h2>{t('reader.cp.view')}</h2>
      <PSeg small label={t('reader.scope.label')} value={api.scope} onChange={api.setScope} options={scopes} />
    </div>
  )
}

/** Body of the view sheet: everything that changes how pages look and turn. */
export function ViewSettings({ api, pdf }: { api: ReaderSettingsApi<ComicSettings>; pdf?: boolean }) {
  const { t } = useTranslation()
  const s = api.values
  const set = api.update
  const vertical = s.direction === 'vertical' && !pdf
  const swatches = [
    { value: 'black' as const, label: t('reader.background.black'), bg: '#0f0f0f', fg: '#e8e4da' },
    { value: 'grey' as const, label: t('reader.background.grey'), bg: '#3a3936', fg: '#ece8de' },
    { value: 'paper' as const, label: t('reader.background.paper'), bg: 'var(--ph-paper)', fg: 'var(--ph-paper-fg)' },
  ]
  return (
    <div className="ph-body">
      <Group title={t('reader.direction.label')} note={pdf ? t('reader.pdf.dirNote') : t('reader.cp.dirNote')}>
        <div className="ph-dirs" role="group" aria-label={t('reader.direction.label')} style={pdf ? { gridTemplateColumns: 'repeat(2, minmax(0, 1fr))' } : undefined}>
          {(pdf ? (['ltr', 'rtl'] as const) : (['rtl', 'ltr', 'vertical'] as const)).map((d) => (
            <button className="ph-btn" key={d} type="button" aria-pressed={s.direction === d} aria-label={pdf ? t(`reader.direction.${d}`) : t(`reader.cp.dirAria.${d}`)} onClick={() => set({ direction: d })}>
              <DirDrawing dir={d} />
              <span className="ph-dir-name">{pdf ? t(`reader.direction.${d}`) : t(`reader.cp.dir.${d}`)}</span>
              {!pdf && <span className="ph-dir-sub">{t(`reader.cp.dirSub.${d}`)}</span>}
            </button>
          ))}
        </div>
      </Group>
      {!vertical && (
        <>
          {!pdf && (
            <Group title={t('reader.cp.twoPage.label')} note={t('reader.cp.twoPage.note')}>
              <PSeg
                label={t('reader.cp.twoPage.label')}
                value={s.twoPage}
                onChange={(twoPage) => set({ twoPage })}
                options={[
                  { value: 'together', label: t('reader.cp.twoPage.together') },
                  { value: 'separate', label: t('reader.cp.twoPage.separate') },
                ]}
              />
            </Group>
          )}
          <Group title={t('reader.turn.label')} note={t('reader.cp.turnNote')}>
            <Tiles
              label={t('reader.turn.label')}
              value={s.pageTurn}
              onChange={(pageTurn) => set({ pageTurn })}
              options={[
                { value: 'auto', label: t('reader.turn.auto') },
                { value: 'curl', label: t('reader.turn.curl') },
                { value: 'slide', label: t('reader.turn.slide') },
                { value: 'off', label: t('reader.turn.off') },
              ]}
            />
          </Group>
        </>
      )}
      <Group title={t('reader.background.label')}>
        <div className="ph-swatches" role="group" aria-label={t('reader.background.label')}>
          {swatches.map((o) => (
            <button className="ph-btn" key={o.value} type="button" aria-pressed={o.value === s.background} style={{ background: o.bg, color: o.fg }} onClick={() => set({ background: o.value })}>
              {o.label}
            </button>
          ))}
        </div>
      </Group>
      {!vertical && (
        <div className="ph-group ph-switches">
          <button type="button" role="switch" aria-checked={s.pageNumbers} className="ph-switch" onClick={() => set({ pageNumbers: !s.pageNumbers })}>
            <span className="ph-switch-text">
              <span>{t('reader.pageNumbers')}</span>
            </span>
            <span className="ph-switch-track" aria-hidden="true">
              <span className="ph-switch-knob" />
            </span>
          </button>
        </div>
      )}
      {api.overridden[api.scope] && (
        <button type="button" className="rd-link" onClick={api.reset}>
          {t(api.scope === 'type' ? 'reader.scope.resetType' : 'reader.scope.reset')}
        </button>
      )}
    </div>
  )
}

const ROW_GAP = 16
const THUMB_H = 148
const LABEL_H = 15
const OVERSCAN = 2
const ROW_H = THUMB_H + 6 + LABEL_H + ROW_GAP

/**
 * Three-column thumbnail grid in reading order (page 1 at the far right for right to left). Only
 * the rows near the viewport exist, so books with hundreds of pages stay light.
 */
export function PagesGrid({ bookId, pages, current, rtl, open, onPick, thumb }: { bookId: number; pages: PageInfo[]; current: number; rtl: boolean; open: boolean; onPick: (n: number) => void; thumb?: (n: number) => ReactNode }) {
  const { t } = useTranslation()
  const box = useRef<HTMLDivElement>(null)
  const { w, h } = useSize(box)
  const [top, setTop] = useState(0)
  const rowH = ROW_H
  const rows = Math.ceil(pages.length / 3)
  const first = Math.max(0, Math.floor(top / rowH) - OVERSCAN)
  const last = Math.min(rows - 1, Math.ceil((top + h) / rowH) + OVERSCAN)

  // Opening the sheet brings the current page into view.
  useLayoutEffect(() => {
    const el = box.current
    if (!open || !el || w === 0) return
    const y = Math.max(0, (Math.floor((current - 1) / 3) - 1) * rowH)
    el.scrollTop = y
    setTop(y)
    // Only when the sheet opens or is measured; later page changes must not move the grid.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, w > 0])

  const raf = useRef(0)
  const onScroll = () => {
    if (raf.current) return
    raf.current = requestAnimationFrame(() => {
      raf.current = 0
      if (box.current) setTop(box.current.scrollTop)
    })
  }

  const out = []
  if (open && w > 0) {
    for (let r = first; r <= last; r++) {
      out.push(
        <div key={r} className="ph-grid-row" dir={rtl ? 'rtl' : 'ltr'} style={{ top: r * rowH, height: rowH - ROW_GAP }}>
          {pages.slice(r * 3, r * 3 + 3).map((p) => (
            <button key={p.n} type="button" className="ph-cell" aria-label={t('reader.goToPage', { n: p.n })} aria-current={p.n === current ? 'page' : undefined} onClick={() => onPick(p.n)}>
              <span className="ph-cell-img">
                {thumb ? thumb(p.n) : <img src={thumbUrl(bookId, p.n)} alt="" loading="lazy" decoding="async" draggable={false} />}
              </span>
              <span>{p.n}</span>
            </button>
          ))}
        </div>,
      )
    }
  }
  return (
    <div ref={box} className="ph-grid-scroll" onScroll={onScroll}>
      <div className="ph-grid-rows" style={{ height: rows * rowH }}>
        {out}
      </div>
    </div>
  )
}

/** Header of the pages sheet: title and what the book is. */
export function PagesHeader({ info, total }: { info: string; total: number }) {
  const { t } = useTranslation()
  return (
    <div className="ph-head ph-head-pages">
      <h2>{t('reader.cp.pages')}</h2>
      <span>{info ? `${info} · ` : ''}{t('reader.cp.pagesCount', { count: total })}</span>
    </div>
  )
}
