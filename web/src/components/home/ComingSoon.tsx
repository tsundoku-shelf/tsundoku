import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { formatRelease } from '../../api/requests'
import { Cover } from '../shelf/Cover'
import { AsidePending } from './AsidePending'
import { useHomeVolumes } from './queries'

export function ComingSoon() {
  const { t, i18n } = useTranslation()
  const q = useHomeVolumes()
  const items = q.data?.upcoming
  if (!q.isFetched) return <AsidePending />
  if (!items || items.length === 0) return null
  const num = new Intl.NumberFormat(i18n.language)
  return (
    <section aria-labelledby="h-upcoming" className="card side-card">
      <div className="card-head">
        <h2 id="h-upcoming">{t('home.upcoming.title')}</h2>
      </div>
      <ul className="newvol-list">
        {items.map((v) => (
          <li key={`${v.series_id}-${v.number}`}>
            <Link to={`/series/${v.series_id}`} className="newvol-row">
              <span className="thumb">
                <Cover src={v.cover_url} title={v.title} />
              </span>
              <span className="reading-text">
                <span className="reading-title">{v.title}</span>
                <span className="muted small">{[t('home.upcoming.volume', { number: num.format(v.number) }), v.volume_title].filter(Boolean).join(' · ')}</span>
                <span className="small">{formatRelease(v.date, i18n.language)}</span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}
