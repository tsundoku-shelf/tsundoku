import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../../api/client'
import { isMoving, requestsKey, requestsRefetchInterval, type RequestList, type RequestStatus } from '../../api/requests'
import { Cover } from '../shelf/Cover'
import { AsidePending } from './AsidePending'

/** What is closest to the shelf comes first. */
const ORDER: RequestStatus[] = ['importing', 'downloading', 'searching', 'approved']

/** Open requests that are being worked on. */
export function OnTheWay() {
  const { t, i18n } = useTranslation()
  const q = useQuery({
    queryKey: [...requestsKey, 'open'],
    queryFn: () => api<RequestList>('GET', '/requests?filter=open'),
    refetchInterval: (query) => requestsRefetchInterval(query.state.data),
  })
  const items = (q.data?.items ?? [])
    .filter((r) => isMoving(r.status))
    .sort((a, b) => ORDER.indexOf(a.status) - ORDER.indexOf(b.status))
    .slice(0, 4)
  if (!q.isFetched) return <AsidePending />
  if (items.length === 0) return null
  const percent = new Intl.NumberFormat(i18n.language, { style: 'percent' })
  return (
    <section aria-labelledby="h-onway" className="card side-card">
      <div className="card-head">
        <h2 id="h-onway">{t('home.requests.title')}</h2>
      </div>
      <ul className="newvol-list">
        {items.map((r) => {
          const progress = r.status === 'downloading' && r.download ? r.download.progress : null
          return (
            <li key={r.id} className="newvol-row onway-row">
              <span className="thumb">
                <Cover src={r.cover} title={r.title} placeholder />
              </span>
              <span className="reading-text">
                <span className="reading-title">{r.title}</span>
                <span className="muted small">
                  {[r.volume != null ? t('req.volume', { n: r.volume }) : '', t(`req.status.${r.status}`), progress != null ? percent.format(progress) : ''].filter(Boolean).join(' · ')}
                </span>
                {progress != null && (
                  <span className="bar" role="progressbar" aria-label={r.title} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(progress * 100)}>
                    <span style={{ width: `${Math.round(progress * 100)}%` }} />
                  </span>
                )}
              </span>
            </li>
          )
        })}
      </ul>
      <Link to="/requests" className="more onway-more">
        {t('home.requests.all')}
      </Link>
    </section>
  )
}
