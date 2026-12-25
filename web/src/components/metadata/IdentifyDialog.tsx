import { useMutation, useQueries, useQueryClient } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../../api/client'
import { base, byRank, candidateDetailsQuery, identifyPrefill, entryKey, reviewKey, bustCover, type Candidate, type MetadataEntry, type SearchProviderRef, type TargetType } from '../../api/metadata'
import { errorText } from '../../lib/errors'
import { canRetry, failureSummary } from '../../lib/providerErrors'
import { Spinner } from '../busy'
import { useOnce } from '../useOnce'
import { SearchIcon } from '../icons'
import { Sheet } from '../Sheet'
import { StatusNote } from '../StatusNote'
import { CandidateRow } from './CandidateDetails'
import { CompareSheet } from './CompareSheet'

const ALL = 'all'

/**
 * Manual search at all providers at once (or at one).  A candidate can be taken as the match (the metadata is fetched in
 * the background and fills what files and your own edits left empty) or only for its cover.
 */
export function IdentifyDialog({
  type,
  id,
  title,
  seriesTitle,
  number,
  providers,
  onClose,
  onCover,
  onChosen,
  onUnlocked,
}: {
  type: TargetType
  id: number
  title: string
  /** Books: the series they belong to and their volume number; they improve the search text and the subtitle. */
  seriesTitle?: string
  number?: number | null
  providers: SearchProviderRef[]
  onClose: () => void
  /** Called after the cover of a candidate was stored. */
  onCover?: (entry: MetadataEntry) => void
  /** Called after a candidate was taken as the match. */
  onChosen?: (c: Candidate, providerName: string) => void
  /** Called when a lock was released in the compare sheet. */
  onUnlocked?: (field: string) => void
}) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  // "all" asks every provider at once; a provider ID asks that one only.
  const [provider, setProvider] = useState<string>(providers.length > 1 ? ALL : providers[0]?.id ?? '')
  const [text, setText] = useState(() => identifyPrefill(title, seriesTitle, number))
  const [submitted, setSubmitted] = useState<string | null>(null)
  const [showAll, setShowAll] = useState(false)
  // The hit whose fields are being compared.
  const [comparing, setComparing] = useState<Candidate | null>(null)
  const once = useOnce()
  const searching = useRef(false)
  const names = new Map(providers.map((p) => [p.id, p.name]))
  const active = provider === ALL ? providers : providers.filter((p) => p.id === provider)

  // One query per provider, so fast providers show their hits while slow ones (scrapers) still work.
  // The keys are the same as for a single provider, so every answer is cached for the chips.
  const results = useQueries({
    queries: active.map((p) => ({
      queryKey: ['metadata', 'search', type, id, p.id, submitted],
      queryFn: () => api<{ items: Candidate[]; language?: string }>('GET', `${base(type, id)}/metadata/search?provider=${encodeURIComponent(p.id)}&q=${encodeURIComponent(submitted!)}&lang=${encodeURIComponent((i18n.resolvedLanguage ?? i18n.language).slice(0, 2))}`),
      enabled: submitted != null,
      staleTime: 5 * 60_000,
      retry: false,
    })),
  })
  const fetching = results.some((r) => r.isFetching)
  const pending = results.some((r) => r.isPending && r.fetchStatus !== 'idle')
  const rank = new Map(providers.map((p, i) => [p.id, i]))
  // The language the server ranked for (the entry's own, else the UI language).
  const preferredLanguage = results.find((r) => r.data?.language)?.data?.language
  const merged = results.flatMap((r) => r.data?.items ?? [])
  // Most relevant first; the scorer is the same for every provider, so the ranks compare (the score plus a little for a complete record). A tie goes to the provider the person listed first.
  merged.sort((x, y) => byRank(x, y) || (rank.get(x.provider) ?? 0) - (rank.get(y.provider) ?? 0))
  // Series: only hits that list volumes are shown at first; the others (single books standing in for a series, works without a count) can be revealed.
  // If none lists volumes, all are shown with a note. The provider chip counts follow the shown hits.
  // Providers that only report the volumes in the details (Goodreads): the details of the top hits without a count are loaded; while they load, or if they fail, the hit stays visible.
  const hasVolumes = (c: Candidate) => (c.series_count ?? 0) > 0 || (c.volumes?.length ?? 0) > 0
  const inDetails = new Set(providers.filter((p) => p.series_count_in_details).map((p) => p.id))
  const lookups = type === 'series' ? merged.filter((c) => !hasVolumes(c) && inDetails.has(c.provider)).slice(0, 5) : []
  const lookedUp = useQueries({ queries: lookups.map((c) => candidateDetailsQuery(type, id, c)) })
  // 'loading' and 'unknown' hits are shown; a looked-up hit whose details list volumes counts as having them.
  const detailState = new Map<Candidate, 'has' | 'loading' | 'unknown' | 'none'>()
  lookups.forEach((c, i) => {
    const q = lookedUp[i]
    detailState.set(c, q.isError ? 'unknown' : q.data ? (hasVolumes(q.data) ? 'has' : 'none') : 'loading')
  })
  const visible = (c: Candidate) => hasVolumes(c) || (detailState.get(c) ?? 'none') !== 'none'
  const withVolumes = type === 'series' ? merged.filter(visible) : merged
  const hidden = merged.length - withVolumes.length
  const noneHasVolumes = type === 'series' && merged.length > 0 && withVolumes.length === 0
  const filtering = type === 'series' && !noneHasVolumes && !showAll
  const shown = filtering ? withVolumes : merged
  const items = submitted == null ? undefined : shown
  const errors = results.flatMap((r, i) => (r.error ? [{ p: active[i], error: r.error }] : []))

  const done = () => {
    void qc.invalidateQueries({ queryKey: reviewKey(0).slice(0, 2) })
    void qc.invalidateQueries({ queryKey: entryKey(type, id) })
    // The metadata arrives with the background job.
    // Fetching a series with many volumes (and their covers) can take a while.
    for (const ms of [2500, 7000, 15000, 40000]) setTimeout(() => {
      void qc.invalidateQueries({ queryKey: entryKey(type, id) })
      void qc.invalidateQueries({ queryKey: ['series'] })
      void qc.invalidateQueries({ queryKey: ['book'] })
    }, ms)
  }
  const cover = useMutation({
    mutationFn: (c: Candidate) => api<MetadataEntry>('PUT', `${base(type, id)}/cover`, { provider: c.provider, url: c.cover_url, sig: c.cover_sig }),
    onSuccess: (entry) => {
      bustCover(entry.cover_url)
      qc.setQueryData(entryKey(type, id), entry)
      void qc.invalidateQueries({ queryKey: ['series'] })
      onCover?.(entry)
      onClose()
    },
  })

  // The guard is released when the searches have finished (or were answered from the cache).
  useEffect(() => {
    if (!fetching) searching.current = false
  }, [fetching, submitted])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const q = text.trim()
    if (searching.current || fetching || active.length === 0 || !q) return
    searching.current = true
    if (submitted === q) void Promise.all(results.map((r) => r.refetch())).finally(() => { searching.current = false })
    else setSubmitted(q)
  }
  const picking = cover.isPending
  const pick = (fn: () => Promise<unknown>) => { if (!picking) once(() => fn().catch(() => undefined)) }
  // Every asked provider failed: there is no answer, so "nothing found" would be wrong.
  const allFailed = errors.length > 0 && errors.length === active.length
  const failures = errors.map((e) => ({ name: e.p.name, code: e.error instanceof ApiError ? e.error.code : undefined }))
  const retryable = results.filter((r) => r.error instanceof ApiError && canRetry(r.error.code))
  // With one provider its own message says more than the summary (the wait, what to do).
  const failureText = errors.length === 0 ? '' : active.length === 1
    ? (errors[0].error instanceof ApiError && errors[0].error.status === 400 ? errors[0].error.message : errorText(t, errors[0].error))
    : failureSummary(t, i18n.language, failures)

  return (
    <Sheet open title={t('metadata.identify.title')} subtitle={seriesTitle && !title.toLowerCase().includes(seriesTitle.toLowerCase()) ? `${seriesTitle} · ${title}` : title} onClose={onClose} stacked className="identify">
      {providers.length === 0 ? (
        <p className="muted">{t('metadata.identify.noProvider')}</p>
      ) : (
        <>
          <p className="muted small">{t('metadata.identify.intro')}</p>
          <form className="identify-form" onSubmit={submit}>
            <div className="identify-providers" role="group" aria-label={t('metadata.identify.provider')}>
              {providers.length > 1 && (
                <button type="button" className="chip" aria-pressed={provider === ALL} onClick={() => setProvider(ALL)}>
                  {t('metadata.identify.all')}
                </button>
              )}
              {providers.map((p) => {
                const r = results[active.findIndex((a) => a.id === p.id)]
                const count = r?.data ? (type === 'series' && !noneHasVolumes && !showAll ? r.data.items.filter(visible).length : r.data.items.length) : 0
                const state = submitted == null || !r ? '' : r.isFetching ? 'loading' : r.error ? 'error' : r.data ? 'done' : ''
                return (
                  <button key={p.id} type="button" className={state === 'error' ? 'chip prov-err' : 'chip'} aria-pressed={provider === p.id} onClick={() => setProvider(p.id)}
                    title={state === 'error' ? errorText(t, r.error) : undefined}>
                    {p.name}
                    {state === 'loading' && <Spinner />}
                    {state === 'done' && <span className="prov-count" aria-label={t('metadata.identify.hits', { count })}>{count}</span>}
                    {state === 'error' && <span className="prov-count" aria-label={t('metadata.identify.failed')}>!</span>}
                  </button>
                )
              })}
            </div>
            <div className="identify-search">
              <input value={text} onChange={(e) => setText(e.target.value)} aria-label={t('metadata.identify.query')} placeholder={t('metadata.identify.placeholder')} enterKeyHint="search" />
              <button type="submit" className="btn primary" disabled={!text.trim() || fetching}>
                {fetching ? <Spinner /> : <SearchIcon />}
                <span>{fetching ? t('metadata.identify.searchingShort') : t('metadata.identify.search')}</span>
              </button>
            </div>
            {providers.find((p) => p.id === provider)?.series_via_books && <p className="muted small">{t('metadata.identify.viaBooks')}</p>}
            {providers.find((p) => p.id === provider)?.scraper && <p className="muted small">{t('metadata.identify.scraper')}</p>}
          </form>
        </>
      )}
      <p role="status" className="small">
        {fetching && <span className="muted">{pending && merged.length === 0 ? t('metadata.identify.searching') : t('metadata.identify.searchingMore')}</span>}
        {items && items.length === 0 && !fetching && !allFailed && <span className="muted">{t('metadata.identify.none')}</span>}
      </p>
      {!fetching && failureText && (
        <StatusNote kind={allFailed ? 'error' : 'busy'}>
          {failureText}
          {retryable.length > 0 && (
            <button type="button" className="btn small" onClick={() => void Promise.all(retryable.map((r) => r.refetch()))}>{t('loadError.retry')}</button>
          )}
        </StatusNote>
      )}
      {cover.error && <StatusNote kind="error">{cover.error instanceof ApiError && cover.error.status === 400 ? cover.error.message : errorText(t, cover.error)}</StatusNote>}
      {items && items.length > 0 && (
        <ul className="candidates">
          {items.map((c, i) => (
            <motion.li key={`${c.provider}-${c.external_id}`} initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.2, delay: Math.min(i, 8) * 0.03 }}>
              <CandidateRow
                c={c}
                kind={type}
                targetId={id}
                provider={names.get(c.provider)}
                preferredLanguage={preferredLanguage}
                stacked
                prefetch={type === 'series' && (i < 3 || detailState.has(c)) && !providers.find((p) => p.id === c.provider)?.scraper}
                actions={
                  <button type="button" className="btn primary small" disabled={picking} onClick={() => setComparing(c)}>
                    {t('metadata.identify.use')}
                  </button>
                }
                sheetActions={(close) => (
                  <>
                    {c.cover_url && (
                      <button type="button" className="btn" disabled={picking} onClick={() => { close(); pick(() => cover.mutateAsync(c)) }}>
                        {cover.isPending && <Spinner />}
                        {t('metadata.identify.useCover')}
                      </button>
                    )}
                    <button type="button" className="btn primary" disabled={picking} onClick={() => { close(); setComparing(c) }}>
                      {t('metadata.identify.use')}
                    </button>
                  </>
                )}
              />
              {detailState.get(c) === 'loading' && <p className="muted small identify-vol-note"><Spinner /> {t('metadata.identify.volumesLoading')}</p>}
              {detailState.get(c) === 'unknown' && <p className="muted small identify-vol-note">{t('metadata.identify.volumesUnknown')}</p>}
            </motion.li>
          ))}
        </ul>
      )}
      {comparing && (
        <CompareSheet
          type={type}
          id={id}
          title={title}
          candidate={comparing}
          provider={names.get(comparing.provider) ?? comparing.provider}
          onClose={() => setComparing(null)}
          onUnlocked={onUnlocked}
          onApplied={() => {
            done()
            onChosen?.(comparing, names.get(comparing.provider) ?? comparing.provider)
            onClose()
          }}
        />
      )}
      {noneHasVolumes && !fetching && <p className="muted small">{t('metadata.identify.noVolumes')}</p>}
      {type === 'series' && !fetching && !noneHasVolumes && hidden > 0 && (
        <button type="button" className="btn small identify-more" aria-expanded={showAll} onClick={() => setShowAll(!showAll)}>
          {showAll ? t('metadata.identify.hideNoVolumes') : t('metadata.identify.showNoVolumes', { count: hidden })}
        </button>
      )}
    </Sheet>
  )
}
