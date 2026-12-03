import { useQuery } from '@tanstack/react-query'
import { useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'
import { api, ApiError, type Book, type Series } from '../api'
import { atLeast, useAuth } from '../auth'
import { EditSheet } from '../components/metadata/EditSheet'
import { Cover } from '../components/shelf/Cover'
import { volumeEntry } from '../components/shelf/entries'
import { Shelf } from '../components/shelf/Shelf'
import { splitRows, useWidth } from '../components/shelf/rows'
import { COMPACT_QUERY, shelfMetrics, useMedia } from '../components/shelf/spines'
import { PencilIcon } from '../components/icons'
import { BackButton } from './BackButton'

const PER_ROW = 9

/** The volume to read next: the one last read if unfinished, else the first unread, else the first. */
function nextToRead(books: Book[]): { book: Book; resume: boolean } | null {
  if (books.length === 0) return null
  const started = books.filter((b) => b.progress && b.progress.percent > 0)
  const last = started.sort((a, b) => b.progress!.updated_at.localeCompare(a.progress!.updated_at))[0]
  if (last && last.progress!.percent < 0.999) return { book: last, resume: true }
  const unread = books.find((b) => !b.progress || b.progress.percent < 0.999)
  return { book: unread ?? books[0], resume: false }
}

/** A series as shelves of volumes standing frontal, each with its number. */
export default function SeriesPage() {
  const { t } = useTranslation()
  const id = Number(useParams().id)
  const canEdit = atLeast(useAuth().data?.user?.role, 'librarian')
  const [editing, setEditing] = useState<{ type: 'series' | 'book'; id: number; title: string } | null>(null)
  const q = useQuery({ queryKey: ['series', id], queryFn: () => api<{ series: Series; books: Book[] }>('GET', `/series/${id}`) })
  const box = useRef<HTMLDivElement>(null)
  const width = useWidth(box)
  const compact = useMedia(COMPACT_QUERY)
  const books = q.data?.books
  const rows = useMemo(() => {
    const m = shelfMetrics(compact)
    return splitRows(books ?? [], width, () => m.cover, m.gap, m.pad, PER_ROW)
  }, [books, width, compact])
  const series = q.data?.series
  const next = useMemo(() => (books ? nextToRead(books) : null), [books])
  const read = books?.filter((b) => (b.progress?.percent ?? 0) >= 0.999).length ?? 0

  const starts = rows.map((_, i) => rows.slice(0, i).reduce((n, r) => n + r.length, 1))
  const chips: { text: string; accent?: boolean }[] = []
  if (series) {
    if (series.year) chips.push({ text: String(series.year) })
    if (series.publisher) chips.push({ text: series.publisher })
    if (series.status) chips.push({ text: t(`metadata.edit.option.status.${series.status}`), accent: true })
    for (const g of series.genres ?? []) chips.push({ text: g })
  }
  return (
    <div className="page-wide">
      <div className="page-head">
        <BackButton to={series ? `/library/${series.library_id}` : '/library'} label={t('library.title')} />
        <div className="page-head-text">
          <h1 className="page-title">{series?.title}</h1>
          {series && (
            <span className="page-meta">
              {[series.author, t('library.volumes', { count: series.book_count }), read > 0 && t('library.readCount', { count: read })]
                .filter(Boolean)
                .join(' · ')}
            </span>
          )}
        </div>
        <div className="page-actions">
          {series && canEdit && (
            <button type="button" className="btn" onClick={() => setEditing({ type: 'series', id: series.id, title: series.title })}>
              <PencilIcon />
              {t('metadata.edit.open')}
            </button>
          )}
          {next && (
            <Link to={`/read/${next.book.id}`} className="btn primary">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M3 6c3-1 6-1 9 1 3-2 6-2 9-1v12c-3-1-6-1-9 1-3-2-6-2-9-1zM12 7v12" />
              </svg>
              {t(next.resume ? 'library.continueReading' : 'library.startReading')}
            </Link>
          )}
        </div>
      </div>
      {series && (series.summary || chips.length > 0) && (
        <section className="series-card" aria-label={t('metadata.about')}>
          <span className="series-cover">
            <Cover src={series.cover_url} title={series.title} />
          </span>
          <div className="series-text">
            {series.summary && <p className="series-summary">{series.summary}</p>}
            {chips.length > 0 && (
              <ul className="chips series-chips">
                {chips.map((c) => (
                  <li key={c.text} className={`chip${c.accent ? ' accent' : ''}`}>
                    {c.text}
                  </li>
                ))}
              </ul>
            )}
          </div>
        </section>
      )}
      {q.isError && (
        <p className="error">{q.error instanceof ApiError && q.error.status === 404 ? t('library.notFound') : t('errors.network')}</p>
      )}
      <div ref={box} className="shelves">
        {rows.map((row, i) => {
          const start = starts[i]
          return (
            <section key={row[0].id} aria-label={t('library.range', { from: start, to: start + row.length - 1 })}>
              <div className="section-head">
                <h2 className="label">{t('library.range', { from: start, to: start + row.length - 1 })}</h2>
                {i === 0 && <span className="meta">{t('library.readHint')}</span>}
              </div>
              <Shelf entries={row.map((b) => volumeEntry(b, t, canEdit ? (v) => setEditing({ type: 'book', id: v.id, title: v.title }) : undefined))} />
            </section>
          )
        })}
      </div>
      {editing && <EditSheet type={editing.type} id={editing.id} title={editing.title} onClose={() => setEditing(null)} />}
    </div>
  )
}
