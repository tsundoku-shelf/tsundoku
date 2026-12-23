import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../../api/client'
import { errorText } from '../../lib/errors'
import { SeriesRequestSheet } from './SeriesRequestSheet'
import type { Hit, RequestKind, SearchResult } from '../../api/requests'
import { Notice } from '../Notice'
import { Searching } from '../Searching'
import { segStyle } from '../seg'
import { Cover } from '../shelf/Cover'
import { authorKey, authorsOf, fold, seriesOf, type AuthorEntry } from './grouping'
import { HitCard, SeriesCard, SeriesHitCard } from './HitCards'
import { Chevron, Svg } from './icons'
import { PATH } from './paths'
import { RetryButton } from './RetryButton'

export type TypeChoice = 'all' | RequestKind

type Group = 'authors' | 'series' | 'books' | 'manga' | 'comics'
type GroupChoice = 'all' | Group

export function Results({ search, onClose }: { search: { q: string; type: TypeChoice }; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const lang = i18n.language.slice(0, 2)
  const searchKey = ['requests', 'search', search.q, search.type, lang]
  // The series whose volumes are being chosen; kept here so a new search answer cannot close the sheet.
  const [choosing, setChoosing] = useState<Hit | null>(null)
  const [group, setGroup] = useState<GroupChoice>('all')
  const [author, setAuthor] = useState<AuthorEntry | null>(null)
  const q = useQuery({
    queryKey: searchKey,
    queryFn: () => api<SearchResult>('GET', `/requests/search?q=${encodeURIComponent(search.q)}&type=${search.type}&lang=${lang}`),
    staleTime: 60_000,
    retry: false,
  })
  const data = q.data
  const all = data?.items ?? []
  const hits = author ? all.filter((h) => (h.authors ?? []).some((n) => authorKey(n) === author.key)) : all
  const authors = author ? [] : authorsOf(all, search.q)
  // Collected editions stand apart at the end: single volumes are preferred.
  const single = hits.filter((h) => !h.collection)
  const collected = hits.filter((h) => h.collection)
  const bookSeries = single.filter((h) => h.media_type === 'book' && h.kind === 'series')
  const { series, rest } = seriesOf(
    single.filter((h) => h.media_type === 'book' && h.kind !== 'series'),
    new Set(bookSeries.map((h) => fold(h.title))),
  )
  const manga = single.filter((h) => h.media_type === 'manga')
  const comics = single.filter((h) => h.media_type === 'comic')
  const sections: { id: Group; count: number }[] = [
    { id: 'authors', count: authors.length },
    { id: 'series', count: bookSeries.length + series.length },
    { id: 'books', count: rest.length },
    { id: 'manga', count: manga.length },
    { id: 'comics', count: comics.length },
  ]
  const present = sections.filter((x) => x.count > 0)
  const options: GroupChoice[] = ['all', ...present.map((x) => x.id)]
  const active = options.includes(group) ? group : 'all'
  const show = (g: Group) => (active === 'all' || active === g) && present.some((x) => x.id === g)
  const groupOf = (h: Hit): Group => (h.media_type === 'manga' ? 'manga' : h.media_type === 'comic' ? 'comics' : h.kind === 'series' ? 'series' : 'books')
  const collectedShown = active === 'all' ? collected : collected.filter((h) => groupOf(h) === active)
  const grid = (list: Hit[]) => (
    <ul className="req-hits">
      {list.map((h) => (
        <li key={`${h.media_type}:${h.key}`}>
          {h.kind === 'series' ? <SeriesHitCard hit={h} onChoose={() => setChoosing(h)} /> : <HitCard hit={h} searchKey={searchKey} />}
        </li>
      ))}
    </ul>
  )
  const heading = (g: Group) => <h3 className="label req-group-head">{t(`req.group.${g}`)}</h3>
  return (
    <section className="req-results" aria-label={t('req.results.title')}>
      <div className="req-section-head">
        <h2 className="label">{t('req.results.title')}</h2>
        <button type="button" className="req-link" onClick={onClose}>
          {t('req.results.back')}
        </button>
      </div>
      {q.isPending && <Searching label={t('req.results.searching')} shape="hit" rows={6} />}
      {q.isError && (
        <Notice icon="offline" alert title={t('req.notice.errorTitle')} actions={<RetryButton onClick={() => q.refetch()} />}>
          {errorText(t, q.error)}
        </Notice>
      )}
      {data && data.providers === 0 && (
        <Notice icon="plug" title={t('req.results.noProvidersTitle')}>
          {t('req.results.noProviders')}
        </Notice>
      )}
      {data && data.providers > 0 && data.items.length === 0 && (
        <Notice icon="search" title={t('req.results.noneTitle')}>
          {t('req.results.none', { q: search.q })}
        </Notice>
      )}
      {data && data.failed.length > 0 && <p className="muted small">{t('req.results.failed', { names: data.failed.join(', ') })}</p>}
      {data && all.length > 0 && (
        <div className="req-filter">
          {options.length > 2 && (
            <div className="seg" style={segStyle(options.length, options.indexOf(active))} role="group" aria-label={t('req.group.filter')}>
              {options.map((g) => (
                <button key={g} type="button" aria-pressed={active === g} onClick={() => setGroup(g)}>
                  {t(`req.group.${g}`)}
                </button>
              ))}
            </div>
          )}
          {author && (
            <button type="button" className="chip on req-author-chip" aria-label={t('req.group.authorClear')} onClick={() => setAuthor(null)}>
              {t('req.group.authorChip', { name: author.name })}
              <Svg d={PATH.x} size={12} />
            </button>
          )}
        </div>
      )}
      {data && all.length > 0 && (
        <div className="req-groups">
          {show('authors') && (
            <div className="req-group">
              {heading('authors')}
              <ul className="req-authors">
                {authors.map((a) => (
                  <li key={a.key}>
                    <button type="button" className="req-author" onClick={() => setAuthor(a)}>
                      <span className="req-minis">
                        {a.hits.slice(0, 3).map((h) => (
                          <span key={h.key} className="thumb req-mini">
                            <Cover src={h.cover} title={h.title} placeholder />
                          </span>
                        ))}
                      </span>
                      <span className="req-author-text">
                        <strong className="req-title">{a.name}</strong>
                        <span className="req-meta">{t('req.group.titles', { count: a.hits.length })}</span>
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {show('series') && (
            <div className="req-group">
              {heading('series')}
              {bookSeries.length > 0 && grid(bookSeries)}
              {series.length > 0 && (
                <div className="req-series-list">
                  {series.map((e) => (
                    <SeriesCard key={e.key} entry={e} searchKey={searchKey} render={grid} />
                  ))}
                </div>
              )}
            </div>
          )}
          {show('books') && (
            <div className="req-group">
              {heading('books')}
              {grid(rest)}
            </div>
          )}
          {show('manga') && (
            <div className="req-group">
              {heading('manga')}
              {grid(manga)}
            </div>
          )}
          {show('comics') && (
            <div className="req-group">
              {heading('comics')}
              {grid(comics)}
            </div>
          )}
          {collectedShown.length > 0 && (
            // With nothing but collections they are shown right away.
            <details key={single.length === 0 ? 'open' : 'closed'} className="req-rel-rejected req-collected" open={single.length === 0 || undefined}>
              <summary>
                <Chevron />
                {t('req.series.collected', { count: collectedShown.length })}
              </summary>
              <p className="muted small">{t('req.series.collectedHint')}</p>
              {grid(collectedShown)}
            </details>
          )}
        </div>
      )}
      {choosing && <SeriesRequestSheet hit={choosing} onClose={() => setChoosing(null)} />}
    </section>
  )
}
