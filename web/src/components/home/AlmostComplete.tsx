import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Cover } from '../shelf/Cover'
import { numberList } from './logic'
import { useHomeVolumes } from './queries'

export function AlmostComplete() {
  const { t, i18n } = useTranslation()
  const items = useHomeVolumes().data?.almost
  if (!items || items.length === 0) return null
  return (
    <section aria-labelledby="h-almost">
      <h2 id="h-almost" className="label">
        {t('home.almost.title')}
      </h2>
      <ul className="almost-list">
        {items.map((s) => (
          <li key={s.series_id}>
            <Link to={`/series/${s.series_id}`} className="almost-card">
              <span className="thumb">
                <Cover src={s.cover_url} title={s.title} />
              </span>
              <span className="reading-text">
                <span className="reading-title">{s.title}</span>
                <span className="small">{t('home.almost.have', { have: s.have, count: s.total })}</span>
                <span className="bar" aria-hidden="true">
                  <span style={{ width: `${s.total > 0 ? Math.min(100, (s.have / s.total) * 100) : 0}%` }} />
                </span>
                {s.missing.length > 0 && <span className="muted small">{t('home.almost.missing', { count: s.missing.length, list: numberList(s.missing, i18n.language) })}</span>}
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}
