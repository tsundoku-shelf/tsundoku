import { useMutation, useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ApiError, api } from '../../api/client'
import { errorText } from '../../lib/errors'
import { relativeTimeByUnit } from '../../lib/relativeTime'
import { formatSize, type Release, type ReleaseList, type RequestItem } from '../../api/requests'
import { Notice, type NoticeIcon } from '../Notice'
import { Searching } from '../Searching'
import { Sheet } from '../Sheet'
import { Chevron, Svg } from './icons'
import { PATH } from './paths'
import { requestErrorText } from './requestText'
import { RetryButton } from './RetryButton'

const REASONS: [string, string][] = [
  ['words inside the title', 'inside'],
  ['the title is incomplete', 'incomplete'],
  ['the title continues', 'continues'],
  ['no volume number', 'noVolume'],
  ['too large for an ebook', 'bigEbook'],
  ['score too low', 'low'],
  ['the title does not match', 'title'],
  ['the author does not match', 'author'],
  ['audiobook', 'audiobook'],
  ['no seeders', 'seeders'],
  ['too small', 'small'],
  ['too large', 'large'],
  ['another volume', 'volume'],
  ['collected edition', 'collection'],
  ['format', 'format'],
  ['unknown protocol', 'protocol'],
]

const reasonText = (t: TFunction, why: string) => t(`req.releases.reason.${REASONS.find(([p]) => why.startsWith(p))?.[1] ?? 'other'}`)

