import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { Library, OrganiseItem, OrganisePage, OrganiseStatus } from '../api/libraries'
import { Select } from '../components/Select'
import { Sheet } from '../components/Sheet'
import { TickIcon } from '../components/icons'
import { segStyle } from '../components/seg'
import { errorText } from '../lib/errors'
import { AlertIcon, ShieldOkIcon } from '../components/libraryIcons'
import './conversion.css'

type Filter = 'all' | 'rename' | 'convert' | 'conflict'
const FILTERS: Filter[] = ['all', 'rename', 'convert', 'conflict']
const PAGE = 200
const ROW = 100 // px; keep in sync with --cv-row

/** True while a conversion queued by an organise has not finished yet. */
const pendingConversions = (s?: OrganiseStatus) => !!s && s.queued > s.converted + s.failed

/** "Organise library": a preview of every change, then progress. Nothing happens before "apply". */
export function OrganiseSheet({ library, onClose }: { library: Library; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const id = library.id
  const statusKey = ['organise', id, 'status']
  const [applied, setApplied] = useState(false)
  const [filter, setFilter] = useState<Filter>('all')

  const status = useQuery({
    queryKey: statusKey,
    queryFn: () => api<OrganiseStatus>('GET', `/libraries/${id}/organise/status`),
    refetchInterval: (q) => (q.state.data?.running || (applied && pendingConversions(q.state.data)) ? 800 : false),
  })
  const st = status.data
  const showProgress = !!st && (st.running || applied)

  // Counts come with every page of the plan; page 0 of "all" is always loaded.
  const first = useQuery({
    queryKey: ['organise', id, 'plan', 'all', 0],
    queryFn: () => api<OrganisePage>('GET', `/libraries/${id}/organise?filter=all&limit=${PAGE}&cursor=0`),
    enabled: !!st && !showProgress,
    refetchOnWindowFocus: false,
  })
  const counts = first.data?.counts
  const changes = counts ? counts.rename + counts.convert : 0

  const apply = useMutation({
    mutationFn: () => api<OrganiseStatus>('POST', `/libraries/${id}/organise`),
    onSuccess: (s) => {
      setApplied(true)
      qc.setQueryData(statusKey, s)
      qc.removeQueries({ queryKey: ['organise', id, 'plan'] })
      qc.invalidateQueries({ queryKey: ['libraries'] })
    },
    onError: (e) => {
      // Someone else started it: follow that run.
      if ((e as { status?: number }).status === 409) {
        setApplied(true)
        status.refetch()
      }
    },
  })
  const cancel = useMutation({
    mutationFn: () => api('DELETE', `/libraries/${id}/organise`),
    onSettled: () => status.refetch(),
  })

  // When the run ends, the library list shows the new state and the old plan is gone.
  const wasRunning = useRef(false)
  useEffect(() => {
    if (st?.running) wasRunning.current = true
    else if (wasRunning.current) {
      wasRunning.current = false
      qc.removeQueries({ queryKey: ['organise', id, 'plan'] })
      qc.invalidateQueries({ queryKey: ['libraries'] })
    }
  }, [st?.running, id, qc])

  const finished = showProgress && !st!.running
  const title = showProgress ? t(finished ? 'organise.titleDone' : 'organise.titleRunning', { name: library.name }) : t('organise.title', { name: library.name })
  const subtitle = showProgress ? (finished ? (st!.cancelled ? t('organise.subCancelled') : t('organise.subDone')) : t('organise.subRunning')) : t('organise.subPlan')

  const keep = library.originals_keep_days ?? 30
  const keepHint = keep === 0 ? t('organise.keep.now') : keep < 0 ? t('organise.keep.forever') : t('organise.keep.days', { count: keep })

  return (
    <Sheet
      open
      className="lb-sheet cv-sheet"
      title={title}
      subtitle={subtitle}
      onClose={onClose}
      footer={
        showProgress ? (
          finished ? (
            <button type="button" className="btn primary" onClick={onClose}>
              {t('actions.close')}
            </button>
          ) : (
            <>
              <button type="button" className="btn danger" disabled={cancel.isPending || st!.cancelled} onClick={() => cancel.mutate()}>
                {t('organise.cancelRun')}
              </button>
              <button type="button" className="btn primary" onClick={onClose}>
                {t('organise.background')}
              </button>
            </>
          )
        ) : (
          <>
            {counts && counts.convert > 0 && (
              <span className="cv-foot-hint">
                <ShieldOkIcon />
                {keepHint}
              </span>
            )}
            <button type="button" className="btn" onClick={onClose}>
              {t('actions.cancel')}
            </button>
            <button type="button" className="btn primary" disabled={changes === 0 || apply.isPending} onClick={() => apply.mutate()}>
              {t('organise.apply', { count: changes })}
            </button>
          </>
        )
      }
    >
      {showProgress && st ? (
        <Progress st={st} />
      ) : first.isError ? (
        <p className="error">{errorText(t, first.error)}</p>
      ) : !counts ? (
        <p className="muted">{t('libraries.browse.loading')}</p>
      ) : (
        <Plan id={id} counts={counts} filter={filter} setFilter={setFilter} first={first.data!} />
      )}
      {apply.isError && !applied && <p className="error">{errorText(t, apply.error)}</p>}
    </Sheet>
  )
}

function Progress({ st }: { st: OrganiseStatus }) {
  const { t } = useTranslation()
  const pct = st.total > 0 ? Math.min(100, Math.round((st.done / st.total) * 100)) : st.running ? 0 : 100
  const waiting = Math.max(0, st.queued - st.converted - st.failed)
  return (
    <div className="cv-progress">
      <div className="cv-progress-top">
        <b>{t('organise.progress', { done: st.done, total: st.total })}</b>
        <span className="muted">{pct} %</span>
      </div>
      <span className="lb-bar cv-bar" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label={t('organise.progressLabel')}>
        <i style={{ width: `${pct}%` }} />
      </span>
      <div className="chips cv-sum">
        <span className="chip ok">
          <TickIcon size={13} />
          {t('organise.renamed', { count: st.renamed })}
        </span>
        {st.queued > 0 && (
          <span className="chip ok">
            <TickIcon size={13} />
            {t('organise.converted', { count: st.converted })}
          </span>
        )}
        {waiting > 0 && <span className="chip">{t('organise.waiting', { count: waiting })}</span>}
        {st.skipped > 0 && <span className="chip warn">{t('organise.skipped', { count: st.skipped })}</span>}
        {st.failed > 0 && <span className="chip warn">{t('organise.failed', { count: st.failed })}</span>}
      </div>
      {st.running && st.current && (
        <div className="cv-now">
          <span className="cv-dim">{t('organise.now')}</span>
          <span className="cv-mono-text">{st.current}</span>
        </div>
      )}
      {st.error && <p className="error">{st.error}</p>}
      {!st.running && waiting > 0 && <span className="row-hint">{t('organise.stillConverting', { count: waiting })}</span>}
      {!st.running && st.failed > 0 && <span className="row-hint">{t('organise.failedHint')}</span>}
      {!st.running && st.cancelled && <span className="row-hint">{t('organise.cancelledHint')}</span>}
      {st.running && <span className="row-hint">{t('organise.progressHint')}</span>}
    </div>
  )
}

function Plan({ id, counts, filter, setFilter, first }: { id: number; counts: OrganisePage['counts']; filter: Filter; setFilter: (f: Filter) => void; first: OrganisePage }) {
  const { t } = useTranslation()
  const n: Record<Filter, number> = { all: counts.rename + counts.convert + counts.conflict, rename: counts.rename, convert: counts.convert, conflict: counts.conflict }
  const total = n[filter]
  const filterLabel = (f: Filter) => t(`organise.filter.${f}`)

  if (n.all === 0) {
    return (
      <div className="cv-empty">
        <b>{t('organise.nothing')}</b>
        <p>{t('organise.nothingHint', { count: counts.unchanged })}</p>
      </div>
    )
  }
  return (
    <>
      <div className="chips cv-sum">
        {counts.rename > 0 && <span className="chip accent">{t('organise.sum.rename', { count: counts.rename })}</span>}
        {counts.convert > 0 && <span className="chip accent">{t('organise.sum.convert', { count: counts.convert })}</span>}
        {counts.conflict > 0 && (
          <span className="chip warn">
            <AlertIcon />
            {t('organise.sum.conflict', { count: counts.conflict })}
          </span>
        )}
        <span className="chip">{t('organise.sum.unchanged', { count: counts.unchanged })}</span>
      </div>
      <div className="seg fill cv-filter" style={segStyle(4, FILTERS.indexOf(filter))} role="group" aria-label={t('organise.filterLabel')}>
        {FILTERS.map((f) => (
          <button key={f} type="button" aria-pressed={filter === f} onClick={() => setFilter(f)}>
            {filterLabel(f)} <span className="n">{n[f].toLocaleString()}</span>
          </button>
        ))}
      </div>
      <div className="cv-filter-sel">
        <Select size="form" value={filter} onChange={(v) => setFilter(v as Filter)} options={FILTERS.map((f) => ({ value: f, label: filterLabel(f), hint: n[f].toLocaleString() }))} aria-label={t('organise.filterLabel')} />
      </div>
      {total === 0 ? <div className="cv-empty">{t('organise.noneInFilter')}</div> : <VirtualList key={filter} id={id} filter={filter} total={total} first={filter === 'all' ? first : undefined} />}
      <span className="row-hint cv-more">{t('organise.more', { total: total.toLocaleString() })}</span>
    </>
  )
}

/** Index range of rows that is on screen (plus a few) inside the sheet's scrolling body. */
function useVisibleRows(list: RefObject<HTMLElement | null>, count: number): [number, number] {
  const [range, setRange] = useState<[number, number]>([0, 24])
  useEffect(() => {
    const el = list.current
    const scroller = el?.closest<HTMLElement>('.sheet-body')
    if (!el || !scroller) return
    let raf = 0
    const calc = () => {
      raf = 0
      const top = el.getBoundingClientRect().top - scroller.getBoundingClientRect().top
      const from = Math.max(0, Math.floor(-top / ROW) - 4)
      const to = Math.min(count, Math.ceil((scroller.clientHeight - top) / ROW) + 4)
      setRange((r) => (r[0] === from && r[1] === to ? r : [from, to]))
    }
    const schedule = () => {
      if (!raf) raf = requestAnimationFrame(calc)
    }
    calc()
    scroller.addEventListener('scroll', schedule, { passive: true })
    const ro = new ResizeObserver(schedule)
    ro.observe(scroller)
    return () => {
      scroller.removeEventListener('scroll', schedule)
      ro.disconnect()
      if (raf) cancelAnimationFrame(raf)
    }
  }, [list, count])
  return range
}

/** Only the rows in view exist; pages of 200 are fetched as they come into view, so any position in a list of tens of thousands is reachable. */
function VirtualList({ id, filter, total, first }: { id: number; filter: Filter; total: number; first?: OrganisePage }) {
  const { t } = useTranslation()
  const ref = useRef<HTMLUListElement>(null)
  const [from, to] = useVisibleRows(ref, total)
  const pages = new Set<number>([0])
  for (let p = Math.floor(from / PAGE); p <= Math.floor(Math.max(to - 1, 0) / PAGE); p++) pages.add(p)
  const wanted = [...pages].sort((a, b) => a - b)
  const results = useQueries({
    queries: wanted.map((p) => ({
      queryKey: ['organise', id, 'plan', filter, p],
      queryFn: () => api<OrganisePage>('GET', `/libraries/${id}/organise?filter=${filter}&limit=${PAGE}&cursor=${p * PAGE}`),
      initialData: p === 0 ? first : undefined,
      refetchOnWindowFocus: false,
      gcTime: 120_000,
    })),
  })
  const byPage = new Map<number, OrganiseItem[]>()
  wanted.forEach((p, i) => {
    const d = results[i].data
    if (d) byPage.set(p, d.items)
  })

  const rows = []
  for (let i = from; i < to; i++) {
    const it = byPage.get(Math.floor(i / PAGE))?.[i % PAGE]
    rows.push(it ? <Row key={it.book_id} item={it} index={i} /> : <Ghost key={`g${i}`} index={i} />)
  }
  return (
    <ul ref={ref} className="cv-vlist" style={{ height: total * ROW }} aria-label={t('organise.listLabel')} aria-rowcount={total}>
      {rows}
    </ul>
  )
}

const fmt = (f: string) => (f === 'kepub' ? 'KEPUB' : f.toUpperCase())

function Row({ item: r, index }: { item: OrganiseItem; index: number }) {
  const { t } = useTranslation()
  const style = { top: index * ROW }
  return (
    <li className={`cv-item ${r.kind}${index === 0 ? ' first' : ''}`} style={style} aria-posinset={index + 1}>
      <span className="cv-old cv-cut" title={r.from}>
        <bdi>{r.from}</bdi>
      </span>
      <span className="cv-new">
        <span className="cv-arrow" aria-hidden="true">
          →
        </span>
        <span className="cv-new-path cv-cut" title={r.to}>
          <bdi>{r.to}</bdi>
        </span>
      </span>
      <span className="cv-meta">
        {r.kind === 'rename' && <span className="chip">{t('organise.kind.rename')}</span>}
        {r.kind === 'convert' && (
          <span className="chip accent">
            {fmt(r.from_format)} → {fmt(r.to_format)}
          </span>
        )}
        {r.kind === 'conflict' && (
          <span className="chip warn">
            <AlertIcon />
            {t(`organise.reason.${r.conflict_reason ?? 'target_exists'}`)}
          </span>
        )}
      </span>
    </li>
  )
}

function Ghost({ index }: { index: number }) {
  return (
    <li className={`cv-item ghost${index === 0 ? ' first' : ''}`} style={{ top: index * ROW }} aria-hidden="true">
      <span className="cv-ghost-bar" />
      <span className="cv-ghost-bar" />
      <span className="cv-ghost-bar short" />
    </li>
  )
}
