import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { api, type Conversion, type ConversionPage, type Library } from '../api'
import { useAuth } from '../auth'
import { Select } from '../components/Select'
import { Cover } from '../components/shelf/Cover'
import { segStyle } from '../components/seg'
import { TickIcon } from '../components/icons'
import { useLoadMore } from '../components/useLoadMore'
import { BackButton } from './BackButton'
import { errorText } from '../lib/errors'
import { AlertIcon, RescanIcon, ShieldOkIcon } from '../components/libraryIcons'
import './libraries.css'
import './conversion.css'
import './conversions.css'
import { useBackClose } from '../components/useBackClose'

type Filter = 'all' | 'active' | 'failed' | 'done' | 'restored'
const FILTERS: Filter[] = ['all', 'active', 'failed', 'done', 'restored']
const fmt = (f: string) => (f === 'kepub' ? 'KEPUB' : f.toUpperCase())

/** SQLite-style timestamps ("2026-01-02 03:04:05") are UTC without a zone. */
const parseTime = (s: string) => new Date(/[zZ]|[+-]\d\d:?\d\d$/.test(s) ? s : s.replace(' ', 'T') + 'Z')
function relative(date: Date, at: number, lang: string): string {
  const secs = (date.getTime() - at) / 1000
  const rtf = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' })
  const mins = Math.round(secs / 60)
  if (Math.abs(secs) < 45) return rtf.format(0, 'second')
  if (Math.abs(mins) < 60) return rtf.format(mins, 'minute')
  const hours = Math.round(secs / 3600)
  if (Math.abs(hours) < 24) return rtf.format(hours, 'hour')
  const days = Math.round(secs / 86400)
  if (Math.abs(days) < 8) return rtf.format(days, 'day')
  return new Intl.DateTimeFormat(lang, { dateStyle: 'medium' }).format(date)
}

const PAGE = 50
/** The server filters by one or more statuses; "all" sends none. */
const statusParam = (f: Filter) => (f === 'all' ? '' : f === 'active' ? 'queued,running' : f)