/** The releases the indexers have for a request, best first; the librarian or admin picks one. */
export function ReleaseSheet({ item, admin, onClose, onDone }: { item: RequestItem; admin: boolean; onClose: () => void; onDone: () => void }) {
  const { t, i18n } = useTranslation()
  // custom is the query the librarian searched for; null is the automatic search.
  const [custom, setCustom] = useState<string | null>(null)
  const [text, setText] = useState<string | null>(null)
  const q = useQuery({
    queryKey: ['requests', 'releases', item.id, custom],
    queryFn: () => api<ReleaseList>('GET', `/requests/${item.id}/releases${custom ? `?q=${encodeURIComponent(custom)}` : ''}`),
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const [filters, setFilters] = useState<{ kind: 'format' | 'lang' | 'protocol'; value: string }[]>([])
  const grab = useMutation({
    mutationFn: (guid: string) => api('POST', `/requests/${item.id}/grab`, { guid }),
    onSuccess: () => {
      onDone()
      onClose()
    },
  })
  // The automatic query comes without asking the indexers, so the field is filled while they search.
  const auto = useQuery({
    queryKey: ['requests', 'releases', item.id, 'query'],
    queryFn: () => api<{ query: string }>('GET', `/requests/${item.id}/releases/query`),
    staleTime: 60_000,
    retry: false,
  })
  const all = q.data?.items ?? []
  const field = text ?? custom ?? auto.data?.query ?? q.data?.query ?? ''
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const v = field.trim()
    if (v && v !== custom) setCustom(v)
  }
  const reset = () => {
    setCustom(null)
    setText(null)
  }
  const pool = all
  const options = (kind: 'format' | 'lang' | 'protocol') => [...new Set(pool.map((r) => (kind === 'format' ? r.format : kind === 'lang' ? r.language : r.protocol)).filter(Boolean))]
  const active = (kind: string, value: string) => filters.some((f) => f.kind === kind && f.value === value)
  const toggle = (kind: 'format' | 'lang' | 'protocol', value: string) => setFilters(active(kind, value) ? filters.filter((f) => !(f.kind === kind && f.value === value)) : [...filters, { kind, value }])
  const pass = (r: Release) =>
    (['format', 'lang', 'protocol'] as const).every((kind) => {
      const picked = filters.filter((f) => f.kind === kind).map((f) => f.value)
      return picked.length === 0 || picked.includes(kind === 'format' ? r.format : kind === 'lang' ? r.language : r.protocol)
    })
  const shown = pool.filter(pass)
  const good = shown.filter((r) => !r.rejected)
  const bad = shown.filter((r) => r.rejected)
  const langName = (code: string) => t(`req.releases.lang.${code}`, { defaultValue: code.toUpperCase() })
  // A filter group only helps when it can tell releases apart.
  const multi = (kind: 'format' | 'lang' | 'protocol') => (options(kind).length > 1 ? options(kind) : [])
  const chips = [
    ...multi('format').map((v) => ({ kind: 'format' as const, value: v, label: v.toUpperCase() })),
    ...multi('lang').map((v) => ({ kind: 'lang' as const, value: v, label: langName(v) })),
    ...multi('protocol').map((v) => ({ kind: 'protocol' as const, value: v, label: t(`req.releases.${v}`) })),
  ]
  return (
    <Sheet open title={t('req.releases.title')} subtitle={q.data ? `${item.title} · ${t('req.releases.subtitle', { count: all.length })}` : item.title} onClose={onClose} className="req-release-sheet">
      <form className="sheet-sec req-rel-search" role="search" onSubmit={submit}>
        <label className="req-field">
          <Svg d={PATH.search} size={18} />
          <input type="search" value={field} placeholder={t('req.releases.queryPlaceholder')} aria-label={t('req.releases.query')} maxLength={200} onChange={(e) => setText(e.target.value)} enterKeyHint="search" autoComplete="off" />
        </label>
        <button type="submit" className="btn primary" disabled={field.trim() === ''}>
          <Svg d={PATH.search} />
          {t('req.releases.searchBtn')}
        </button>
        {custom !== null && (
          <button type="button" className="req-rel-reset" onClick={reset}>
            {t('req.releases.reset')}
          </button>
        )}
      </form>
      {chips.length > 0 && (
      <section className="sheet-sec req-rel-filters" aria-label={t('req.releases.filters')}>
        <div className="chips">
          {chips.map((c) => (
            <button key={`${c.kind}:${c.value}`} type="button" className="chip" aria-pressed={active(c.kind, c.value)} onClick={() => toggle(c.kind, c.value)}>
              {c.label}
            </button>
          ))}
        </div>
      </section>
      )}
      {q.isFetching && (
        <section className="sheet-sec">
          <Searching label={t('req.releases.searching')} shape="release" rows={5} />
        </section>
      )}
      {q.isError && !q.isFetching && <ReleaseError error={q.error} admin={admin} onRetry={() => q.refetch()} />}
      {grab.isError && !q.isFetching && (
        <div className="sheet-sec">
          <Notice inline alert icon="warn" title={t('req.releases.grabFailed')} detail={grab.error instanceof ApiError && grab.error.message && grab.error.message !== requestErrorText(t, grab.error) ? grab.error.message : undefined}>
            {requestErrorText(t, grab.error)}
          </Notice>
        </div>
      )}
      {q.data && !q.isFetching && all.length === 0 && (
        <Notice icon="search" title={t('req.releases.noneTitle')}>
          {t('req.releases.none')}
        </Notice>
      )}
      {q.data && !q.isFetching && all.length > 0 && all.every((r) => r.rejected) && (
        <div className="sheet-sec">
          <Notice inline icon="search" title={t('req.releases.noFitTitle')}>
            {item.volume != null ? t('req.releases.noFitVolume', { volume: new Intl.NumberFormat(i18n.language).format(item.volume) }) : t('req.releases.noFit')}
            {(item.status === 'approved' || item.status === 'searching') && ` ${t('req.releases.keepsSearching')}`}
          </Notice>
        </div>
      )}
      {q.data && !q.isFetching && all.length > 0 && shown.length === 0 && <p className="muted sheet-sec">{t('req.releases.hidden')}</p>}
      {q.data && !q.isFetching && (
        <>
          <ul className="req-rels">
            {good.map((r) => (
              <li key={r.guid || r.title + r.indexer}>
                <ReleaseRow release={r} lang={i18n.language} busy={grab.isPending} onGrab={() => grab.mutate(r.guid)} />
              </li>
            ))}
          </ul>
          {bad.length > 0 && (
            <details className="req-rel-rejected">
              <summary>
                <Chevron />
                {t('req.releases.rejected', { count: bad.length })}
              </summary>
              <ul className="req-rels">
                {bad.map((r) => (
                  <li key={r.guid || r.title + r.indexer}>
                    <ReleaseRow release={r} lang={i18n.language} busy={grab.isPending} onGrab={() => grab.mutate(r.guid)} />
                  </li>
                ))}
              </ul>
            </details>
          )}
        </>
      )}
      {q.data && all.length > 0 && <p className="muted small sheet-sec req-rel-foot">{t('req.releases.footer')}</p>}
    </Sheet>
  )
}

/** The release search failed: a notice that says what is missing and, where it helps, how to fix it. */
function ReleaseError({ error, admin, onRetry }: { error: unknown; admin: boolean; onRetry: () => void }) {
  const { t } = useTranslation()
  const code = error instanceof ApiError ? error.code : undefined
  const settings = admin && (
    <Link to="/admin/downloads" className="btn primary">
      {t('req.notice.settings')}
    </Link>
  )
  if (code === 'not_configured') {
    return (
      <Notice icon="plug" title={t('req.notice.noProwlarrTitle')} actions={settings}>
        {admin ? t('req.notice.noProwlarr') : t('req.notice.noProwlarrAsk')}
      </Notice>
    )
  }
  if (code === 'no_client') {
    return (
      <Notice icon="plug" title={t('req.notice.noClientTitle')} actions={settings}>
        {admin ? t('req.notice.noClient') : t('req.notice.noClientAsk')}
      </Notice>
    )
  }
  const icon: NoticeIcon = code === 'unreachable' ? 'offline' : 'warn'
  const known = code && ['unreachable', 'unauthorized', 'not_found', 'bad_response', 'failed'].includes(code)
  return (
    <Notice icon={icon} alert title={t(code === 'unreachable' ? 'req.notice.unreachableTitle' : 'req.notice.errorTitle')} actions={<>{code === 'unauthorized' ? settings : null}<RetryButton onClick={onRetry} /></>}>
      {known ? t(`req.error.${code}`) : errorText(t, error)}
    </Notice>
  )
}

function ReleaseRow({ release: r, lang, busy, onGrab }: { release: Release; lang: string; busy: boolean; onGrab: () => void }) {
  const { t } = useTranslation()
  const info = [
    r.size > 0 ? formatSize(r.size, lang) : '',
    t(`req.releases.${r.protocol}`),
    r.protocol === 'torrent' && r.seeders != null ? t('req.releases.seeders', { count: r.seeders }) : '',
    r.indexer,
    r.publish_date ? relativeTimeByUnit(r.publish_date, lang) : '',
  ].filter(Boolean)
  const score = r.breakdown.map((p) => `${p.name} ${p.points > 0 ? '+' : ''}${p.points}`).join(', ')
  return (
    <article className={`req-rel${r.rejected ? ' bad' : ''}`}>
      <div className="req-rel-main">
        {r.recommended && <span className="chip accent req-rel-rec">{t('req.releases.recommended')}</span>}
        <span className="req-rel-name" title={r.title}>
          {r.title}
        </span>
        <div className="req-rel-meta">
          {r.format && <span className="chip rel-fmt">{r.format.toUpperCase()}</span>}
          {r.language && (
            <span className="chip rel-fmt" title={t(`req.releases.lang.${r.language}`, { defaultValue: r.language.toUpperCase() })}>
              {r.language.toUpperCase()}
            </span>
          )}
          <span className="req-rel-info" title={score || t('req.releases.scoreHint')}>
            {info.join(' · ')}
          </span>
        </div>
        <div className="req-rel-score" title={score || t('req.releases.scoreHint')}>
          {r.rejected ? (
            <span className="req-rel-why">{reasonText(t, r.rejected)}</span>
          ) : (
            <>
              {t('req.releases.score', { n: Math.round(r.score) })}
              {r.not_auto && <span className="req-rel-why" title={t('req.releases.notAutoHint')}> · {reasonText(t, r.not_auto)}</span>}
            </>
          )}
        </div>
      </div>
      <button type="button" className={`btn${r.recommended ? ' primary' : ''}`} disabled={busy} onClick={onGrab} aria-label={t('req.releases.download')} title={t('req.releases.download')}>
        <Svg d={PATH.down} />
        <span className="req-rel-btn">{t('req.releases.download')}</span>
      </button>
    </article>
  )
}
