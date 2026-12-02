import { useQuery, keepPreviousData } from '@tanstack/react-query'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, type Spotlight as SpotlightData } from '../api'
import { Cover } from './shelf/Cover'

/** Days since the epoch in the local time zone, so the pick changes once a day. */
function todaySeed() {
  const d = new Date()
  return Math.floor((Date.UTC(d.getFullYear(), d.getMonth(), d.getDate())) / 86_400_000)
}

/** A book pulled from the unread pile: the first volume of an unstarted series or a standalone book. */
export function Spotlight() {
  const { t } = useTranslation()
  const reduce = useReducedMotion()
  const [seed, setSeed] = useState(todaySeed)
  const q = useQuery({
    queryKey: ['spotlight', seed],
    queryFn: () => api<SpotlightData | undefined>('GET', `/books/spotlight?seed=${seed}`),
    placeholderData: keepPreviousData,
    staleTime: 60_000,
  })
  const pick = q.data
  if (!pick) return null // 204: nothing to suggest (or still loading)
  const { book, series } = pick
  const authors = book.authors.map((a) => a.name).join(', ')
  const summary = (series?.summary || book.summary || '').trim()
  const meta = [book.format.toUpperCase(), book.year ?? series?.year].filter(Boolean).join(' · ')

  const body: ReactNode = (
    <>
      <span className="spot-cover">
        <Cover src={book.cover_url} title={book.title} />
      </span>
      <span className="spot-body">
        <span className="spot-title">{series?.title ?? book.title}</span>
        {series && book.title !== series.title && <span className="muted small">{book.title}</span>}
        {authors && <span className="small">{authors}</span>}
        {series && <span className="muted small">{t('home.spotlight.volumes', { count: series.book_count })}</span>}
        {summary && <p className="spot-summary">{summary}</p>}
        {meta && <span className="muted small">{meta}</span>}
      </span>
    </>
  )

  return (
    <section aria-labelledby="h-spot" className="aside-card">
      <div className="card-head">
        <h2 id="h-spot" className="label">
          {t('home.spotlight.title')}
        </h2>
        <button type="button" className="dice" aria-label={t('home.spotlight.draw')} title={t('home.spotlight.draw')} onClick={() => setSeed((s) => s + 1)}>
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <rect x="3.5" y="3.5" width="17" height="17" rx="3" />
            <circle cx="8.5" cy="8.5" r="1" />
            <circle cx="15.5" cy="8.5" r="1" />
            <circle cx="12" cy="12" r="1" />
            <circle cx="8.5" cy="15.5" r="1" />
            <circle cx="15.5" cy="15.5" r="1" />
          </svg>
        </button>
      </div>
      <div className="card">
        <AnimatePresence mode="wait" initial={false}>
          <motion.div
            key={book.id}
            initial={reduce ? false : { opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            exit={reduce ? { opacity: 0 } : { opacity: 0, y: -8 }}
            transition={{ duration: reduce ? 0 : 0.2 }}
          >
            {series ? (
              <Link to={`/series/${series.id}`} className="spot">
                {body}
              </Link>
            ) : (
              <Link to={`/read/${book.id}`} className="spot">
                {body}
              </Link>
            )}
            <Link to={`/read/${book.id}`} className="button primary spot-read">
              {t(book.progress && book.progress.percent > 0 ? 'library.continueReading' : 'library.startReading')}
            </Link>
          </motion.div>
        </AnimatePresence>
      </div>
    </section>
  )
}
