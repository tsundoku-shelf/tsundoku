import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../../api/client'
import { errorText } from '../../lib/errors'
import { downloadsStatusKey, formatRelease, formatSpeed, watchedKey, type ClientStatus, type DownloadsStatus, type WatchedSeries } from '../../api/requests'
import { ClientLogo } from '../ClientLogo'

/** The download clients and what they are doing now; refreshed every few seconds while the page is visible. */
export function DownloadsCard({ admin }: { admin: boolean }) {
  const { t, i18n } = useTranslation()
  const q = useQuery({
    queryKey: downloadsStatusKey,
    queryFn: () => api<DownloadsStatus>('GET', '/requests/downloads/status'),
    refetchInterval: 5_000,
    retry: false,
  })
  const line = (c: ClientStatus) => {
    if (!c.enabled) return t('req.downloads.off')
    if (!c.reachable) return t('req.downloads.unreachable')
    if (c.active === 0) return t('req.downloads.idle')
    return `${t('req.downloads.active', { count: c.active })} · ↓ ${formatSpeed(c.speed, i18n.language)}`
  }
  return (
    <>
      <section className="card" aria-label={t('req.downloads.title')}>
        <div className="card-head">
          <h2>{t('req.downloads.title')}</h2>
        </div>
        {q.isPending && <p className="muted small req-aside-note">{t('req.downloads.loading')}</p>}
        {q.isError && <p className="error small req-aside-note">{errorText(t, q.error)}</p>}
        {q.data?.clients.length === 0 && <p className="muted small req-aside-note">{t('req.downloads.none')}</p>}
        {q.data?.clients.map((c) => (
          <div key={c.id} className={`req-client${c.enabled ? '' : ' off'}`}>
            <ClientLogo kind={c.kind} />
            <span className="req-client-text">
              <strong>{c.name}</strong>
              <span className={`small ${c.enabled && !c.reachable ? 'req-bad' : 'muted'}`}>{line(c)}</span>
            </span>
          </div>
        ))}
        <p className="muted small req-aside-note">{t('req.downloads.note')}</p>
        {admin && (
          <Link to="/admin/downloads" className="btn req-aside-btn">
            {t('req.downloads.manage')}
          </Link>
        )}
      </section>
    </>
  )
}

/** The series whose new volumes are fetched automatically, with the volume that is expected next. */
export function WatchedCard() {
  const { t, i18n } = useTranslation()
  const q = useQuery({
    queryKey: watchedKey,
    queryFn: () => api<{ items: WatchedSeries[] }>('GET', '/requests/watched'),
    refetchInterval: 60_000,
    retry: false,
  })
  return (
    <section className="card" aria-label={t('req.watched.title')}>
      <div className="card-head">
        <h2>{t('req.watched.title')}</h2>
      </div>
      {q.isPending && <p className="muted small req-aside-note">{t('req.watched.loading')}</p>}
      {q.isError && <p className="error small req-aside-note">{errorText(t, q.error)}</p>}
      {q.data?.items.length === 0 && <p className="muted small req-aside-note">{t('req.watched.none')}</p>}
      {q.data?.items.map((w) => {
        const date = w.next ? formatRelease(w.next.date, i18n.language) : ''
        return (
          <Link key={w.series_id} to={`/series/${w.series_id}`} className="req-watch">
            <strong>{w.title}</strong>
            <span className="small muted">
              {w.next ? (date ? t('req.watched.next', { number: w.next.number, date }) : t('req.vol.announced')) : t('req.watched.nextNone')}
              {w.missing > 0 && ` · ${t('req.watched.missing', { count: w.missing })}`}
            </span>
          </Link>
        )
      })}
    </section>
  )
}
