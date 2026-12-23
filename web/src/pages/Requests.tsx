import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ApiError, api, type User } from '../api'
import { ClientLogo } from '../components/ClientLogo'
import { Notice, type NoticeIcon } from '../components/Notice'
import { Searching } from '../components/Searching'
import { Sheet } from '../components/Sheet'
import { segStyle } from '../components/seg'
import { Cover } from '../components/shelf/Cover'
import {
  downloadsStatusKey,
  formatRelease,
  formatDuration,
  formatSize,
  formatSpeed,
  isMoving,
  relativeTime,
  repeatBody,
  requestBody,
  requestsKey,
  type ClientStatus,
  type DownloadsStatus,
  type Hit,
  type Release,
  type ReleaseList,
  type RequestFilter,
  type RequestItem,
  type RequestKind,
  type RequestList,
  type RequestStatus,
  type SearchResult,
  type WatchedSeries,
  watchedKey,
} from '../requests'
import { errorText } from './errors'
import { SeriesRequestSheet } from './SeriesRequestSheet'
import { useBackClose } from '../components/useBackClose'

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
  list: 'M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01',
  pause: 'M9 5v14M15 5v14',
  play: 'M7 5l12 7-12 7z',
  trash: 'M5 7h14M10 7V5h4v2M7 7l1 12h8l1-12',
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
    <div className={`req-page${staff ? ' with-aside' : ''}`}>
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
          <div className="seg" style={segStyle(TYPES.length, TYPES.indexOf(type))} role="group" aria-label={t('req.search.type')}>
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

        {searched ? <Results search={searched} onClose={() => setSearched(null)} /> : <RequestsList staff={staff} admin={admin} />}
      </main>
      {staff && (
        <aside className="req-aside">
          <DownloadsCard admin={admin} />
          <WatchedCard />
        </aside>
      )}
    </div>
  )
}

type Group = 'authors' | 'series' | 'books' | 'manga' | 'comics'
type GroupChoice = 'all' | Group

const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().trim()

/** "Rowling, J. K." -> "J. K. Rowling". */
function firstLast(name: string): string {
  const i = name.indexOf(',')
  return i > 0 ? `${name.slice(i + 1).trim()} ${name.slice(0, i).trim()}`.trim() : name.trim()
}

/** Surname plus first initial, so "J.K. Rowling", "Rowling, J. K." and "Joanne K. Rowling" meet. */
function authorKey(name: string): string {
  const toks = fold(firstLast(name)).replace(/[^\p{L}\p{N}\s]+/gu, ' ').split(/\s+/).filter(Boolean)
  if (toks.length === 0) return ''
  return toks.length === 1 ? toks[0] : `${toks[toks.length - 1]}|${toks[0][0]}`
}

type AuthorEntry = { key: string; name: string; hits: Hit[] }

function authorsOf(hits: Hit[], q: string): AuthorEntry[] {
  const map = new Map<string, AuthorEntry>()
  for (const h of hits) {
    const seen = new Set<string>()
    for (const n of h.authors ?? []) {
      const key = authorKey(n)
      if (!key || seen.has(key)) continue
      seen.add(key)
      const name = firstLast(n)
      const e = map.get(key) ?? { key, name, hits: [] }
      if (name.length > e.name.length) e.name = name
      e.hits.push(h)
      map.set(key, e)
    }
  }
  const fq = fold(q)
  return [...map.values()]
    .filter((e) => e.hits.length >= 2 || (fq !== '' && fold(e.name).includes(fq)))
    .sort((x, y) => y.hits.length - x.hits.length)
    .slice(0, 6)
}

type SeriesEntry = { key: string; name: string; hits: Hit[] }

/** Book hits that are volumes of a series, grouped; a series needs two volumes to get a card. */
function seriesOf(books: Hit[], covered: Set<string>): { series: SeriesEntry[]; rest: Hit[] } {
  const map = new Map<string, SeriesEntry>()
  for (const h of books) {
    if (!h.series || covered.has(fold(h.series))) continue
    const key = fold(h.series)
    const e = map.get(key) ?? { key, name: h.series, hits: [] }
    e.hits.push(h)
    map.set(key, e)
  }
  const series = [...map.values()].filter((e) => e.hits.length >= 2)
  for (const e of series) e.hits.sort((x, y) => (x.volume ?? 0) - (y.volume ?? 0))
  const used = new Set(series.flatMap((e) => e.hits))
  return { series, rest: books.filter((h) => !used.has(h)) }
}

