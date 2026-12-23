import { useQuery } from '@tanstack/react-query'
import { useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../../api/client'
import { AsidePending } from './AsidePending'
import { monthBars } from './logic'

type YearData = { year: number; total: number; months: number[]; days: number; streak: number; best_streak: number }

/** Finished volumes and reading days of this year, with one bar per month. */
export function ReadingYear() {
  const { t, i18n } = useTranslation()
  const [tz] = useState(() => Intl.DateTimeFormat().resolvedOptions().timeZone)
  const [now] = useState(() => new Date())
  const q = useQuery({ queryKey: ['reading', 'year', tz], queryFn: () => api<YearData>('GET', `/reading/year?tz=${encodeURIComponent(tz)}`) })
  const data = q.data
  if (!q.isFetched) return <AsidePending />
  if (!data || (data.total === 0 && data.days === 0)) return null
  const num = new Intl.NumberFormat(i18n.language)
  const long = new Intl.DateTimeFormat(i18n.language, { month: 'long', timeZone: 'UTC' })
  const narrow = new Intl.DateTimeFormat(i18n.language, { month: 'narrow', timeZone: 'UTC' })
  const bars = monthBars(data.months, data.year, now)
  const date = (month: number) => new Date(Date.UTC(data.year, month, 1))
  return (
    <section aria-labelledby="h-year" className="card side-card year-card">
      <div className="card-head">
        <h2 id="h-year">{t('home.year.title')}</h2>
      </div>
      <p className="year-total">
        <strong>{num.format(data.total)}</strong>
        <span className="muted small">{t('home.year.finished', { count: data.total })}</span>
      </p>
      <dl className="year-figures">
        <div>
          <dt className="muted small">{t('home.year.streak')}</dt>
          <dd>
            {num.format(data.streak)}
            <span className="muted small">{t('home.year.best', { value: num.format(data.best_streak) })}</span>
          </dd>
        </div>
        <div>
          <dt className="muted small">{t('home.year.days', { year: data.year })}</dt>
          <dd>{num.format(data.days)}</dd>
        </div>
      </dl>
      <div className="year-chart" role="group" aria-label={t('home.year.chart', { year: data.year })}>
        {bars.map((b) => {
          const label = t('home.year.month', { month: long.format(date(b.month)), count: b.value })
          return (
            <div key={b.month} className="year-col" tabIndex={0} role="img" aria-label={label}>
              <span className="year-plot">
                {b.value > 0 && (
                  <span className="year-bar" style={{ '--h': b.height } as CSSProperties}>
                    {b.peak && <span className="year-peak">{num.format(b.value)}</span>}
                  </span>
                )}
              </span>
              <span className="year-letter" aria-hidden="true">
                {narrow.format(date(b.month))}
              </span>
              <span className="year-tip" aria-hidden="true">
                {label}
              </span>
            </div>
          )
        })}
      </div>
    </section>
  )
}
