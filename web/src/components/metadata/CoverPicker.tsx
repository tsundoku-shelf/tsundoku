import { useMutation, useQueries, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../../api/client'
import { base, bustCover, entryKey, type Candidate, type MetadataEntry, type SearchProviderRef, type TargetType } from '../../api/metadata'
import { errorText } from '../../lib/errors'
import { failureSummary } from '../../lib/providerErrors'
import { Spinner } from '../busy'
import { useOnce } from '../useOnce'
import { Sheet } from '../Sheet'
import { StatusNote } from '../StatusNote'

/** Covers per provider; the search lists the best hits first. */
const PER_PROVIDER = 6
/** Hits below this score are other books. */
const MIN_SCORE = 0.45

type Tile = { key: string; c: Candidate; provider: string }

/**
 * Cover search like "Download cover" in Calibre: every provider is asked at once (by ISBN where the
 * entry has one, else by title and author: the query of the matcher), the covers appear as the
 * answers arrive, largest first once their size is known. A click stores the cover.
 */
export function CoverPicker({ type, id, title, providers, onClose, onPicked }: {
  type: TargetType
  id: number
  title: string
  providers: SearchProviderRef[]
  onClose: () => void
  onPicked?: (entry: MetadataEntry) => void
}) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const once = useOnce()
  const [sizes, setSizes] = useState<Record<string, [number, number]>>({})
  const [broken, setBroken] = useState<Record<string, true>>({})
  const names = new Map(providers.map((p) => [p.id, p.name]))
  const rank = new Map(providers.map((p, i) => [p.id, i]))

  const results = useQueries({
    queries: providers.map((p) => ({
      queryKey: ['metadata', 'search', type, id, p.id, ''],
      queryFn: () => api<{ items: Candidate[] }>('GET', `${base(type, id)}/metadata/search?provider=${encodeURIComponent(p.id)}&q=`),
      staleTime: 5 * 60_000,
      retry: false,
    })),
  })
  const loading = results.filter((r) => r.isFetching).length

  // One tile per image address; the first provider (in the order of the list) keeps it.
  const tiles: Tile[] = []
  const seen = new Set<string>()
  results.forEach((r, i) => {
    const hits = (r.data?.items ?? []).filter((c) => c.cover_proxy && c.cover_url && c.score >= MIN_SCORE).slice(0, PER_PROVIDER)
    for (const c of hits) {
      if (seen.has(c.cover_url!)) continue
      seen.add(c.cover_url!)
      tiles.push({ key: `${providers[i].id}|${c.cover_url}`, c, provider: providers[i].id })
    }
  })
  const area = (k: string) => (sizes[k] ? sizes[k][0] * sizes[k][1] : -1)
  const shown = tiles.filter((x) => !broken[x.key])
  // Known sizes first, largest first; covers still loading keep the order of providers and score.
  shown.sort((a, b) => area(b.key) - area(a.key) || (rank.get(a.provider) ?? 0) - (rank.get(b.provider) ?? 0) || b.c.score - a.c.score)

  const pick = useMutation({
    mutationFn: (c: Candidate) => api<MetadataEntry>('PUT', `${base(type, id)}/cover`, { provider: c.provider, url: c.cover_url, sig: c.cover_sig }),
    onSuccess: (entry) => {
      bustCover(entry.cover_url)
      qc.setQueryData(entryKey(type, id), entry)
      void qc.invalidateQueries({ queryKey: ['series'] })
      void qc.invalidateQueries({ queryKey: ['book'] })
      onPicked?.(entry)
      onClose()
    },
  })
  const choose = (c: Candidate) => { if (!pick.isPending) once(() => pick.mutateAsync(c).catch(() => undefined)) }
  const failed = results.flatMap((r, i) => (r.error ? [{ name: providers[i].name, code: r.error instanceof ApiError ? r.error.code : undefined }] : []))
  const allFailed = failed.length > 0 && failed.length === results.length

  return (
    <Sheet open title={t('metadata.covers.title')} subtitle={title} onClose={onClose} stacked className="cover-picker">
      <p className="muted small">{t('metadata.covers.intro')}</p>
      <p role="status" className="small">
        {loading > 0 && <span className="muted"><Spinner /> {t('metadata.covers.searching', { count: loading })}</span>}
        {loading === 0 && shown.length === 0 && !allFailed && <span className="muted">{t('metadata.covers.none')}</span>}
      </p>
      {loading === 0 && failed.length > 0 && <StatusNote kind={allFailed ? 'error' : 'busy'}>{failureSummary(t, i18n.language, failed)}</StatusNote>}
      {pick.error && <StatusNote kind="error">{pick.error instanceof ApiError && pick.error.status === 400 ? pick.error.message : errorText(t, pick.error)}</StatusNote>}
      <ul className="cover-grid">
        {shown.map((x) => {
          const sz = sizes[x.key]
          const label = `${names.get(x.provider) ?? x.provider}${sz ? `, ${sz[0]}×${sz[1]}` : ''}`
          return (
            <li key={x.key}>
              <button type="button" className="cover-tile" disabled={pick.isPending} onClick={() => choose(x.c)} aria-label={t('metadata.covers.use', { label })}>
                <span className="cover-tile-img">
                  <img src={x.c.cover_proxy} alt="" loading="lazy" decoding="async"
                    onLoad={(e) => { const im = e.currentTarget; if (im.naturalWidth > 1) setSizes((s) => ({ ...s, [x.key]: [im.naturalWidth, im.naturalHeight] })); else setBroken((b) => ({ ...b, [x.key]: true })) }}
                    onError={() => setBroken((b) => ({ ...b, [x.key]: true }))} />
                  {pick.isPending && pick.variables === x.c && <span className="cover-tile-busy"><Spinner /></span>}
                </span>
                <span className="cover-tile-src">{names.get(x.provider) ?? x.provider}</span>
                <span className="cover-tile-size">{sz ? `${sz[0]}×${sz[1]}` : '…'}</span>
              </button>
            </li>
          )
        })}
      </ul>
    </Sheet>
  )
}