function Results({ search, onClose }: { search: { q: string; type: TypeChoice }; onClose: () => void }) {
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
                    <SeriesCard key={e.key} entry={e} render={grid} />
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

function SeriesCard({ entry, render }: { entry: SeriesEntry; render: (hits: Hit[]) => ReactNode }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const first = entry.hits[0]
  return (
    <div className="req-series">
      <button type="button" className="req-series-head" aria-expanded={open} onClick={() => setOpen(!open)}>
        <span className="thumb req-mini">
          <Cover src={first.cover} title={entry.name} placeholder />
        </span>
        <span className="req-author-text">
          <strong className="req-title">{t('req.group.seriesName', { name: entry.name })}</strong>
          <span className="req-meta">{t('req.group.volumes', { count: entry.hits.length })}</span>
        </span>
      </button>
      {open && render(entry.hits)}
    </div>
  )
}

/** A series found by the search: a small stack of covers; its volumes are chosen in a sheet. */
function SeriesHitCard({ hit, onChoose }: { hit: Hit; onChoose: () => void }) {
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

function HitCard({ hit, searchKey }: { hit: Hit; searchKey: string[] }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [showEditions, setShowEditions] = useState(false)
  const create = useMutation({
    mutationFn: () => api<{ request: RequestItem; created: boolean }>('POST', '/requests', requestBody(hit)),
    onSuccess: () => {
      // Mark the hit as requested without asking the providers again.
      qc.setQueryData<SearchResult>(searchKey, (old) => old && { ...old, items: old.items.map((x) => (x.key === hit.key && x.media_type === hit.media_type ? { ...x, requested: true } : x)) })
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

function RequestsList({ staff, admin }: { staff: boolean; admin: boolean }) {
  const { t } = useTranslation()
  const [filter, setFilter] = useState<RequestFilter>('open')
  const [clearing, setClearing] = useState(false)
  const q = useQuery({
    queryKey: [...requestsKey, filter],
    queryFn: () => api<RequestList>('GET', `/requests?filter=${filter}`),
    // Quicker while something is on the move; TanStack Query does not poll in a hidden tab.
    refetchInterval: (query) => (query.state.data?.items.some((i) => isMoving(i.status)) ? 5_000 : 15_000),
  })
  const counts = q.data?.counts
  const tabs: RequestFilter[] = staff ? ['open', 'pending', 'done', 'failed'] : ['open', 'done', 'failed']
  return (
    <section className="req-list" aria-label={t('req.title')}>
      <div className="seg req-tabs" style={segStyle(tabs.length, tabs.indexOf(filter))} role="group" aria-label={t('req.filter')}>
        {tabs.map((f) => (
          <button key={f} type="button" aria-pressed={filter === f} onClick={() => setFilter(f)}>
            <span className="req-tab-label">{t(`req.tab.${f}`)}</span>
            {counts && counts[f] > 0 && <span className={f === 'pending' || f === 'failed' ? 'count' : 'n'}>{counts[f]}</span>}
          </button>
        ))}
      </div>
      {q.isError && <p className="error">{errorText(t, q.error)}</p>}
      {filter === 'done' && q.data && q.data.items.length > 0 && (
        <div className="req-toolbar">
          <button type="button" className="btn" onClick={() => setClearing(true)}>
            <Svg d={PATH.trash} />
            {t('req.action.clearFinished')}
          </button>
        </div>
      )}
      {clearing && q.data && <ClearSheet count={counts?.done ?? q.data.items.length} staff={staff} onClose={() => setClearing(false)} />}
      {q.data && q.data.items.length === 0 && (
        <div className="req-empty">
          <strong>{t(`req.empty.${filter}`)}</strong>
          <span className="muted">{t('req.empty.hint')}</span>
        </div>
      )}
      <ul className="req-rows">
        {q.data?.items.map((r) => (
          <li key={r.id}>
            <RequestRow item={r} staff={staff} admin={admin} />
          </li>
        ))}
      </ul>
    </section>
  )
}

/** The text under the status chip for what the worker wrote as status detail (English, stable text of the server). */
function detailText(t: TFunction, r: RequestItem, lang: string): string {
  const d = r.status_detail
  const known: [string, string][] = [
    ['no suitable release', 'noRelease'],
    ['Prowlarr is not configured', 'noProwlarr'],
    ['Prowlarr is not reachable', 'prowlarrDown'],
    ['no download client set up for', 'noClient'],
    ['the download client was removed', 'clientRemoved'],
    ['the download is gone from the client', 'itemGone'],
    ['the download client reports an error', 'clientError'],
    ['the download client does not list the download', 'notListed'],
    ['the download client did not accept the release', 'grabFailed'],
  ]
  let text = ''
  const imp = importDetail(t, d)
  if (imp) text = imp
  else if (d.endsWith('download client is not reachable')) text = t('req.detail.clientDown')
  else {
    const hit = known.find(([p]) => d.startsWith(p))
    if (hit) text = t(`req.detail.${hit[1]}`)
  }
  if (!text) {
    text = d || (r.status === 'pending' && r.requested_by && !r.mine ? t('req.detail.pendingFor', { name: r.requested_by }) : t(`req.detail.${r.status}`))
  }
  if (r.status === 'searching' && r.next_search_at) text += ' ' + t('req.detail.next', { when: relativeTime(r.next_search_at, lang) })
  return text
}

/** The details the importer writes (English, with the folder or library in them) in the user's language. */
function importDetail(t: TFunction, d: string): string {
  if (d === 'imported') return t('req.detail.importedPlain')
  if (d === 'already in library') return t('req.detail.alreadyIn')
  if (d === 'import failed') return t('req.detail.importFailed')
  if (d.startsWith('import postponed')) return t('req.detail.importRetry')
  if (d.startsWith('Imported into ')) return t('req.detail.imported', { library: d.slice('Imported into '.length) })
  const rules: [RegExp, string, (m: RegExpMatchArray) => Record<string, string>][] = [
    [/^No library to import into for (\w+)/, 'noImportLibrary', (m) => ({ type: t(`req.kind.${m[1]}`, { defaultValue: m[1] }) })],
    [/^The downloaded files are not at (.+?)\. /, 'importMissing', (m) => ({ path: m[1] })],
    [/^Permission denied reading (.+?)\. /, 'importDenied', (m) => ({ path: m[1] })],
    [/^Permission denied writing into (.+?)\. /, 'importDeniedWrite', (m) => ({ path: m[1] })],
    [/^No importable file found in (.+?) \(/, 'importNoFile', (m) => ({ path: m[1] })],
    [/^No file for volume (\S+) in the download/, 'importNoVolume', (m) => ({ volume: m[1] })],
  ]
  for (const [re, key, args] of rules) {
    const m = d.match(re)
    if (m) return t(`req.detail.${key}`, args(m))
  }
  return ''
}

/** An API error with a message in the user's language where the server gave a code. */
function requestErrorText(t: TFunction, err: unknown): string {
  if (err instanceof ApiError && err.code && ['not_configured', 'no_client', 'bad_release', 'unknown_release', 'no_download', 'unreachable', 'unauthorized', 'not_found', 'bad_response', 'failed'].includes(err.code)) {
    return t(`req.error.${err.code}`)
  }
  return errorText(t, err)
}

function Progress({ value, paused }: { value: number; paused: boolean }) {
  const pct = Math.round(Math.min(Math.max(value, 0), 1) * 100)
  return (
    <span className={`req-bar${paused ? ' paused' : ''}`} role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct}>
      <span className="req-bar-fill" style={{ width: `${pct}%` }} />
    </span>
  )
}

/** A button with a short list of actions below it. */
function RowMenu({ label, children }: { label: string; children: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLSpanElement>(null)
  useBackClose(open, () => setOpen(false))
  useEffect(() => {
    if (!open) return
    const away = (e: MouseEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    document.addEventListener('mousedown', away)
    document.addEventListener('keydown', key)
    return () => {
      document.removeEventListener('mousedown', away)
      document.removeEventListener('keydown', key)
    }
  }, [open])
  return (
    <span className="req-menu-wrap" ref={root}>
      <button type="button" className="btn icon" aria-label={label} title={label} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)}>
        <Svg d={PATH.more} />
      </button>
      {open && (
        <div className="req-menu" role="menu" aria-label={label}>
          {children(() => setOpen(false))}
        </div>
      )}
    </span>
  )
}

function MenuItem({ icon, onClick, children, danger }: { icon: string; onClick: () => void; children: ReactNode; danger?: boolean }) {
  return (
    <button type="button" role="menuitem" className={`req-menu-item${danger ? ' danger' : ''}`} onClick={onClick}>
      <Svg d={icon} />
      {children}
    </button>
  )
}

function RequestRow({ item: r, staff, admin }: { item: RequestItem; staff: boolean; admin: boolean }) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const [denying, setDenying] = useState(false)
  const [details, setDetails] = useState(false)
  const [picking, setPicking] = useState(false)
  const [removing, setRemoving] = useState(false)
  const done = () => qc.invalidateQueries({ queryKey: requestsKey })
  const approve = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/approve`), onSuccess: done })
  const cancel = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/cancel`), onSuccess: done })
  const again = useMutation({ mutationFn: () => api('POST', '/requests', repeatBody(r)), onSuccess: done })
  const dl = r.download
  const paused = dl?.state === 'paused'
  const pause = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/${paused ? 'resume' : 'pause'}`), onSuccess: done })
  const search = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/search`), onSuccess: done })
  const retryImport = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/import`), onSuccess: done })
  const dismiss = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/dismiss`), onSuccess: done })
  const error = approve.error ?? cancel.error ?? again.error ?? pause.error ?? search.error ?? retryImport.error ?? dismiss.error

  const by = r.mine ? t('req.by.me') : r.requested_by ? t('req.by.name', { name: r.requested_by }) : ''
  const meta = [
    t(`req.kind.${r.media_type}`),
    r.author || null,
    r.series && r.volume != null ? t('req.seriesVolume', { series: r.series, n: r.volume }) : r.volume != null ? t('req.volume', { n: r.volume }) : null,
    by,
    relativeTime(r.created_at, i18n.language),
  ]
    .filter(Boolean)
    .join(' · ')

  const percent = dl ? Math.round(dl.progress * 100) : 0
  const running = r.status === 'downloading' && dl
  // "qBittorrent · 4.1 MB/s · 1 min left" for librarians and admins, "1 min left" for the requester.
  const stateLine = running
    ? [
        dl.client,
        paused ? t('req.dl.state.paused') : dl.state === 'downloading' && dl.speed ? formatSpeed(dl.speed, i18n.language) : dl.state !== 'downloading' ? t(`req.dl.state.${dl.state}`, { defaultValue: '' }) : '',
        !paused && dl.state === 'downloading' && dl.eta >= 0 ? t('req.dl.left', { time: formatDuration(dl.eta, i18n.language) }) : '',
      ]
        .filter(Boolean)
        .join(' · ')
    : ''
  const detail = running ? (r.status_detail ? detailText(t, r, i18n.language) : '') : detailText(t, r, i18n.language)

  let main: ReactNode = null
  let side: ReactNode = null
  const detailsBtn = (
    <button type="button" className="btn icon" aria-label={t('req.action.details')} title={t('req.action.details')} onClick={() => setDetails(true)}>
      <Svg d={PATH.more} />
    </button>
  )
  // Finished requests can be taken off the list; the books stay.
  const finished = r.status === 'available' || r.status === 'failed' || r.status === 'denied' || r.status === 'cancelled'
  const dismissItem = (close: () => void) =>
    finished && (
      <MenuItem icon={PATH.trash} onClick={() => {
          close()
          dismiss.mutate()
        }}>
        {t('req.action.dismiss')}
      </MenuItem>
    )
  const finishedBtn = (
    <RowMenu label={t('req.action.more')}>
      {(close) => (
        <>
          <MenuItem icon={PATH.more} onClick={() => {
              close()
              setDetails(true)
            }}>
            {t('req.action.details')}
          </MenuItem>
          {dismissItem(close)}
        </>
      )}
    </RowMenu>
  )
  const mainCancel = r.can_cancel && !r.can_approve && !r.can_control && !r.can_pick
  // The more menu of librarians and admins; readers get the details button.
  const menu = staff && (r.can_pick || r.can_remove || r.can_retry_import || (r.can_cancel && !mainCancel))
  const moreBtn = menu ? (
    <RowMenu label={t('req.action.more')}>
      {(close) => (
        <>
          <MenuItem icon={PATH.more} onClick={() => {
              close()
              setDetails(true)
            }}>
            {t('req.action.details')}
          </MenuItem>
          {r.can_pick && (
            <MenuItem icon={PATH.redo} onClick={() => {
                close()
                search.mutate()
              }}>
              {t('req.action.searchAgain')}
            </MenuItem>
          )}
          {r.can_remove && (
            <MenuItem icon={PATH.trash} danger onClick={() => {
                close()
                setRemoving(true)
              }}>
              {t('req.action.removeDownload')}
            </MenuItem>
          )}
          {r.can_cancel && !mainCancel && (
            <MenuItem icon={PATH.x} danger onClick={() => {
                close()
                cancel.mutate()
              }}>
              {t('req.action.cancelRequest')}
            </MenuItem>
          )}
          {dismissItem(close)}
        </>
      )}
    </RowMenu>
  ) : (
    detailsBtn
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
  } else if (r.can_control) {
    main = (
      <button type="button" className="btn" disabled={pause.isPending} onClick={() => pause.mutate()}>
        <Svg d={paused ? PATH.play : PATH.pause} />
        {t(paused ? 'req.action.resume' : 'req.action.pause')}
      </button>
    )
    side = moreBtn
  } else if (r.status === 'failed' && r.can_retry_import) {
    // A finished download that could not be imported: fixing the settings and retrying beats searching again.
    main = (
      <button type="button" className="btn primary" disabled={retryImport.isPending} onClick={() => retryImport.mutate()}>
        <Svg d={PATH.redo} />
        {t('req.action.retryImport')}
      </button>
    )
    side = moreBtn
  } else if (r.can_pick) {
    main = (
      <button type="button" className="btn primary" onClick={() => setPicking(true)}>
        <Svg d={PATH.list} />
        {t('req.action.pick')}
      </button>
    )
    side = moreBtn
  } else if (r.can_cancel) {
    main = (
      <button type="button" className="btn" disabled={cancel.isPending} onClick={() => cancel.mutate()}>
        <Svg d={PATH.x} />
        {t('req.action.cancel')}
      </button>
    )
    side = moreBtn
  } else if (r.status === 'available') {
    // The series page if the import found one, else the volume itself.
    const to = r.series_id ? `/series/${r.series_id}` : r.book_id ? `/read/${r.book_id}` : '/library'
    main = (
      <Link to={to} className="btn">
        <Svg d={PATH.book} />
        {t(r.series_id || r.book_id ? 'req.action.read' : 'req.action.library')}
      </Link>
    )
    side = finishedBtn
  } else if (r.status === 'failed' || r.status === 'denied' || r.status === 'cancelled') {
    main = (
      <button type="button" className="btn" disabled={again.isPending} onClick={() => again.mutate()}>
        <Svg d={PATH.redo} />
        {t('req.action.again')}
      </button>
    )
    side = finishedBtn
  } else {
    side = moreBtn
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
        <span className={`chip ${TONE[r.status]}`}>{running ? `${t('req.status.downloading')} · ${percent} %` : t(`req.status.${r.status}`)}</span>
        {running && <Progress value={dl.progress} paused={paused} />}
        {stateLine && <span className="req-meta small">{stateLine}</span>}
        {detail && <span className="req-meta small">{detail}</span>}
        {error && <span className="error small">{requestErrorText(t, error)}</span>}
      </div>
      <div className="req-row-actions">
        <span className="req-main-slot">{main}</span>
        <span className="req-side-slot">{side}</span>
      </div>
      {denying && <DenySheet item={r} onClose={() => setDenying(false)} onDone={done} />}
      {details && <DetailsSheet item={r} onClose={() => setDetails(false)} />}
      {picking && <ReleaseSheet item={r} admin={admin} onClose={() => setPicking(false)} onDone={done} />}
      {removing && <RemoveSheet item={r} onClose={() => setRemoving(false)} onDone={done} />}
    </article>
  )
}

