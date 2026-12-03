import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, type User } from '../api'
import { Sheet } from '../components/Sheet'
import { Cover } from '../components/shelf/Cover'
import {
  clientsKey,
  protocolOf,
  relativeTime,
  repeatBody,
  requestBody,
  requestsKey,
  type DownloadClient,
  type Hit,
  type RequestFilter,
  type RequestItem,
  type RequestKind,
  type RequestList,
  type RequestStatus,
  type SearchResult,
} from '../requests'
import { errorText } from './errors'

type TypeChoice = 'all' | RequestKind

const TYPES: TypeChoice[] = ['all', 'book', 'manga', 'comic']

// Icons of the buttons, as paths of a 24 x 24 grid.
const PATH = {
  search: 'M11 4.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 1 0 0-13zM16 16l4.5 4.5',
  check: 'M5 12.5l4.5 4.5L19 7.5',
  x: 'M6 6l12 12M18 6L6 18',
  more: 'M5 12h.01M12 12h.01M19 12h.01',
  plus: 'M12 5v14M5 12h14',
  book: 'M4 5.5C6.5 4 9.5 4 12 6c2.5-2 5.5-2 8-.5V19c-2.5-1.5-5.5-1.5-8 .5-2.5-2-5.5-2-8-.5zM12 6v13.5',
  redo: 'M20 11a8 8 0 1 0-2.3 6.3M20 4v7h-7',
  down: 'M12 4v11M7 10l5 5 5-5M5 20h14',
}

function Svg({ d, size = 16 }: { d: string; size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={d} />
    </svg>
  )
}

/** Tone of the status chip. */
const TONE: Record<RequestStatus, string> = {
  pending: 'warn',
  approved: 'accent',
  searching: '',
  downloading: 'accent',
  importing: 'accent',
  available: 'ok',
  failed: 'err',
  denied: 'err',
  cancelled: '',
}

/** Requests page: search for a title, ask for it, follow the requests. */
export default function Requests({ user }: { user: User }) {
  const { t } = useTranslation()
  const staff = user.role !== 'reader'
  const admin = user.role === 'admin'
  const [query, setQuery] = useState('')
  const [type, setType] = useState<TypeChoice>('all')
  const [searched, setSearched] = useState<{ q: string; type: TypeChoice } | null>(null)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const q = query.trim()
    if (q) setSearched({ q, type })
  }

  return (
    <div className={`req-page${admin ? ' with-aside' : ''}`}>
      <main className="req-main">
        <div className="page-head">
          <div className="page-head-text">
            <h1 className="page-title">{t('req.title')}</h1>
            <span className="page-meta">{t('req.subtitle')}</span>
          </div>
          {admin && (
            <div className="page-actions req-phone-only">
              <Link to="/admin/downloads" className="btn icon" aria-label={t('req.downloads.manage')} title={t('req.downloads.manage')}>
                <Svg d={PATH.down} />
              </Link>
            </div>
          )}
        </div>

        <form className="req-search" role="search" onSubmit={submit}>
          <label className="req-field">
            <Svg d={PATH.search} size={18} />
            <input type="search" value={query} placeholder={t('req.search.placeholder')} aria-label={t('req.search.placeholder')} onChange={(e) => setQuery(e.target.value)} enterKeyHint="search" autoComplete="off" />
          </label>
          <div className="seg" role="group" aria-label={t('req.search.type')}>
            {TYPES.map((k) => (
              <button key={k} type="button" aria-pressed={type === k} onClick={() => setType(k)}>
                {t(k === 'all' ? 'req.type.all' : `kinds.${k}`)}
              </button>
            ))}
          </div>
          <button type="submit" className="btn primary req-go" disabled={query.trim() === ''}>
            {t('req.search.go')}
          </button>
        </form>

        {searched ? <Results search={searched} onClose={() => setSearched(null)} /> : <RequestsList staff={staff} />}
      </main>
      {admin && <DownloadsAside />}
    </div>
  )
}

