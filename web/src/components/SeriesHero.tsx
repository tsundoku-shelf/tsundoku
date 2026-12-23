import { Fragment, useState, type ReactNode } from 'react'
import { Summary } from './Summary'
import { useTranslation } from 'react-i18next'
import type { Book, Series } from '../api/books'
import { AuthorLink } from './authors/AuthorLink'
import { HeadCard, HeadProgress } from './HeadCard'
import type { ReadToggleProps } from './quickRead'
import { ReadRing } from './ReadRing'
import { Cover } from './shelf/Cover'

/**
 * The series picture (or, without one, the first cover) behind the head card. How it is shown is up to the theme
 * (tokens --hero-*): blurred and faded into the page in Paper, in the right third only, grey and with halftone dots
 * in Ink, so the text always sits on a plain ground.
 */
export function SeriesBanner({ series }: { series: Series }) {
  const picture = (series.banner ?? 0) > 0 ? `/api/v1/series/${series.id}/banner?v=${series.banner}` : series.cover_url
  // The picture's motif stays in view when the header crops it.
  const focusPos = (series.banner ?? 0) > 0 && series.banner_focus ? { objectPosition: `${Math.round(series.banner_focus[0] * 100)}% ${Math.round(series.banner_focus[1] * 100)}%` } : undefined
  const [failed, setFailed] = useState<string | null>(null)
  if (!picture || failed === picture) return null
  return (
    <>
      <span className="hero-bg" aria-hidden="true">
        <img src={picture} alt="" decoding="async" style={focusPos} onError={() => setFailed(picture)} />
      </span>
      <span className="hero-veil" aria-hidden="true" />
    </>
  )
}

/**
 * Header of a series page: cover, title, author, summary and chips on top; below, attached to the same card, the
 * toolbar with the reading progress, the state of the shelf (`shelf`) and the actions (`actions`).
 */
export function SeriesHero({ series, books, read, toggle, back, shelf, actions, note }: { series: Series; books?: Book[]; read: number; /** Marks the whole series read or unread, next to the progress. */ toggle?: ReadToggleProps; back: ReactNode; shelf?: ReactNode; actions: ReactNode; note?: ReactNode }) {
  const { t } = useTranslation()
  const total = books?.length ?? 0
  const percent = total > 0 ? Math.round((read / total) * 100) : 0
  const status = series.status ? t(`metadata.edit.option.status.${series.status}`) : ''
  const chips = [series.year ? String(series.year) : '', series.publisher ?? '', ...(series.genres ?? [])].filter(Boolean)
  const meta = [series.author && series.author_id ? <AuthorLink key="a" id={series.author_id} name={series.author} display={series.author} /> : series.author, series.book_count > 0 && t('library.volumes', { count: series.book_count }), read > 0 && t('library.readCount', { count: read })]
    .filter(Boolean)
    .map((part, i) => <Fragment key={i}>{i > 0 && ' · '}{part}</Fragment>)
  return (
    <HeadCard
      label={t('metadata.about')}
      banner={<SeriesBanner series={series} />}
      cover={
        <span className="head-cover">
          <Cover src={series.cover_url} title={series.title} />
        </span>
      }
      kicker={
        <>
          {back}
          <span className="page-meta">{meta}</span>
        </>
      }
      title={<h1 className="hero-title">{series.title}</h1>}
      body={
        <>
          {series.summary ? <Summary className="hero-summary" text={series.summary} lines={3} /> : <p className="hero-summary muted small">{t('library.noDescription')}</p>}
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
        </>
      }
      bar={
        <>
          {total > 0 && (
            <div className="head-read">
              {toggle && (
                <button type="button" className="btn icon head-toggle" aria-pressed={toggle.read} aria-label={toggle.label} title={toggle.hint ?? toggle.label} onClick={toggle.onToggle}>
                  <ReadRing read={toggle.read} />
                </button>
              )}
              <HeadProgress text={t('library.heroRead', { read, total })} value={`${percent} %`} percent={percent} label={t('library.heroRead', { read, total })} />
            </div>
          )}
          {total > 0 && shelf && <span className="head-div" aria-hidden="true" />}
          {shelf}
          <div className="head-actions">{actions}</div>
          <div className="head-note">{note}</div>
        </>
      }
    />
  )
}
