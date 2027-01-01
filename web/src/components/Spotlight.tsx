import { useQuery, keepPreviousData } from '@tanstack/react-query'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import type { Spotlight as SpotlightData } from '../api/books'
import { bookDetailPath } from './bookMeta'
import { AsidePending } from './home/AsidePending'
import { ReadToggle } from './home/ReadToggle'
import { Cover } from './shelf/Cover'
import { stateOf } from './shelf/state'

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
    // 204 comes back as undefined, which a query may not hold (it would fail and be retried).
    queryFn: () => api<SpotlightData | undefined>('GET', `/books/spotlight?seed=${seed}`).then((d) => d ?? null),
    placeholderData: keepPreviousData,
    staleTime: 60_000,
  })
  const pick = q.data
  if (!pick) return q.isFetched ? null : <AsidePending /> // 204: nothing to suggest
  const { book, series } = pick
  const authors = book.authors.map((a) => a.display_name || a.name).join(', ')
  const summary = (series?.summary || book.summary || '').trim()
  const meta = [book.format.toUpperCase(), book.year ?? series?.year].filter(Boolean).join(' · ')

  return (
    <section aria-labelledby="h-spot" className="card side-card">
      <div className="card-head">
        <h2 id="h-spot">{t('home.spotlight.title')}</h2>
        <p>{t('home.spotlight.hint')}</p>
      </div>
      <AnimatePresence mode="wait" initial={false}>
        <motion.div
          key={book.id}
          className="spot-body-wrap"
          initial={reduce ? false : { opacity: 0, y: 8 }}
          animate={{ opacity: 1, y: 0 }}
          exit={reduce ? { opacity: 0 } : { opacity: 0, y: -8 }}
          transition={{ duration: reduce ? 0 : 0.2 }}
        >
          <div className="spot">
            <span className="spot-cover" aria-hidden="true">
              <Cover src={book.cover_url} title={book.title} />
            </span>
            <div className="spot-body">
              {/* The link is stretched over cover and text; the toggle lies above it. */}
              <Link to={series ? `/series/${series.id}` : bookDetailPath(book)} className="spot-title spot-link">
                {series?.title ?? book.title}
              </Link>
              {series && book.title !== series.title && <span className="muted small">{book.title}</span>}
              {authors && <span className="small">{authors}</span>}
              {series && <span className="muted small">{t('home.spotlight.volumes', { count: series.book_count })}</span>}
              {summary && <p className="spot-summary">{summary}</p>}
              {meta && <span className="muted small">{meta}</span>}
              <ReadToggle book={book} />
            </div>
          </div>
          <div className="spot-actions">
            <Link to={`/read/${book.id}`} className="btn primary">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M3 6c3-1 6-1 9 1 3-2 6-2 9-1v12c-3-1-6-1-9 1-3-2-6-2-9-1zM12 7v12" />
              </svg>
              {t(stateOf(book.progress?.percent ?? 0) === 'started' ? 'library.continueReading' : 'library.read')}
            </Link>
            <button type="button" className="btn icon" aria-label={t('home.spotlight.draw')} title={t('home.spotlight.draw')} onClick={() => setSeed((s) => s + 1)}>
              <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M16 3h5v5M4 20 21 3M21 16v5h-5M15 15l6 6M4 4l5 5" />
              </svg>
            </button>
          </div>
        </motion.div>
      </AnimatePresence>
    </section>
  )
}