function ClearSheet({ count, staff, onClose }: { count: number; staff: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const clear = useMutation({
    mutationFn: () => api('POST', '/requests/dismiss', { filter: 'done' }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: requestsKey })
      onClose()
    },
  })
  return (
    <Sheet
      open
      title={t('req.clear.title')}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="submit" form="clear-form" className="btn primary danger" disabled={clear.isPending}>
            {t('req.clear.confirm')}
          </button>
        </>
      }
    >
      <form
        id="clear-form"
        className="form sheet-sec"
        onSubmit={(e) => {
          e.preventDefault()
          clear.mutate()
        }}
      >
        <p className="req-sheet-detail">{t('req.clear.text', { count })}</p>
        {staff && <small className="muted">{t('req.clear.staff')}</small>}
        {clear.isError && <p className="error">{errorText(t, clear.error)}</p>}
      </form>
    </Sheet>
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
  const dl = r.download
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
    [t('req.details.release'), dl?.release ?? ''],
    [t('req.details.indexer'), dl?.indexer ?? ''],
    [t('req.details.client'), dl?.client ?? ''],
    [t('req.details.size'), dl?.size ? formatSize(dl.size, i18n.language) : ''],
    [t('req.details.lastSearch'), r.last_search_at ? when.format(new Date(r.last_search_at)) : ''],
  ]
  return (
    <Sheet open title={r.title} subtitle={t(`req.status.${r.status}`)} onClose={onClose}>
      <section className="sheet-sec">
        <div className="req-sheet-top">
          <span className="thumb req-hit-cover">
            <Cover src={r.cover} title={r.title} placeholder />
          </span>
          <p className="req-sheet-detail">{detailText(t, r, i18n.language)}</p>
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

/** Marks a disclosure; turns when it opens. */
function Chevron() {
  return (
    <svg className="req-rel-chev" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="m9 6 6 6-6 6" />
    </svg>
  )
}

/** The releases the indexers have for a request, best first; the librarian or admin picks one. */
function ReleaseSheet({ item, admin, onClose, onDone }: { item: RequestItem; admin: boolean; onClose: () => void; onDone: () => void }) {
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

function RetryButton({ onClick }: { onClick: () => void }) {
  const { t } = useTranslation()
  return (
    <button type="button" className="btn" onClick={onClick}>
      {t('loadError.retry')}
    </button>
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
    r.publish_date ? relativeTime(r.publish_date, lang) : '',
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

/** Take a download out of its client; the request goes back to the search or is cancelled. */
function RemoveSheet({ item, onClose, onDone }: { item: RequestItem; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const [deleteFiles, setDeleteFiles] = useState(false)
  const [cancel, setCancel] = useState(false)
  const remove = useMutation({
    mutationFn: () => api('POST', `/requests/${item.id}/remove`, { delete_files: deleteFiles, cancel }),
    onSuccess: () => {
      onDone()
      onClose()
    },
  })
  return (
    <Sheet
      open
      title={t('req.remove.title')}
      subtitle={item.title}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="submit" form="remove-form" className="btn primary danger" disabled={remove.isPending}>
            {t('req.remove.confirm')}
          </button>
        </>
      }
    >
      <form
        id="remove-form"
        className="form sheet-sec"
        onSubmit={(e) => {
          e.preventDefault()
          remove.mutate()
        }}
      >
        <p className="req-sheet-detail">{t('req.remove.hint', { client: item.download?.client || t('req.downloads.title') })}</p>
        <label className="check-row">
          <input type="checkbox" className="chk" checked={deleteFiles} onChange={(e) => setDeleteFiles(e.target.checked)} />
          {t('req.remove.deleteFiles')}
        </label>
        <label className="check-row">
          <input type="checkbox" className="chk" checked={cancel} onChange={(e) => setCancel(e.target.checked)} />
          {t('req.remove.cancel')}
        </label>
        <small className="muted">{t('req.remove.cancelHint')}</small>
        {remove.isError && <p className="error">{requestErrorText(t, remove.error)}</p>}
      </form>
    </Sheet>
  )
}

/** The download clients and what they are doing now; refreshed every few seconds while the page is visible. */
function DownloadsCard({ admin }: { admin: boolean }) {
  const { t, i18n } = useTranslation()
  const q = useQuery({
    queryKey: downloadsStatusKey,
    queryFn: () => api<DownloadsStatus>('GET', '/requests/downloads/status'),
    refetchInterval: 5_000,
    retry: false,
  })
  const line = (c: ClientStatus) => {
    if (!c.enabled) return t('req.downloads.off')
    if (!c.reachable) return t('req.downloads.unreachable')
    if (c.active === 0) return t('req.downloads.idle')
    return `${t('req.downloads.active', { count: c.active })} · ↓ ${formatSpeed(c.speed, i18n.language)}`
  }
  return (
    <>
      <section className="card" aria-label={t('req.downloads.title')}>
        <div className="card-head">
          <h2>{t('req.downloads.title')}</h2>
        </div>
        {q.isPending && <p className="muted small req-aside-note">{t('req.downloads.loading')}</p>}
        {q.isError && <p className="error small req-aside-note">{errorText(t, q.error)}</p>}
        {q.data?.clients.length === 0 && <p className="muted small req-aside-note">{t('req.downloads.none')}</p>}
        {q.data?.clients.map((c) => (
          <div key={c.id} className={`req-client${c.enabled ? '' : ' off'}`}>
            <ClientLogo kind={c.kind} />
            <span className="req-client-text">
              <strong>{c.name}</strong>
              <span className={`small ${c.enabled && !c.reachable ? 'req-bad' : 'muted'}`}>{line(c)}</span>
            </span>
          </div>
        ))}
        <p className="muted small req-aside-note">{t('req.downloads.note')}</p>
        {admin && (
          <Link to="/admin/downloads" className="btn req-aside-btn">
            {t('req.downloads.manage')}
          </Link>
        )}
      </section>
    </>
  )
}

/** The series whose new volumes are fetched automatically, with the volume that is expected next. */
function WatchedCard() {
  const { t, i18n } = useTranslation()
  const q = useQuery({
    queryKey: watchedKey,
    queryFn: () => api<{ items: WatchedSeries[] }>('GET', '/requests/watched'),
    refetchInterval: 60_000,
    retry: false,
  })
  return (
    <section className="card" aria-label={t('req.watched.title')}>
      <div className="card-head">
        <h2>{t('req.watched.title')}</h2>
      </div>
      {q.isPending && <p className="muted small req-aside-note">{t('req.watched.loading')}</p>}
      {q.isError && <p className="error small req-aside-note">{errorText(t, q.error)}</p>}
      {q.data?.items.length === 0 && <p className="muted small req-aside-note">{t('req.watched.none')}</p>}
      {q.data?.items.map((w) => {
        const date = w.next ? formatRelease(w.next.date, i18n.language) : ''
        return (
          <Link key={w.series_id} to={`/series/${w.series_id}`} className="req-watch">
            <strong>{w.title}</strong>
            <span className="small muted">
              {w.next ? (date ? t('req.watched.next', { number: w.next.number, date }) : t('req.vol.announced')) : t('req.watched.nextNone')}
              {w.missing > 0 && ` · ${t('req.watched.missing', { count: w.missing })}`}
            </span>
          </Link>
        )
      })}
    </section>
  )
}
