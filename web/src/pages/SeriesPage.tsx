import { useQuery } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'
import { api, ApiError, type Book, type Series } from '../api'
import { atLeast, useAuth } from '../auth'
import { EditSheet } from '../components/metadata/EditSheet'
import { volumeEntry } from '../components/shelf/entries'
import { Shelf } from '../components/shelf/Shelf'
import { splitRows, useWidth } from '../components/shelf/rows'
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
  const books = q.data?.books
  const rows = useMemo(() => splitRows(books ?? [], width, () => 100, 18, 32, PER_ROW), [books, width])
  const series = q.data?.series
  const next = useMemo(() => (books ? nextToRead(books) : null), [books])

  const starts = rows.map((_, i) => rows.slice(0, i).reduce((n, r) => n + r.length, 1))
  return (
    <motion.div className="page-wide" initial={{ opacity: 0, x: 24 }} animate={{ opacity: 1, x: 0 }} transition={{ duration: 0.28 }}>
      <div className="page-head">
        <BackButton to={series ? `/library/${series.library_id}` : '/library'} label={t('library.title')} />
        <div className="head-text">
          <h1>{series?.title}</h1>
          {series && (
            <span className="meta">
              {[series.author, t('library.volumes', { count: series.book_count })].filter(Boolean).join(' · ')}
            </span>
          )}
        </div>
        <div className="head-actions">
          {series && canEdit && (
            <button type="button" onClick={() => setEditing({ type: 'series', id: series.id, title: series.title })}>
              {t('metadata.edit.open')}
            </button>
          )}
          {next && (
            <Link to={`/read/${next.book.id}`} className="button primary read-action">
              {t(next.resume ? 'library.continueReading' : 'library.startReading')}
            </Link>
          )}
        </div>
      </div>
      {series && (series.summary || series.genres?.length || series.year || series.publisher) && (
        <section className="series-about" aria-label={t('metadata.about')}>
          {series.summary && <p className="series-summary">{series.summary}</p>}
          <ul className="chips about-chips">
            {[series.year, series.publisher, series.status && t(`metadata.edit.option.status.${series.status}`), ...(series.genres ?? [])]
              .filter(Boolean)
              .map((c) => (
                <li key={String(c)} className="chip static">{c}</li>
              ))}
          </ul>
        </section>
      )}
      {q.isError && (
        <p className="error">{q.error instanceof ApiError && q.error.status === 404 ? t('library.notFound') : t('errors.network')}</p>
      )}
      <div ref={box} className="shelves">
        {rows.map((row, i) => {
          const start = starts[i]
          return (
            <motion.section
              key={row[0].id}
              aria-label={t('library.range', { from: start, to: start + row.length - 1 })}
              initial={{ opacity: 0, y: 14 }}
              animate={{ opacity: 1, y: 0 }}
              transition={{ duration: 0.3, delay: Math.min(i, 5) * 0.07 }}
            >
              <div className="section-head">
                <h2 className="label">{t('library.range', { from: start, to: start + row.length - 1 })}</h2>
              </div>
              <Shelf entries={row.map((b) => volumeEntry(b, t, canEdit ? (v) => setEditing({ type: 'book', id: v.id, title: v.title }) : undefined))} />
            </motion.section>
          )
        })}
      </div>
      {editing && <EditSheet type={editing.type} id={editing.id} title={editing.title} onClose={() => setEditing(null)} />}
    </motion.div>
  )
}
