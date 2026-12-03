import { useQuery } from '@tanstack/react-query'
import { motion, useReducedMotion } from 'motion/react'
import { useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'
import { api, ApiError, type Book, type Series } from '../api'
import { atLeast, useAuth } from '../auth'
import { EditSheet } from '../components/metadata/EditSheet'
import { PencilIcon } from '../components/icons'
import { Cover } from '../components/shelf/Cover'
import { volumeNumber } from '../components/shelf/entries'
import { formatRelease, formatSize } from '../requests'
import { BackButton } from './BackButton'

/** Language code ("en") as a name in the UI language; unknown codes are shown as they are. */
function languageName(code: string, lang: string) {
  try {
    return new Intl.DisplayNames([lang], { type: 'language' }).of(code) ?? code
  } catch {
    return code
  }
}

/** Detail page of one volume or book: summary, metadata and reading progress. Reading starts from here. */
export default function BookPage() {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const id = Number(useParams().id)
  const canEdit = atLeast(useAuth().data?.user?.role, 'librarian')
  const reduce = useReducedMotion()
  const [editing, setEditing] = useState(false)
  const q = useQuery({ queryKey: ['book', id], queryFn: () => api<Book>('GET', `/books/${id}`) })
  const book = q.data
  const seriesId = book?.series_id ?? null
  // Same key as SeriesPage, so the series is shared and cached between the two pages.
  const sq = useQuery({
    queryKey: ['series', seriesId],
    queryFn: () => api<{ series: Series; books: Book[] }>('GET', `/series/${seriesId}`),
    enabled: seriesId !== null,
  })
  const { prev, next } = useMemo(() => {
    const list = sq.data?.books ?? []
    const i = list.findIndex((b) => b.id === id)
    return { prev: i > 0 ? list[i - 1] : null, next: i >= 0 && i < list.length - 1 ? list[i + 1] : null }
  }, [sq.data, id])

  const percent = book?.progress?.percent ?? 0
  const finished = percent >= 0.999
  const started = percent > 0 && !finished
  const number = book ? volumeNumber(book.number) : undefined
  const authors = book?.authors.map((a) => a.name).join(', ') ?? ''
  const backTo = book ? (book.series_id !== null ? `/series/${book.series_id}` : `/library/${book.library_id}`) : '/library'

  const facts: { label: string; value: ReactNode }[] = []
  if (book) {
    if (book.series_id !== null && book.series_title) {
      facts.push({
        label: t('book.fact.series'),
        value: (
          <Link to={`/series/${book.series_id}`}>
            {number ? `${book.series_title} · ${t('book.volume', { n: number })}` : book.series_title}
          </Link>
        ),
      })
    }
    if (authors) facts.push({ label: t('book.fact.authors'), value: authors })
    if (book.publisher) facts.push({ label: t('book.fact.publisher'), value: book.publisher })
    const released = book.release_date ? formatRelease(book.release_date, lang) : book.year ? String(book.year) : ''
    if (released) facts.push({ label: t('book.fact.released'), value: released })
    if (book.page_count) facts.push({ label: t('book.fact.pages'), value: String(book.page_count) })
    if (book.format) facts.push({ label: t('book.fact.format'), value: book.format.toUpperCase() })
    if (book.size_bytes) facts.push({ label: t('book.fact.size'), value: formatSize(book.size_bytes, lang) })
    if (book.isbn) facts.push({ label: t('book.fact.isbn'), value: book.isbn })
    if (book.language) facts.push({ label: t('book.fact.language'), value: languageName(book.language, lang) })
    if (book.age_rating) facts.push({ label: t('book.fact.ageRating'), value: book.age_rating })
  }
  const summary = book?.summary?.trim()
  const genres = book?.genres ?? []
  const metaLine = book ? [number && t('book.volume', { n: number }), book.series_title, authors].filter(Boolean).join(' · ') : ''

  return (
    <div className="page-wide book-page">
      <div className="page-head">
        <BackButton to={backTo} label={book?.series_title ?? t('library.title')} />
        <div className="page-head-text">
          <h1 className="page-title">{book?.title}</h1>
          {book && <span className="page-meta">{metaLine}</span>}
        </div>
        {book && (
          <div className="page-actions">
            {canEdit && (
              <button type="button" className="btn" onClick={() => setEditing(true)}>
                <PencilIcon />
                {t('book.edit')}
              </button>
            )}
            <Link to={`/read/${book.id}`} className="btn primary">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M3 6c3-1 6-1 9 1 3-2 6-2 9-1v12c-3-1-6-1-9 1-3-2-6-2-9-1zM12 7v12" />
              </svg>
              {t(started ? 'book.resume' : finished ? 'book.again' : 'book.read')}
            </Link>
          </div>
        )}
      </div>
      {q.isError && <p className="error">{q.error instanceof ApiError && q.error.status === 404 ? t('book.notFound') : t('errors.network')}</p>}
      {book && (
        <section className="series-card book-card" aria-label={t('book.about')}>
          {/* Pulled off the shelf: a short spring from slightly smaller and lower to rest. */}
          <motion.span
            className="book-cover"
            initial={reduce ? false : { scale: 0.96, y: 14 }}
            animate={{ scale: 1, y: 0 }}
            transition={{ type: 'spring', stiffness: 260, damping: 24, mass: 0.9 }}
          >
            <Cover src={book.cover_url} title={book.title} />
          </motion.span>
          <div className="book-about series-text">
            {summary ? <p className="series-summary">{summary}</p> : <p className="series-summary muted small">{t('book.noDescription')}</p>}
            {genres.length > 0 && (
              <ul className="chips series-chips">
                {genres.map((g) => (
                  <li key={g} className="chip">
                    {g}
                  </li>
                ))}
              </ul>
            )}
          </div>
          <div className="book-meta series-text">
            {percent > 0 && (
              <div className="book-progress" role="group" aria-label={t('book.progressLabel')}>
                <span className="bar" aria-hidden="true">
                  <span style={{ width: `${Math.min(100, Math.round(percent * 100))}%` }} />
                </span>
                <span className="small muted">{t('book.progress', { percent: Math.min(100, Math.round(percent * 100)) })}</span>
              </div>
            )}
            <dl className="series-facts">
              {facts.map((f) => (
                <div key={f.label} className="series-fact">
                  <dt>{f.label}</dt>
                  <dd>{f.value}</dd>
                </div>
              ))}
            </dl>
          </div>
          {(prev || next) && (
            <nav className="book-nav" aria-label={t('book.volumeNav')}>
              {prev ? (
                <Link to={`/book/${prev.id}`} className="btn" aria-label={t('book.prevAria', { title: prev.title })}>
                  ‹ {volumeNumber(prev.number) ? t('book.prev', { n: volumeNumber(prev.number) }) : prev.title}
                </Link>
              ) : (
                <span />
              )}
              {next && (
                <Link to={`/book/${next.id}`} className="btn" aria-label={t('book.nextAria', { title: next.title })}>
                  {volumeNumber(next.number) ? t('book.next', { n: volumeNumber(next.number) }) : next.title} ›
                </Link>
              )}
            </nav>
          )}
        </section>
      )}
      {editing && book && <EditSheet type="book" id={book.id} title={book.title} onClose={() => setEditing(false)} />}
    </div>
  )
}