function Results({ search, onClose }: { search: { q: string; type: TypeChoice }; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useQuery({
    queryKey: ['requests', 'search', search.q, search.type],
    queryFn: () => api<SearchResult>('GET', `/requests/search?q=${encodeURIComponent(search.q)}&type=${search.type}`),
    staleTime: 60_000,
    retry: false,
  })
  const data = q.data
  return (
    <section className="req-results" aria-label={t('req.results.title')}>
      <div className="req-section-head">
        <h2 className="label">{t('req.results.title')}</h2>
        <button type="button" className="req-link" onClick={onClose}>
          {t('req.results.back')}
        </button>
      </div>
      {q.isPending && (
        <p className="muted" role="status">
          {t('req.results.searching')}
        </p>
      )}
      {q.isError && <p className="error">{errorText(t, q.error)}</p>}
      {data && data.providers === 0 && <p className="muted">{t('req.results.noProviders')}</p>}
      {data && data.providers > 0 && data.items.length === 0 && <p className="muted">{t('req.results.none', { q: search.q })}</p>}
      {data && data.failed.length > 0 && <p className="muted small">{t('req.results.failed', { names: data.failed.join(', ') })}</p>}
      {data && data.items.length > 0 && (
        <ul className="req-hits">
          {data.items.map((h) => (
            <li key={`${h.media_type}:${h.key}`}>
              <HitCard hit={h} search={search} />
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function HitCard({ hit, search }: { hit: Hit; search: { q: string; type: TypeChoice } }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const create = useMutation({
    mutationFn: () => api<{ request: RequestItem; created: boolean }>('POST', '/requests', requestBody(hit)),
    onSuccess: () => {
      // Mark the hit as requested without asking the providers again.
      qc.setQueryData<SearchResult>(['requests', 'search', search.q, search.type], (old) => old && { ...old, items: old.items.map((x) => (x.key === hit.key && x.media_type === hit.media_type ? { ...x, requested: true } : x)) })
      qc.invalidateQueries({ queryKey: requestsKey })
    },
  })
  const meta = [t(`kinds.${hit.media_type}`), hit.author, hit.year || null, hit.volume != null ? t('req.volume', { n: hit.volume }) : null].filter(Boolean).join(' · ')
  return (
    <article className="req-hit">
      <span className="thumb req-hit-cover">
        <Cover src={hit.cover} title={hit.title} placeholder />
      </span>
      <div className="req-hit-body">
        <h3 className="req-title">{hit.title}</h3>
        <span className="req-meta">{meta}</span>
        {hit.sources.length > 0 && <span className="req-meta small">{hit.sources.map((s) => s.name).join(', ')}</span>}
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

function RequestsList({ staff }: { staff: boolean }) {
  const { t } = useTranslation()
  const [filter, setFilter] = useState<RequestFilter>('open')
  const q = useQuery({
    queryKey: [...requestsKey, filter],
    queryFn: () => api<RequestList>('GET', `/requests?filter=${filter}`),
    refetchInterval: 15_000,
  })
  const counts = q.data?.counts
  const tabs: RequestFilter[] = staff ? ['open', 'pending', 'done'] : ['open', 'done']
  return (
    <section className="req-list" aria-label={t('req.title')}>
      <div className="seg req-tabs" role="group" aria-label={t('req.filter')}>
        {tabs.map((f) => (
          <button key={f} type="button" aria-pressed={filter === f} onClick={() => setFilter(f)}>
            {t(`req.tab.${f}`)}
            {counts && f === 'pending' && <span className="count">{counts.pending}</span>}
            {counts && f !== 'pending' && <span className="n">{counts[f]}</span>}
          </button>
        ))}
      </div>
      {q.isError && <p className="error">{errorText(t, q.error)}</p>}
      {q.data && q.data.items.length === 0 && (
        <div className="req-empty">
          <strong>{t(`req.empty.${filter}`)}</strong>
          <span className="muted">{t('req.empty.hint')}</span>
        </div>
      )}
      <ul className="req-rows">
        {q.data?.items.map((r) => (
          <li key={r.id}>
            <RequestRow item={r} />
          </li>
        ))}
      </ul>
    </section>
  )
}

function RequestRow({ item: r }: { item: RequestItem }) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const [denying, setDenying] = useState(false)
  const [details, setDetails] = useState(false)
  const done = () => qc.invalidateQueries({ queryKey: requestsKey })
  const approve = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/approve`), onSuccess: done })
  const cancel = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/cancel`), onSuccess: done })
  const again = useMutation({ mutationFn: () => api('POST', '/requests', repeatBody(r)), onSuccess: done })
  const error = approve.error ?? cancel.error ?? again.error

  const by = r.mine ? t('req.by.me') : r.requested_by ? t('req.by.name', { name: r.requested_by }) : ''
  const meta = [
    t(`req.kind.${r.media_type}`),
    r.author || null,
    r.volume != null ? t('req.volume', { n: r.volume }) : null,
    by,
    relativeTime(r.created_at, i18n.language),
  ]
    .filter(Boolean)
    .join(' · ')

  const detail = r.status_detail || (r.status === 'pending' && r.requested_by && !r.mine ? t('req.detail.pendingFor', { name: r.requested_by }) : t(`req.detail.${r.status}`))

  let main: ReactNode = null
  let side: ReactNode = null
  const detailsBtn = (
    <button type="button" className="btn icon" aria-label={t('req.action.details')} title={t('req.action.details')} onClick={() => setDetails(true)}>
      <Svg d={PATH.more} />
    </button>
  )
  if (r.can_approve) {
    main = (
      <button type="button" className="btn primary" disabled={approve.isPending} onClick={() => approve.mutate()}>
        <Svg d={PATH.check} />
        {t('req.action.approve')}
      </button>
    )
    side = (
      <button type="button" className="btn icon" aria-label={t('req.action.deny')} title={t('req.action.deny')} onClick={() => setDenying(true)}>
        <Svg d={PATH.x} />
      </button>
    )
  } else if (r.can_cancel) {
    main = (
      <button type="button" className="btn" disabled={cancel.isPending} onClick={() => cancel.mutate()}>
        <Svg d={PATH.x} />
        {t('req.action.cancel')}
      </button>
    )
    side = detailsBtn
  } else if (r.status === 'available') {
    main = (
      <Link to={r.series_id ? `/series/${r.series_id}` : '/library'} className="btn">
        <Svg d={PATH.book} />
        {t(r.series_id ? 'req.action.read' : 'req.action.library')}
      </Link>
    )
    side = detailsBtn
  } else if (r.status === 'failed' || r.status === 'denied' || r.status === 'cancelled') {
    main = (
      <button type="button" className="btn" disabled={again.isPending} onClick={() => again.mutate()}>
        <Svg d={PATH.redo} />
        {t('req.action.again')}
      </button>
    )
    side = detailsBtn
  } else {
    side = detailsBtn
  }

  return (
    <article className={`req-row${r.status === 'denied' || r.status === 'cancelled' ? ' off' : ''}`}>
      <span className="thumb req-row-cover">
        <Cover src={r.cover} title={r.title} placeholder />
      </span>
      <div className="req-row-text">
        <h3 className="req-title">{r.title}</h3>
        <span className="req-meta">{meta}</span>
      </div>
      <div className="req-row-state">
        <span className={`chip ${TONE[r.status]}`}>{t(`req.status.${r.status}`)}</span>
        {/* The progress bar of a running download goes here once downloads report their progress. */}
        <span className="req-meta small">{detail}</span>
        {error && <span className="error small">{errorText(t, error)}</span>}
      </div>
      <div className="req-row-actions">
        <span className="req-main-slot">{main}</span>
        <span className="req-side-slot">{side}</span>
      </div>
      {denying && <DenySheet item={r} onClose={() => setDenying(false)} onDone={done} />}
      {details && <DetailsSheet item={r} onClose={() => setDetails(false)} />}
    </article>
  )
}

function DenySheet({ item, onClose, onDone }: { item: RequestItem; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const [reason, setReason] = useState('')
  const deny = useMutation({
    mutationFn: () => api('POST', `/requests/${item.id}/deny`, { reason: reason.trim() }),
    onSuccess: () => {
      onDone()
      onClose()
    },
  })
  return (
    <Sheet
      open
      title={t('req.deny.title')}
      subtitle={item.title}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="submit" form="deny-form" className="btn primary danger" disabled={deny.isPending}>
            {t('req.action.deny')}
          </button>
        </>
      }
    >
      <form
        id="deny-form"
        className="form sheet-sec"
        onSubmit={(e) => {
          e.preventDefault()
          deny.mutate()
        }}
      >
        <label>
          {t('req.deny.reason')}
          <textarea rows={3} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} />
          <small className="muted">{t('req.deny.hint')}</small>
        </label>
        {deny.isError && <p className="error">{errorText(t, deny.error)}</p>}
      </form>
    </Sheet>
  )
}

function DetailsSheet({ item: r, onClose }: { item: RequestItem; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const when = new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium', timeStyle: 'short' })
  const rows: [string, string][] = [
    [t('req.details.type'), t(`kinds.${r.media_type}`)],
    [t('req.details.author'), r.author],
    [t('req.details.volume'), r.volume != null ? String(r.volume) : ''],
    [t('req.details.year'), r.year ? String(r.year) : ''],
    [t('req.details.isbn'), r.isbn],
    [t('req.details.source'), r.provider],
    [t('req.details.requestedBy'), r.mine ? t('req.by.you') : r.requested_by],
    [t('req.details.requestedAt'), when.format(new Date(r.created_at))],
    [t('req.details.decidedAt'), r.decided_at ? when.format(new Date(r.decided_at)) : ''],
  ]
  return (
    <Sheet open title={r.title} subtitle={t(`req.status.${r.status}`)} onClose={onClose}>
      <section className="sheet-sec">
        <div className="req-sheet-top">
          <span className="thumb req-hit-cover">
            <Cover src={r.cover} title={r.title} placeholder />
          </span>
          <p className="req-sheet-detail">{r.status_detail || t(`req.detail.${r.status}`)}</p>
        </div>
        {r.description && <p className="req-desc">{r.description}</p>}
      </section>
      <section className="sheet-sec">
        <dl className="req-facts">
          {rows
            .filter(([, v]) => v)
            .map(([k, v]) => (
              <div key={k}>
                <dt>{k}</dt>
                <dd>{v}</dd>
              </div>
            ))}
        </dl>
      </section>
    </Sheet>
  )
}

/** The download clients Tsundoku uses; live status follows with the download stage. */
function DownloadsAside() {
  const { t } = useTranslation()
  const q = useQuery({ queryKey: clientsKey, queryFn: () => api<DownloadClient[]>('GET', '/requests/download-clients') })
  const mark: Record<string, string> = { qbittorrent: 'qB', transmission: 'Tr', deluge: 'De', sabnzbd: 'SAB', nzbget: 'NZB' }
  return (
    <aside className="req-aside">
      <section className="card" aria-label={t('req.downloads.title')}>
        <div className="card-head">
          <h2>{t('req.downloads.title')}</h2>
        </div>
        {q.data?.length === 0 && <p className="muted small req-aside-note">{t('req.downloads.none')}</p>}
        {q.data?.map((c) => (
          <div key={c.id} className={`req-client${c.enabled ? '' : ' off'}`}>
            <span className={`kind-tile ${protocolOf(c.kind)}`} aria-hidden="true">
              {mark[c.kind]}
            </span>
            <span className="req-client-text">
              <strong>{c.name}</strong>
              <span className="muted small">{c.enabled ? t(`requests.protocol.${c.protocol}`) : t('req.downloads.off')}</span>
            </span>
          </div>
        ))}
        <p className="muted small req-aside-note">{t('req.downloads.later')}</p>
        <Link to="/admin/downloads" className="btn req-aside-btn">
          {t('req.downloads.manage')}
        </Link>
      </section>
    </aside>
  )
}
