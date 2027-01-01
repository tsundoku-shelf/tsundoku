import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import type { Book } from '../api/books'
import { bookDetailPath } from './bookMeta'
import { AsidePending } from './home/AsidePending'
import { ReadToggle } from './home/ReadToggle'
import { Cover } from './shelf/Cover'

/** Volumes that arrived later in a series, series the user is reading first. */
export function NewVolumes() {
  const { t, i18n } = useTranslation()
  const q = useQuery({ queryKey: ['books', 'new-volumes'], queryFn: () => api<Book[]>('GET', '/books/new-volumes?limit=5') })
  if (!q.isFetched) return <AsidePending />
  if (!q.data || q.data.length === 0) return null
  const num = new Intl.NumberFormat(i18n.language)
  return (
    <section aria-labelledby="h-newvol" className="card side-card">
      <div className="card-head">
        <h2 id="h-newvol">{t('home.newVolumes.title')}</h2>
      </div>
      <div>
        <ul className="newvol-list">
          {q.data.map((b) => (
            <li key={b.id} className="newvol-item">
              <div className="newvol-row">
                <span className="thumb" aria-hidden="true">
                  <Cover src={b.cover_url} title={b.title} />
                </span>
                <div className="reading-text">
                  {/* The link is stretched over the row; the toggle lies above it. */}
                  <Link to={bookDetailPath(b)} className="reading-title newvol-link">
                    {b.number != null
                      ? t('home.newVolumes.volume', { series: b.series_title, number: num.format(b.number) })
                      : (b.series_title ?? b.title)}
                  </Link>
                  {b.number != null && b.title !== b.series_title && <span className="muted small">{b.title}</span>}
                  <ReadToggle book={b} />
                </div>
              </div>
              <Link to={`/read/${b.id}`} className="newvol-read" aria-label={t('library.readVolume', { title: b.title })} title={t('library.read')}>
                <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <path d="M12 6.5C10 5 7 4.5 4 5v13c3-.5 6 0 8 1.5 2-1.5 5-2 8-1.5V5c-3-.5-6 0-8 1.5zM12 6.5V19.5" />
                </svg>
              </Link>
            </li>
          ))}
        </ul>
      </div>
    </section>
  )
}