/** Every conversion job with its state; failed ones can be retried, finished ones undone while the original is kept. Admins and librarians (their libraries). */
export default function Conversions() {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const [params, setParams] = useSearchParams()
  const filter = (FILTERS.includes(params.get('status') as Filter) ? params.get('status') : 'all') as Filter
  const library = params.get('library') ?? ''
  const [restoring, setRestoring] = useState<Conversion | null>(null)
  const [open, setOpen] = useState<number | null>(null)
  const admin = useAuth().data?.user?.role === 'admin'
  const set = (k: string, v: string) =>
    setParams((p) => {
      const n = new URLSearchParams(p)
      if (v && v !== 'all') n.set(k, v)
      else n.delete(k)
      return n
    }, { replace: true })

  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  const managed = (libs.data ?? []).filter((l) => l.mode === 'managed')
  const list = useInfiniteQuery({
    queryKey: ['conversions', filter, library],
    initialPageParam: 0,
    queryFn: ({ pageParam }) => {
      const q = new URLSearchParams({ limit: String(PAGE) })
      if (statusParam(filter)) q.set('status', statusParam(filter))
      if (library) q.set('library', library)
      if (pageParam) q.set('cursor', String(pageParam))
      return api<ConversionPage>('GET', `/conversions?${q}`)
    },
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    // Follow running jobs while the tab is in front; stop when nothing is queued or running.
    refetchInterval: (q) => {
      const c = q.state.data?.pages[0]?.counts
      return c && c.queued + c.running > 0 ? 4000 : false
    },
  })
  const sentinel = useLoadMore(() => void list.fetchNextPage(), !!list.hasNextPage && !list.isFetchingNextPage)
  const counts = list.data?.pages[0]?.counts
  const items = list.data?.pages.flatMap((p) => p.items) ?? []
  const at = list.dataUpdatedAt
  const lang = i18n.language
  const nameOf = (id: number) => libs.data?.find((l) => l.id === id)?.name ?? ''
  const refresh = () => qc.invalidateQueries({ queryKey: ['conversions'] })
  const retry = useMutation({ mutationFn: (id: number) => api('POST', `/conversions/${id}/retry`), onSettled: refresh })
  const retryAll = useMutation({
    mutationFn: () => api('POST', `/conversions/retry-failed${library ? `?library=${library}` : ''}`),
    onSettled: refresh,
  })
  const restore = useMutation({
    mutationFn: (id: number) => api('POST', `/conversions/${id}/restore`),
    onSuccess: () => setRestoring(null),
    onSettled: refresh,
  })

  const filterLabel = (f: Filter) => t(`conversions.filter.${f}`)
  const libOptions = [{ value: '', label: t('conversions.allLibraries') }, ...managed.map((l) => ({ value: String(l.id), label: l.name }))]
  const failed = counts?.failed ?? 0
  const active = (counts?.queued ?? 0) + (counts?.running ?? 0)

  return (
    <div className="admin-page lb-page cvh-page">
      <div className="page-head">
        <BackButton to={admin ? '/admin/libraries' : '/library'} label={t('conversions.back')} />
        <div className="page-head-text">
          <h1 className="page-title">{t('conversions.title')}</h1>
          <p className="page-meta lb-intro">{t('conversions.intro')}</p>
        </div>
        {failed > 0 && (
          <div className="page-actions">
            <button type="button" className="btn primary" disabled={retryAll.isPending} onClick={() => retryAll.mutate()}>
              <RescanIcon />
              {t('conversions.retryAll')}
            </button>
          </div>
        )}
      </div>

      {counts && (
        <div className="chips cv-sum cvh-sum">
          {active > 0 && <span className="chip accent">{t('conversions.sum.queued', { count: counts.queued })}</span>}
          {counts.running > 0 && <span className="chip accent">{t('conversions.sum.running', { count: counts.running })}</span>}
          {failed > 0 && (
            <span className="chip warn">
              <AlertIcon />
              {t('conversions.sum.failed', { count: failed })}
            </span>
          )}
          <span className="chip ok">
            <TickIcon size={13} />
            {t('conversions.sum.done', { count: counts.done })}
          </span>
          <span className="chip">{t('conversions.sum.restored', { count: counts.restored })}</span>
        </div>
      )}

      <div className="cvh-bar">
        <div className="seg cvh-seg" style={segStyle(5, FILTERS.indexOf(filter))} role="group" aria-label={t('conversions.filterLabel')}>
          {FILTERS.map((f) => (
            <button key={f} type="button" aria-pressed={filter === f} onClick={() => set('status', f)}>
              {filterLabel(f)}
            </button>
          ))}
        </div>
        <div className="cvh-sel-status">
          <Select size="form" value={filter} onChange={(v) => set('status', v)} options={FILTERS.map((f) => ({ value: f, label: filterLabel(f) }))} aria-label={t('conversions.filterLabel')} />
        </div>
        <div className="cvh-sel-lib">
          <Select size="form" value={library} onChange={(v) => set('library', v)} options={libOptions} aria-label={t('conversions.libraryLabel')} />
        </div>
      </div>

      {list.isError && <p className="error">{errorText(t, list.error)}</p>}
      {retryAll.isError && <p className="error">{errorText(t, retryAll.error)}</p>}
      {retry.isError && <p className="error">{errorText(t, retry.error)}</p>}
      {list.data && !list.isFetching && items.length === 0 && <div className="cv-empty cvh-empty">{t('conversions.empty')}</div>}
      {items.length > 0 && (
        <ul className="cvh-list" aria-label={t('conversions.title')}>
          {items.map((j) => (
            <Row
              key={j.id}
              job={j}
              at={at}
              lang={lang}
              library={nameOf(j.library_id)}
              open={open === j.id}
              onToggle={() => setOpen(open === j.id ? null : j.id)}
              onRetry={() => retry.mutate(j.id)}
              onRestore={() => setRestoring(j)}
              busy={retry.isPending && retry.variables === j.id}
            />
          ))}
        </ul>
      )}
      {list.hasNextPage && (
        <div ref={sentinel} className="cvh-more">
          <button type="button" className="btn" disabled={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
            {t('conversions.loadMore')}
          </button>
        </div>
      )}
      <ConfirmRestore
        job={restoring}
        busy={restore.isPending}
        error={restore.error}
        onCancel={() => setRestoring(null)}
        onConfirm={() => restoring && restore.mutate(restoring.id)}
      />
    </div>
  )
}

function Row({ job: j, at, lang, library, open, onToggle, onRetry, onRestore, busy }: { job: Conversion; at: number; lang: string; library: string; open: boolean; onToggle: () => void; onRetry: () => void; onRestore: () => void; busy: boolean }) {
  const { t } = useTranslation()
  const when = (s: string | null) => (s ? relative(parseTime(s), at, lang) : '')
  /** Under 45 s the relative time reads "now", which does not fit after "since" or "queued": use a phrase of its own. */
  const recent = (s: string | null) => !!s && Math.abs(parseTime(s).getTime() - at) < 45000
  const until = j.backup_until ? new Intl.DateTimeFormat(lang, { day: 'numeric', month: 'short' }).format(parseTime(j.backup_until)) : ''
  const sub = [j.series_title, j.number !== null && t('conversions.volume', { n: j.number })].filter(Boolean).join(' · ')
  const tone = { queued: 'accent', running: 'accent', done: 'ok', failed: 'warn', restored: '' }[j.status]
  const live = j.status === 'queued' || j.status === 'running'
  const tail = j.error.split('\n').slice(-8).join('\n')

  return (
    <li className={`cvh-item ${j.status}`}>
      <span className="cvh-cover" aria-hidden="true">
        <Cover src={j.cover_url} title={j.book_title} />
      </span>
      <div className="cvh-main">
        <b className="cvh-title">{j.book_title}</b>
        {sub && <span className="cvh-sub">{sub}</span>}
        <span className="cvh-meta">
          <span className="chip accent">{j.kind === 'cover' ? t('dupcover.jobChip') : `${fmt(j.source_format)} → ${fmt(j.target_format)}`}</span>
          <span className={`chip ${tone}`}>
            {j.status === 'failed' && <AlertIcon />}
            {j.status === 'done' && <TickIcon size={13} />}
            {t(`conversions.status.${j.status}`)}
          </span>
          <span className="cvh-lib">{library}</span>
          <span className="cvh-when">
            {j.status === 'running'
              ? recent(j.started_at)
                ? t('conversions.runningNow')
                : t('conversions.runningSince', { when: when(j.started_at) })
              : j.status === 'queued'
                ? recent(j.created_at)
                  ? t('conversions.queuedNow')
                  : t('conversions.queuedAt', { when: when(j.created_at) })
                : when(j.finished_at)}
          </span>
        </span>
        {live && (
          <span className={`lb-bar cvh-prog${j.status === 'running' ? ' run' : ''}`} role="progressbar" aria-label={t('conversions.status.running')}>
            <i />
          </span>
        )}
        {j.status === 'failed' && (
          <div className="cvh-fail">
            <p className="cvh-err">{t('conversions.failedText')} <span className="cvh-dim">{t('conversions.failedHint')}</span></p>
            {open && <pre className="cvh-log" tabIndex={0}>{tail}</pre>}
          </div>
        )}
        {j.status === 'done' && (
          <span className={`cvh-keep${j.can_restore ? '' : ' none'}`}>
            <ShieldOkIcon />
            {!j.can_restore ? t('conversions.noBackup') : until ? t('conversions.keptUntil', { date: until }) : t('conversions.keptForever')}
          </span>
        )}
        {j.status === 'restored' && <span className="cvh-keep none">{t('conversions.restoredNote')}</span>}
      </div>
      <div className="cvh-actions">
        {j.status === 'failed' && (
          <>
            <button type="button" className="btn" disabled={busy} onClick={onRetry}>
              <RescanIcon />
              {t('conversions.retry')}
            </button>
            <button type="button" className="btn" aria-expanded={open} onClick={onToggle}>
              {open ? t('conversions.hideDetails') : t('conversions.details')}
            </button>
          </>
        )}
        {j.status === 'done' && j.can_restore && (
          <button type="button" className="btn" onClick={onRestore}>
            <UndoIcon />
            {t('conversions.restore')}
          </button>
        )}
      </div>
    </li>
  )
}

function UndoIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M9 14L4 9l5-5" />
      <path d="M4 9h10a6 6 0 0 1 0 12h-3" />
    </svg>
  )
}

