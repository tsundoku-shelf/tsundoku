import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../../api'
import { base, entryKey, reviewKey, bustCover, type Candidate, type MetadataEntry, type SearchProviderRef, type TargetType } from '../../metadata'
import { errorText } from '../../pages/errors'
import { Spinner } from '../busy'
import { useOnce } from '../useOnce'
import { SearchIcon } from '../icons'
import { Sheet } from '../Sheet'
import { CandidateRow } from './CandidateDetails'
import { segStyle } from '../seg'

/**
 * Manual search at one provider. A candidate can be taken as the match (the metadata is fetched in
 * the background and fills what files and your own edits left empty) or only for its cover.
 */
export function IdentifyDialog({
  type,
  id,
  title,
  providers,
  onClose,
  onCover,
  onChosen,
}: {
  type: TargetType
  id: number
  title: string
  providers: SearchProviderRef[]
  onClose: () => void
  /** Called after the cover of a candidate was stored. */
  onCover?: (entry: MetadataEntry) => void
  /** Called after a candidate was taken as the match. */
  onChosen?: (c: Candidate, providerName: string) => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [provider, setProvider] = useState(providers[0]?.id ?? '')
  const [text, setText] = useState(title)
  const [submitted, setSubmitted] = useState<{ provider: string; q: string } | null>(null)
  const once = useOnce()
  const searching = useRef(false)
  const names = new Map(providers.map((p) => [p.id, p.name]))

  const search = useQuery({
    queryKey: ['metadata', 'search', type, id, submitted?.provider, submitted?.q],
    queryFn: () => api<{ items: Candidate[] }>('GET', `${base(type, id)}/metadata/search?provider=${encodeURIComponent(submitted!.provider)}&q=${encodeURIComponent(submitted!.q)}`),
    enabled: !!submitted,
    staleTime: 60_000,
    retry: false,
  })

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
  const choose = useMutation({
    mutationFn: (c: Candidate) => api('POST', `${base(type, id)}/metadata/match`, { provider: c.provider, action: 'set', external_id: c.external_id }),
    onSuccess: (_m, c) => {
      done()
      onChosen?.(c, names.get(c.provider) ?? c.provider)
      onClose()
    },
  })
  const cover = useMutation({
    mutationFn: (c: Candidate) => api<MetadataEntry>('PUT', `${base(type, id)}/cover`, { provider: c.provider, url: c.cover_url }),
    onSuccess: (entry) => {
      bustCover(entry.cover_url)
      qc.setQueryData(entryKey(type, id), entry)
      void qc.invalidateQueries({ queryKey: ['series'] })
      onCover?.(entry)
      onClose()
    },
  })

  // The guard is released when the search has finished (or was answered from the cache).
  useEffect(() => {
    if (!search.isFetching) searching.current = false
  }, [search.isFetching, submitted])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const q = text.trim()
    if (searching.current || search.isFetching || !provider || !q) return
    searching.current = true
    if (submitted?.provider === provider && submitted.q === q) void search.refetch().finally(() => { searching.current = false })
    else setSubmitted({ provider, q })
  }
  const picking = choose.isPending || cover.isPending
  const pick = (fn: () => Promise<unknown>) => { if (!picking) once(() => fn().catch(() => undefined)) }
  const items = search.isFetching ? undefined : search.data?.items
  const failure = choose.error ?? cover.error ?? search.error

  return (
    <Sheet open title={t('metadata.identify.title')} subtitle={title} onClose={onClose} stacked className="identify">
      {providers.length === 0 ? (
        <p className="muted">{t('metadata.identify.noProvider')}</p>
      ) : (
        <>
          <p className="muted small">{t('metadata.identify.intro')}</p>
          <form className="identify-form" onSubmit={submit}>
            {providers.length > 3 ? (
              // Many providers: a row of chips that scrolls sideways instead of overflowing the sheet.
              <div className="identify-providers" role="group" aria-label={t('metadata.identify.provider')}>
                {providers.map((p) => (
                  <button key={p.id} type="button" className="chip" aria-pressed={provider === p.id} onClick={() => setProvider(p.id)}>
                    {p.name}
                  </button>
                ))}
              </div>
            ) : (
              <div className="seg" style={segStyle(providers.length, providers.findIndex((p) => p.id === provider))} role="group" aria-label={t('metadata.identify.provider')}>
                {providers.map((p) => (
                  <button key={p.id} type="button" aria-pressed={provider === p.id} onClick={() => setProvider(p.id)}>
                    {p.name}
                  </button>
                ))}
              </div>
            )}
            <div className="identify-search">
              <input value={text} onChange={(e) => setText(e.target.value)} aria-label={t('metadata.identify.query')} placeholder={t('metadata.identify.placeholder')} enterKeyHint="search" />
              <button type="submit" className="btn primary" disabled={!text.trim() || search.isFetching}>
                {search.isFetching ? <Spinner /> : <SearchIcon />}
                <span>{search.isFetching ? t('metadata.identify.searchingShort') : t('metadata.identify.search')}</span>
              </button>
            </div>
            {providers.find((p) => p.id === provider)?.series_via_books && <p className="muted small">{t('metadata.identify.viaBooks')}</p>}
            {providers.find((p) => p.id === provider)?.scraper && <p className="muted small">{t('metadata.identify.scraper')}</p>}
          </form>
        </>
      )}
      <p role="status" className="small">
        {search.isFetching && <span className="muted">{t('metadata.identify.searching')}</span>}
        {items && items.length === 0 && !search.isFetching && <span className="muted">{t('metadata.identify.none')}</span>}
        {failure && <span className="error">{failure instanceof ApiError && failure.status === 400 ? failure.message : errorText(t, failure)}</span>}
      </p>
      {items && items.length > 0 && (
        <ul className="candidates">
          {items.map((c, i) => (
            <motion.li key={`${c.provider}-${c.external_id}`} initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.2, delay: Math.min(i, 8) * 0.03 }}>
              <CandidateRow
                c={c}
                kind={type}
                targetId={id}
                provider={names.get(c.provider)}
                stacked
                prefetch={type === 'series' && i < 3 && !providers.find((p) => p.id === c.provider)?.scraper}
                actions={
                  <button type="button" className="btn primary small" disabled={picking} onClick={() => pick(() => choose.mutateAsync(c))}>
                    {choose.isPending && choose.variables === c && <Spinner />}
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
                    <button type="button" className="btn primary" disabled={picking} onClick={() => { close(); pick(() => choose.mutateAsync(c)) }}>
                      {choose.isPending && choose.variables === c && <Spinner />}
                      {t('metadata.identify.use')}
                    </button>
                  </>
                )}
              />
            </motion.li>
          ))}
        </ul>
      )}
    </Sheet>
  )
}
