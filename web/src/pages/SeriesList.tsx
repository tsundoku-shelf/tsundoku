import { useTranslation } from 'react-i18next'
import { Link, type To } from 'react-router'
import type { Book } from '../api/books'
import { PencilIcon } from '../components/icons'
import { toggleProps, type QuickToggle } from '../components/quickRead'
import { ReadRing } from '../components/ReadRing'
import { Cover } from '../components/shelf/Cover'
import { slotLabel, volumeNumber, type VolumeSlot } from '../components/shelf/entries'
import { readState } from '../components/shelf/traces'

/** What stands on the series page: a volume in the library, or a place for one that is not there yet. */
export type ShelfItem = { type: 'book'; book: Book } | { type: 'slot'; slot: VolumeSlot }

/** The series as a list: one row per volume or slot, in the order of the shelf. Plain rows (no per-row requests), so
 * long series stay fast. */
export function SeriesList({ items, band, titleOf, volumeTo, lang, onEdit, onRequest, onToggle }: { items: ShelfItem[]; band: number | null; /** The title shown for a volume; default its own. */ titleOf?: (b: Book) => string; volumeTo: (b: Book) => To; lang: string; onEdit?: (book: Book) => void; onRequest: (n: number) => void; onToggle?: QuickToggle }) {
  const { t } = useTranslation()
  return (
    <ul className="series-list card" aria-label={t('library.seriesView.list')}>
      {items.map((it) => {
        if (it.type === 'slot') {
          const s = it.slot
          const number = volumeNumber(s.number) ?? ''
          const tone = s.kind === 'missing' || s.kind === 'extra' ? 'miss' : s.kind === 'requested' ? 'load' : 'soon'
          return (
            <li key={`slot${s.number}`} className="sl-row sl-slot">
              <div className="sl-main">
                <span className="sl-no">{number}</span>
                <span className={`sl-cover slot slot-${tone}`} aria-hidden="true" />
                <span className="sl-text">
                  <span className="sl-title">{s.title || slotLabel(s, t, lang)}</span>
                  {s.title && <span className="sl-sub">{slotLabel(s, t, lang)}</span>}
                </span>
              </div>
              {(s.kind === 'missing' || s.kind === 'extra') && (
                <button type="button" className="btn sl-btn" aria-label={t('req.vol.requestAria', { number })} onClick={() => onRequest(s.number)}>
                  {t('req.vol.request')}
                </button>
              )}
            </li>
          )
        }
        const b = it.book
        const state = readState(b)
        const percent = Math.round((b.progress?.percent ?? 0) * 100)
        const toggle = onToggle && toggleProps(t, { kind: 'book', id: b.id, seriesId: b.series_id, title: b.title }, state === 'read', onToggle)
        const sub = [b.year, b.page_count ? t(b.page_count_estimated ? 'library.pageCountEstimate' : 'library.pageCount', { count: b.page_count }) : null, b.format.toUpperCase()].filter(Boolean).join(' · ')
        return (
          <li key={b.id} className={`sl-row${b.id === band ? ' is-selected' : ''}`}>
            <Link to={volumeTo(b)} className="sl-main" aria-current={b.id === band || undefined} aria-label={t('library.openVolume', { title: b.title })}>
              <span className="sl-no">{volumeNumber(b.number) ?? '–'}</span>
              <span className="sl-cover">
                <Cover src={b.cover_url} title={b.title} />
              </span>
              <span className="sl-text">
                <span className="sl-title">{titleOf ? titleOf(b) : b.title}</span>
                {sub && <span className="sl-sub">{sub}</span>}
              </span>
            </Link>
            {toggle && (
              <button type="button" className={`sl-state sl-${state}`} aria-pressed={toggle.read} aria-label={toggle.label} title={toggle.label} onClick={toggle.onToggle}>
                <ReadRing read={toggle.read} />
                {t(`library.state.${state}`)}
              </button>
            )}
            <span className="sl-prog" aria-hidden="true">
              {state === 'started' && (
                <>
                  <span className="sl-pct">{percent}%</span>
                  <span className="mini-bar">
                    <span style={{ width: `${percent}%` }} />
                  </span>
                </>
              )}
            </span>
            {onEdit && (
              <button type="button" className="btn icon sl-edit" onClick={() => onEdit(b)} aria-label={t('metadata.edit.editVolume', { title: b.title })}>
                <PencilIcon />
              </button>
            )}
          </li>
        )
      })}
    </ul>
  )
}
