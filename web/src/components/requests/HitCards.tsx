import { useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../../api/client'
import { errorText } from '../../lib/errors'
import { requestBody, requestsKey, type Hit, type RequestItem, type SearchResult } from '../../api/requests'
import { Cover } from '../shelf/Cover'
import { openVolumes, type SeriesEntry } from './grouping'
import { Svg } from './icons'
import { PATH } from './paths'

const postRequest = (hit: Hit) => api<{ request: RequestItem; created: boolean }>('POST', '/requests', requestBody(hit))

/** Marks a hit as requested in the search cache, without asking the providers again. */
function markRequested(qc: QueryClient, searchKey: string[], hit: Hit) {
  qc.setQueryData<SearchResult>(searchKey, (old) => old && { ...old, items: old.items.map((x) => (x.key === hit.key && x.media_type === hit.media_type ? { ...x, requested: true } : x)) })
}

export function SeriesCard({ entry, searchKey, render }: { entry: SeriesEntry; searchKey: string[]; render: (hits: Hit[]) => ReactNode }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const first = entry.hits[0]
  const todo = openVolumes(entry.hits)
  const taken = entry.hits.some((h) => h.requested) ? 'requested' : entry.hits.some((h) => h.in_library) ? 'inLibrary' : null
  // One after another; each is marked as it succeeds, so after an error the next click continues. Everything is
  // done in the function and the options, which also run when the card is gone meanwhile.
  const requestAll = useMutation({
    mutationFn: async ({ hits, key }: { hits: Hit[]; key: string[] }) => {
      for (const hit of hits) {
        await postRequest(hit)
        markRequested(qc, key, hit)
      }
      return hits.length
    },
    onSettled: () => void qc.invalidateQueries({ queryKey: requestsKey }),
  })
  return (
    <div className="req-series">
      <div className="req-series-card">
        <button type="button" className="req-series-head" aria-expanded={open} onClick={() => setOpen(!open)}>
          <span className="thumb req-mini">
            <Cover src={first.cover} title={entry.name} placeholder />
          </span>
          <span className="req-author-text">
            <strong className="req-title">{t('req.group.seriesName', { name: entry.name })}</strong>
            <span className="req-meta">{t('req.group.volumes', { count: entry.hits.length })}</span>
          </span>
        </button>
        {todo.length > 0 ? (
          <button type="button" className="btn primary req-series-all" disabled={requestAll.isPending} onClick={() => requestAll.mutate({ hits: todo, key: searchKey })}>
            <Svg d={PATH.plus} />
            {t('req.series.requestVolumes', { count: todo.length })}
          </button>
        ) : (
          taken && <span className={`chip${taken === 'inLibrary' ? ' ok' : ''}`}>{t(`req.hit.${taken}`)}</span>
        )}
        {/* The live region is there before its text. */}
        <span className="req-meta req-outcome" role="status">
          {requestAll.isSuccess ? t('req.series.requested', { count: requestAll.data }) : null}
        </span>
        {requestAll.isError && (
          <span className="error small" role="alert">
            {errorText(t, requestAll.error)}
          </span>
        )}
      </div>
      {open && render(entry.hits)}
    </div>
  )
}

/** A series found by the search: a small stack of covers; its volumes are chosen in a sheet. */
export function SeriesHitCard({ hit, onChoose }: { hit: Hit; onChoose: () => void }) {
  const { t } = useTranslation()
  const meta = [
    t(`kinds.${hit.media_type}`),
    hit.author,
    hit.year || null,
    hit.volumes > 0 ? t('req.group.volumes', { count: hit.volumes }) : null,
    hit.status ? t(`metadata.edit.option.status.${hit.status}`) : null,
  ]
    .filter(Boolean)
    .join(' · ')
  return (
    <article className="req-hit">
      <span className="req-stack">
        <span className="thumb req-hit-cover">
          <Cover src={hit.cover} title={hit.title} placeholder />
        </span>
      </span>
      <div className="req-hit-body">
        <h3 className="req-title">{hit.title}</h3>
        <span className="req-meta">{meta}</span>
        {hit.sources.length > 0 && <span className="req-meta small">{hit.sources.map((s) => s.name).join(', ')}</span>}
        <span className="req-hit-act">
          {hit.series_id ? (
            <>
              <span className="chip ok">{t('req.series.exists')}</span>
              <Link to={`/series/${hit.series_id}`} className="btn">
                {t('req.series.open')}
              </Link>
            </>
          ) : (
            <button type="button" className="btn primary" onClick={onChoose}>
              <Svg d={PATH.list} />
              {t('req.series.choose')}
            </button>
          )}
        </span>
      </div>
    </article>
  )
}

export function HitCard({ hit, searchKey }: { hit: Hit; searchKey: string[] }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [showEditions, setShowEditions] = useState(false)
  const create = useMutation({
    mutationFn: () => postRequest(hit),
    onSuccess: () => {
      markRequested(qc, searchKey, hit)
      qc.invalidateQueries({ queryKey: requestsKey })
    },
  })
  const meta = [t(`kinds.${hit.media_type}`), hit.author, hit.year || null, hit.volume != null ? t('req.volume', { n: hit.volume }) : null].filter(Boolean).join(' · ')
  const editions = hit.editions ?? []
  return (
    <article className="req-hit">
      <span className="thumb req-hit-cover">
        <Cover src={hit.cover} title={hit.title} placeholder />
      </span>
      <div className="req-hit-body">
        <h3 className="req-title">{hit.title}</h3>
        <span className="req-meta">{meta}</span>
        {hit.sources.length > 0 && <span className="req-meta small">{hit.sources.map((s) => s.name).join(', ')}</span>}
        {editions.length > 1 && (
          <button type="button" className="req-link req-editions-btn" aria-expanded={showEditions} onClick={() => setShowEditions(!showEditions)}>
            {t('req.group.editions', { count: editions.length })}
          </button>
        )}
        {showEditions && (
          <ul className="req-editions" aria-label={t('req.group.editionsList')}>
            {editions.map((e) => (
              <li key={`${e.provider}:${e.provider_id}`} className="req-meta small">
                {[e.year || null, e.provider_name || e.provider, e.isbn || null].filter(Boolean).join(' · ')}
              </li>
            ))}
          </ul>
        )}
        <span className="req-hit-act">
          {hit.in_library ? (
            <span className="chip ok">{t('req.hit.inLibrary')}</span>
          ) : hit.requested || create.isSuccess ? (
            <span className="chip">{t('req.hit.requested')}</span>
          ) : (
            <button type="button" className="btn primary" disabled={create.isPending} onClick={() => create.mutate()}>
              <Svg d={PATH.plus} />
              {t('req.hit.request')}
            </button>
          )}
        </span>
        {create.isError && <span className="error small">{errorText(t, create.error)}</span>}
      </div>
    </article>
  )
}
