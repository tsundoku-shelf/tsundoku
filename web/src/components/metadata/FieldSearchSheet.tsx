import { useMutation, useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../../api/client'
import { applyProposal, base, identifyPrefill, type FieldGroup, type FieldSearchResult, type MetadataEntry, type SearchProviderRef, type TargetType } from '../../api/metadata'
import { errorText } from '../../lib/errors'
import { failureSummary } from '../../lib/providerErrors'
import { Spinner } from '../busy'
import { SearchIcon } from '../icons'
import { Select } from '../Select'
import { Sheet } from '../Sheet'
import { StatusNote } from '../StatusNote'
import { isEmptyValue } from './compareLogic'
import { Origin } from './FieldRow'
import { ClampText, FieldValue } from './FieldValue'
import { defs } from './form'
import './compare.css'

const ALL = ''
const SEGMENTS = 5

/**
 * Asks all providers (or one) for a single field and lists the distinct values found, grouped by agreement.
 * Taking a value writes only this field (it is stored right away); onTaken gets the entry the server answers with.
 */
export function FieldSearchSheet({
  type,
  id,
  field,
  title,
  seriesTitle,
  number,
  entry,
  providers,
  onClose,
  onTaken,
}: {
  type: TargetType
  id: number
  field: string
  /** Title of the entry (the search text starts from it). */
  title: string
  seriesTitle?: string
  number?: number | null
  /** The entry as stored; the current value card is taken from it. */
  entry: MetadataEntry
  providers: SearchProviderRef[]
  onClose: () => void
  onTaken: (entry: MetadataEntry, field: string, providerName: string) => void
}) {
  const { t, i18n } = useTranslation()
  const label = t(`metadata.edit.field.${field}`)
  const [text, setText] = useState(() => identifyPrefill(title, seriesTitle, number))
  const [provider, setProvider] = useState(ALL)
  const [submitted, setSubmitted] = useState<{ q: string; provider: string }>(() => ({ q: text.trim(), provider: ALL }))
  const search = useQuery({
    queryKey: ['metadata', 'field-search', type, id, field, submitted.q, submitted.provider],
    queryFn: () => api<FieldSearchResult>('GET', `${base(type, id)}/metadata/field-search?field=${encodeURIComponent(field)}&q=${encodeURIComponent(submitted.q)}${submitted.provider ? `&provider=${encodeURIComponent(submitted.provider)}` : ''}`),
    enabled: submitted.q !== '',
    staleTime: 5 * 60_000,
    retry: false,
  })
  const take = useMutation({
    mutationFn: (g: FieldGroup) => {
      const best = g.sources.reduce((a, b) => (b.score > a.score ? b : a))
      return applyProposal(type, id, { provider: best.provider, external_id: best.external_id, take: [{ field }], match: false }).then((e) => ({ e, name: best.provider_name }))
    },
    onSuccess: ({ e, name }) => {
      onTaken(e, field, name)
      onClose()
    },
  })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const q = text.trim()
    if (!q || search.isFetching) return
    if (q === submitted.q && provider === submitted.provider) void search.refetch()
    else setSubmitted({ q, provider })
  }
  const data = search.data
  const current = entry.values[field]
  const origin = data?.current?.origin ?? entry.origins[field]
  const failed = data?.failed ?? []
  const allFailed = !!data && data.asked > 0 && failed.length === data.asked
  const failedText = failureSummary(t, i18n.language, failed.map((f) => ({ name: f.provider_name, code: f.code })))
  const kindLabel = (k?: string) => (k === 'plot' ? t('metadata.fieldSearch.plot') : k === 'blurb' ? t('metadata.fieldSearch.blurb') : '')
  const kind = defs(type).find((d) => d.name === field)?.kind
  const area = kind === 'area'
  const short = kind !== 'area' && kind !== 'list' && kind !== 'authors'
  const options = [{ value: ALL, label: t('metadata.identify.all') }, ...providers.map((p) => ({ value: p.id, label: p.name }))]

  return (
    <Sheet open title={t('metadata.fieldSearch.title', { field: label })} subtitle={t('metadata.fieldSearch.subtitle', { title, kind: t(type === 'series' ? 'metadata.fieldSearch.series' : 'metadata.fieldSearch.book') })} onClose={onClose} stacked className="fs">
      <form className="fs-search" onSubmit={submit}>
        <input value={text} onChange={(e) => setText(e.target.value)} aria-label={t('metadata.identify.query')} placeholder={t('metadata.identify.placeholder')} enterKeyHint="search" />
        {providers.length > 1 && <Select size="form" className="fs-provider" value={provider} onChange={setProvider} aria-label={t('metadata.identify.provider')} options={options} />}
        <button type="submit" className="btn primary" disabled={!text.trim() || search.isFetching} aria-label={t('metadata.identify.search')}>
          {search.isFetching ? <Spinner /> : <SearchIcon />}
          <span>{search.isFetching ? t('metadata.identify.searchingShort') : t('metadata.identify.search')}</span>
        </button>
      </form>
      <p className="fs-sub">{t('metadata.fieldSearch.hint', { field: label })}</p>
      <div className="fs-sec">
        <div className="vcard cur">
          <div className={short ? 'v big' : 'v'}>{area && typeof current === 'string' && current ? <ClampText text={current} lines={3} /> : <FieldValue type={type} field={field} value={current} clamp={false} />}</div>
          <div className="src">
            <span className="tag">{t('metadata.compare.current')}</span>
            {origin && !isEmptyValue(current) && <> · <Origin origin={origin} providers={providers} field={field} /></>}
          </div>
        </div>
        <p role="status" className="small">
          {search.isFetching && <span className="muted"><Spinner /> {t('metadata.fieldSearch.searching')}</span>}
        </p>
        {!search.isFetching && search.error && <StatusNote kind="error">{errorText(t, search.error)}</StatusNote>}
        {take.error && <StatusNote kind="error">{errorText(t, take.error)}</StatusNote>}
        {data && !search.isFetching && (
          <>
            {allFailed ? (
              <StatusNote kind="error">{failedText}</StatusNote>
            ) : data.groups.length === 0 ? (
              <p className="muted">{t('metadata.fieldSearch.none')}</p>
            ) : (
              <h3 className="fs-h">
                {t('metadata.fieldSearch.found', { count: data.groups.length })} <span className="muted">{t('metadata.fieldSearch.fromProviders', { count: data.asked })}</span>
              </h3>
            )}
            {data.groups.map((g, i) => {
              const names = [...new Map(g.sources.map((s) => [s.provider, s.provider_name])).values()]
              const best = Math.max(...g.sources.map((s) => s.score), g.best_score)
              const pending = take.isPending && take.variables === g
              return (
                <div key={i} className={i === 0 ? 'vcard best' : 'vcard'}>
                  <div className={short ? 'v big' : 'v'}>
                    {typeof g.value === 'string' && area ? <ClampText text={g.value} lines={3} /> : <FieldValue type={type} field={field} value={g.value} clamp={false} />}
                  </div>
                  <div className="src">
                    {g.providers > 1 && (
                      <>
                        <span className="agree" aria-hidden="true">{Array.from({ length: SEGMENTS }, (_, k) => <i key={k} className={k < Math.min(g.providers, SEGMENTS) ? 'on' : undefined} />)}</span>
                        <span className="kind">{t('metadata.fieldSearch.agree', { count: g.providers })}</span>
                      </>
                    )}
                    {kindLabel(g.summary_kind) && <span className={`tag ${g.summary_kind}`}>{kindLabel(g.summary_kind)}</span>}
                    {names.map((n) => <span key={n} className="chip">{n}</span>)}
                    <span>{t('metadata.fieldSearch.hit', { percent: Math.round(best * 100) })}</span>
                  </div>
                  <div className="act">
                    <button type="button" className={i === 0 && !g.same_as_current ? 'btn primary' : 'btn'} disabled={g.same_as_current || take.isPending} onClick={() => take.mutate(g)}>
                      {pending && <Spinner />}
                      {g.same_as_current ? t('metadata.fieldSearch.already') : t('metadata.fieldSearch.take')}
                    </button>
                  </div>
                </div>
              )
            })}
            {failed.length > 0 && !allFailed && <StatusNote kind="busy">{failedText}</StatusNote>}
          </>
        )}
      </div>
    </Sheet>
  )
}
