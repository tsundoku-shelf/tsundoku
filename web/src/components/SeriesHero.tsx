import { Fragment, useState, type ReactNode } from 'react'
import { Summary } from './Summary'
import { useTranslation } from 'react-i18next'
import type { Book, Series } from '../api'
import { AuthorLink } from './authors/AuthorLink'
import { Cover } from './shelf/Cover'

/**
 * Header of a series page: the series picture (or, without one, the first cover) behind it, then the cover, title,
 * author, summary and chips; the reading progress and the actions sit beside (below on narrow screens). How the picture
 * is shown is up to the theme (tokens --hero-*): blurred and faded into the page in Paper, in the right third only,
 * grey and with halftone dots in Ink, so the text always sits on a plain ground.
 */
export function SeriesHero({ series, books, read, back, actions, readAll }: { series: Series; books?: Book[]; read: number; back: ReactNode; actions: ReactNode; readAll?: ReactNode }) {
  const { t } = useTranslation()
  const picture = (series.banner ?? 0) > 0 ? `/api/v1/series/${series.id}/banner?v=${series.banner}` : series.cover_url
  // The picture's motif stays in view when the header crops it.
  const focusPos = (series.banner ?? 0) > 0 && series.banner_focus ? { objectPosition: `${Math.round(series.banner_focus[0] * 100)}% ${Math.round(series.banner_focus[1] * 100)}%` } : undefined
  const [failed, setFailed] = useState<string | null>(null)
  const total = books?.length ?? 0
  const percent = total > 0 ? Math.round((read / total) * 100) : 0
  const status = series.status ? t(`metadata.edit.option.status.${series.status}`) : ''
  const chips = [series.year ? String(series.year) : '', series.publisher ?? '', ...(series.genres ?? [])].filter(Boolean)
  const meta = [series.author && series.author_id ? <AuthorLink key="a" id={series.author_id} name={series.author} /> : series.author, t('library.volumes', { count: series.book_count }), read > 0 && t('library.readCount', { count: read })]
    .filter(Boolean)
    .map((part, i) => <Fragment key={i}>{i > 0 && ' · '}{part}</Fragment>)
  return (
    <div className="series-top-in">
      <section className="series-hero" aria-label={t('metadata.about')}>
        {picture && failed !== picture && (
          <>
            <span className="hero-bg" aria-hidden="true">
              <img src={picture} alt="" decoding="async" style={focusPos} onError={() => setFailed(picture)} />
            </span>
            <span className="hero-veil" aria-hidden="true" />
          </>
        )}
        <span className="hero-cover">
          <Cover src={series.cover_url} title={series.title} />
        </span>
        <div className="hero-text">
          <div className="hero-kicker">
            {back}
            <span className="page-meta">{meta}</span>
          </div>
          <h1 className="hero-title">{series.title}</h1>
          {series.summary ? <Summary className="hero-summary" text={series.summary} /> : <p className="hero-summary muted small">{t('library.noDescription')}</p>}
          {(chips.length > 0 || status) && (
            <ul className="chips hero-chips">
              {chips.slice(0, 2).map((c) => (
                <li key={c} className="chip">
                  {c}
                </li>
              ))}
              {status && <li className="chip accent">{status}</li>}
              {chips.slice(2).map((c) => (
                <li key={c} className="chip">
                  {c}
                </li>
              ))}
            </ul>
          )}
        </div>
      </section>
      <div className="hero-side">
        {total > 0 && (
          <div className="hero-prog">
            <div className="hero-prog-line">
              <span>{t('library.heroRead', { read, total })}</span>
              <span>{percent} %</span>
            </div>
            <span className="bar" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent} aria-label={t('library.heroRead', { read, total })}>
              <span style={{ width: `${percent}%` }} />
            </span>
          </div>
        )}
        <div className="page-actions pair hero-actions">{actions}</div>
        {readAll && <div className="hero-readall">{readAll}</div>}
      </div>
    </div>
  )
}