function ConfirmRestore({ job, busy, error, onCancel, onConfirm }: { job: Conversion | null; busy: boolean; error: unknown; onCancel: () => void; onConfirm: () => void }) {
  return <AnimatePresence>{job && <RestoreDialog key={job.id} job={job} busy={busy} error={error} onCancel={onCancel} onConfirm={onConfirm} />}</AnimatePresence>
}

function RestoreDialog({ job: j, busy, error, onCancel, onConfirm }: { job: Conversion; busy: boolean; error: unknown; onCancel: () => void; onConfirm: () => void }) {
  const { t } = useTranslation()
  const root = useRef<HTMLDivElement>(null)
  useBackClose(true, onCancel)
  const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onCancel()
  return (
    <motion.div className="lb-scrim" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.16 }} onMouseDown={(e) => e.target === e.currentTarget && onCancel()}>
      <motion.div
        ref={root}
        className="lb-confirm"
        role="alertdialog"
        aria-modal="true"
        aria-labelledby="cvh-restore-title"
        onKeyDown={onKey}
        initial={{ opacity: 0, y: 18, scale: 0.98 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 10, scale: 0.98 }}
        transition={{ duration: 0.22, ease: [0.2, 0.8, 0.2, 1] }}
      >
        <h2 id="cvh-restore-title">{t('conversions.restoreTitle')}</h2>
        <div className="lb-confirm-text">
          <div className="cvh-restore-book">
            <span className="cvh-cover" aria-hidden="true"><Cover src={j.cover_url} title={j.book_title} /></span>
            <span className="cvh-restore-names">
              <b>{j.book_title}</b>
              {j.kind === 'cover' ? (
                <span className="cvh-mono">{j.source_name}</span>
              ) : (
                <span className="cvh-mono">{j.source_name} <i>→</i> {j.source_name.replace(/\.[^.]+$/, '')}{j.target_format === 'kepub' ? '.kepub.epub' : `.${j.target_format}`}</span>
              )}
            </span>
          </div>
          <ul>
            <li>{t('conversions.restoreText')}</li>
            <li>{t('conversions.restoreNoRepeat')}</li>
          </ul>
          <div className="lb-keep">
            <ShieldOkIcon />
            <div>{t('conversions.restoreKeep')}</div>
          </div>
        </div>
        {error != null && <p className="error">{errorText(t, error)}</p>}
        <div className="lb-confirm-foot">
          <button type="button" className="btn" autoFocus onClick={onCancel}>
            {t('actions.cancel')}
          </button>
          <button type="button" className="btn primary" disabled={busy} onClick={onConfirm}>
            <UndoIcon />
            {t('conversions.restoreConfirm')}
          </button>
        </div>
      </motion.div>
    </motion.div>
  )
}
