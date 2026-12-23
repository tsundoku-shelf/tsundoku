import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useCallback, useEffect, useRef, useState, type CSSProperties, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, type Library, type MediaKind } from '../api'
import { ConvertIcon, PencilIcon, TickIcon } from '../components/icons'
import { errorText } from '../lib/errors'
import { LibrarySheet } from './LibrarySheet'
import { OrganiseSheet } from './OrganiseSheet'
import { AlertIcon, FolderIcon, KindIcon, ModeIcon, RescanIcon, ShieldOkIcon, TrashIcon } from '../components/libraryIcons'
import './conversions.css'
import { LoadError } from '../components/LoadError'
import { DuplicateCoverSheet } from '../components/DuplicateCovers'
import '../components/duplicatecovers.css'
import { useBackClose } from '../components/useBackClose'

/** Admin page: create, edit, scan and remove libraries. */
export default function Libraries() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const libs = useQuery({
    queryKey: ['libraries'],
    queryFn: () => api<Library[]>('GET', '/libraries'),
    // While a scan runs, follow its progress once a second.
    refetchInterval: (q) => (q.state.data?.some((l) => l.scan?.running || l.organise?.running || l.duplicate_covers?.status.running) ? 1000 : q.state.data?.some((l) => l.conversions && l.conversions.queued + l.conversions.running > 0) ? 5000 : false),
  })
  const [editing, setEditing] = useState<Library | 'new' | null>(null)
  const [organising, setOrganising] = useState<Library | null>(null)
  const [dupOf, setDupOf] = useState<Library | null>(null)
  const [removing, setRemoving] = useState<Library | null>(null)
  const [toast, setToast] = useState('')
  const timer = useRef<number>(undefined)
  const flash = useCallback((text: string) => {
    window.clearTimeout(timer.current)
    setToast(text)
    timer.current = window.setTimeout(() => setToast(''), 3200)
  }, [])
  useEffect(() => () => window.clearTimeout(timer.current), [])

  const scan = useMutation({
    mutationFn: (id: number) => api('POST', `/libraries/${id}/scan`),
    onSettled: () => qc.invalidateQueries({ queryKey: ['libraries'] }),
  })
  const list = libs.data ?? []

  return (
    <div className="admin-page wide lb-page">
      <div className="page-head">
        <div className="page-head-text">
          <h1 className="page-title">{t('libraries.title')}</h1>
          <p className="page-meta lb-intro">{t('libraries.intro')}</p>
        </div>
        <div className="page-actions">
          <Link to="/conversions" className="btn cvh-open">
            <ConvertIcon size={16} />
            {t('conversions.open')}
          </Link>
          <button type="button" className="btn primary" onClick={() => setEditing('new')}>
            <PlusIcon />
            {t('libraries.create')}
          </button>
        </div>
      </div>
      {libs.isError && <LoadError onRetry={() => void libs.refetch()} />}
      {scan.isError && <p className="error">{errorText(t, scan.error)}</p>}

      {libs.data && list.length > 0 && (
        <div className="lb-list">
          {list.map((l, i) => (
            <LibraryCard key={l.id} library={l} index={i} at={libs.dataUpdatedAt} onScan={() => scan.mutate(l.id)} onEdit={() => setEditing(l)} onOrganise={() => setOrganising(l)} onDuplicates={() => setDupOf(l)} />
          ))}
        </div>
      )}

      {libs.data && list.length === 0 && (
        <section className="card lb-empty" aria-label={t('libraries.emptyTitle')}>
          <div className="lb-empty-shelf" aria-hidden="true">
            <ShelfArt kind="book" size={1.5} />
          </div>
          <h2>{t('libraries.emptyTitle')}</h2>
          <p>{t('libraries.emptyText')}</p>
          <button type="button" className="btn primary" onClick={() => setEditing('new')}>
            <PlusIcon />
            {t('libraries.createFirst')}
          </button>
        </section>
      )}

      {editing && (
        <LibrarySheet
          key={editing === 'new' ? 'new' : editing.id}
          library={editing === 'new' ? null : editing}
          libraries={list}
          onClose={() => setEditing(null)}
          onDone={(text) => {
            setEditing(null)
            flash(text)
          }}
          onRemove={(l) => setRemoving(l)}
        />
      )}
      {dupOf && <DuplicateCoverSheet key={dupOf.id} library={list.find((l) => l.id === dupOf.id) ?? dupOf} onClose={() => setDupOf(null)} />}
      {organising && <OrganiseSheet key={organising.id} library={list.find((l) => l.id === organising.id) ?? organising} onClose={() => setOrganising(null)} />}
      <ConfirmRemove
        library={removing}
        onCancel={() => setRemoving(null)}
        onDone={(name) => {
          setRemoving(null)
          setEditing(null)
          flash(t('libraries.toast.removed', { name }))
        }}
      />
      {createPortal(
        <AnimatePresence>
          {toast && (
            <motion.div
              key="toast"
              className="lb-toast"
              role="status"
              initial={{ opacity: 0, y: 14 }}
              animate={{ opacity: 1, y: 0 }}
              exit={{ opacity: 0, y: 8 }}
              transition={{ duration: 0.22, ease: [0.2, 0.8, 0.2, 1] }}
            >
              <TickIcon size={16} />
              {toast}
            </motion.div>
          )}
        </AnimatePresence>,
        document.body,
      )}
    </div>
  )
}

function PlusIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M12 5v14M5 12h14" />
    </svg>
  )
}

/** SQLite-style timestamps ("2026-01-02 03:04:05") are UTC without a zone. */
function parseTime(s: string): Date {
  return new Date(/[zZ]|[+-]\d\d:?\d\d$/.test(s) ? s : s.replace(' ', 'T') + 'Z')
}

function relative(date: Date, at: number, lang: string, justNow: string): string {
  const secs = (date.getTime() - at) / 1000
  if (Math.abs(secs) < 45) return justNow
  const rtf = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' })
  const mins = Math.round(secs / 60)
  if (Math.abs(mins) < 60) return rtf.format(mins, 'minute')
  const hours = Math.round(secs / 3600)
  if (Math.abs(hours) < 24) return rtf.format(hours, 'hour')
  const days = Math.round(secs / 86400)
  if (Math.abs(days) < 8) return rtf.format(days, 'day')
  return new Intl.DateTimeFormat(lang, { dateStyle: 'medium' }).format(date)
}

function OrganiseIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M4 7h16M4 12h10M4 17h6M17 14l3 3-3 3" />
    </svg>
  )
}

function LibraryCard({ library: l, index, at, onScan, onEdit, onOrganise, onDuplicates }: { library: Library; index: number; at: number; onScan: () => void; onEdit: () => void; onOrganise: () => void; onDuplicates: () => void }) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const dup = l.duplicate_covers
  const checkDup = useMutation({
    mutationFn: () => api('POST', `/libraries/${l.id}/duplicate-covers/check`),
    onSettled: () => qc.invalidateQueries({ queryKey: ['libraries'] }),
  })
  const scan = l.scan
  const running = !!scan?.running
  const phase = scan?.progress.phase
  const reading = !!scan && phase === 'reading' && scan.progress.total > 0
  const pct = !scan ? 0 : reading ? Math.round((scan.progress.done / scan.progress.total) * 100) : phase === 'cleanup' || phase === 'metadata' ? 100 : 0
  const paths = l.paths && l.paths.length > 0 ? l.paths : l.root_path ? [l.root_path] : []
  const finished = scan?.finished_at ? new Date(scan.finished_at).getTime() : 0
  const added = !running && scan?.result && finished > at - 10 * 60 * 1000 ? scan.result.added : 0
  const org = l.organise
  const orgRunning = !!org?.running
  const orgPct = org && org.total > 0 ? Math.min(100, Math.round((org.done / org.total) * 100)) : 0
  const style = { '--lb-delay': `${Math.min(index, 6) * 70}ms` } as CSSProperties

  return (
    <section className="card lb-lib" aria-label={l.name} style={style}>
      <ShelfArt kind={l.kind} />
      <div className="lb-main">
        <h2 className="lb-name">
          {l.name}
          {running && <span className="chip accent">{t('libraries.scan.running')}</span>}
          {orgRunning && !running && <span className="chip accent">{t('libraries.organising')}</span>}
        </h2>
        <div className="lb-meta">
          <span>
            <KindIcon kind={l.kind} />
            {t(`kinds.${l.kind}`)}
          </span>
          <span>
            <ModeIcon managed={l.mode === 'managed'} />
            {t(`libraries.mode.${l.mode === 'managed' ? 'managed' : 'readonly'}`)}
          </span>
          <span>
            {t(`libraries.groups.${l.kind}`, { count: l.series_count })} · {t(`libraries.units.${l.kind}`, { count: l.book_count })}
          </span>
          {l.mode === 'managed' && l.target_format && <span>{t('libraries.formatLabel', { format: l.target_format.toUpperCase() })}</span>}
        </div>
        {l.mode === 'managed' && l.conversions && (l.conversions.failed > 0 || l.conversions.queued + l.conversions.running > 0) && (
          <div className="cvh-lines">
            {l.conversions.failed > 0 && (
              <Link to={`/conversions?library=${l.id}&status=failed`} className="chip warn">
                <AlertIcon />
                {t('conversions.card.failed', { count: l.conversions.failed })}
              </Link>
            )}
            {l.conversions.queued + l.conversions.running > 0 && (
              <Link to={`/conversions?library=${l.id}&status=active`} className="chip accent">
                {t('conversions.card.queued', { count: l.conversions.queued + l.conversions.running })}
              </Link>
            )}
          </div>
        )}
        {dup && (dup.flagged > 0 || dup.unchecked > 0 || dup.status.running) && (
          <div className="dc-line">
            {dup.status.running ? (
              <span className="chip accent">
                {t(dup.status.task === 'remove' ? 'dupcover.running' : 'dupcover.checking', { done: dup.status.done, total: dup.status.total })}
              </span>
            ) : (
              <>
                {dup.flagged > 0 && <span className="chip warn">{t('dupcover.card', { count: dup.flagged })}</span>}
                {dup.flagged > 0 && (
                  <button type="button" className="btn" onClick={onDuplicates}>
                    {l.mode === 'managed' ? t('dupcover.remove') : t('dupcover.show')}
                  </button>
                )}
                {dup.unchecked > 0 && (
                  <button type="button" className="btn" disabled={checkDup.isPending} onClick={() => checkDup.mutate()}>
                    {t('dupcover.check')}
                  </button>
                )}
              </>
            )}
          </div>
        )}
        <div className="lb-paths">
          {paths.map((p) => (
            <code key={p} className="lb-path" title={p}>
              <FolderIcon size={13} />
              <span className="lb-cut">
                <bdi>{p}</bdi>
              </span>
            </code>
          ))}
        </div>
      </div>
      <div className="lb-side">
        <div className="lb-scan" aria-live="off">
          {orgRunning && !running ? (
            <>
              <span>{t('organise.progress', { done: org!.done, total: org!.total })}</span>
              <span className="lb-bar" role="progressbar" aria-valuenow={orgPct} aria-valuemin={0} aria-valuemax={100} aria-label={t('organise.progressLabel')}>
                <i style={{ width: `${orgPct}%` }} />
              </span>
            </>
          ) : running ? (
            <>
              <span>{reading ? t('libraries.scan.reading', { done: scan?.progress.done, total: scan?.progress.total }) : t(`libraries.scan.${phase === 'cleanup' || phase === 'metadata' ? phase : 'walking'}`)}</span>
              <span className="lb-bar" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label={t('libraries.scan.progress')}>
                <i style={{ width: `${pct}%` }} />
              </span>
            </>
          ) : (
            <>
              {scan?.error ? (
                <span className="lb-failed">{t('libraries.scan.failed', { error: scan.error })}</span>
              ) : (
                <span>{l.last_scan_at ? t('libraries.scan.last', { when: relative(parseTime(l.last_scan_at), at, i18n.language, t('libraries.scan.now')) }) : t('libraries.scan.never')}</span>
              )}
              {added > 0 && <span className="lb-new">{t('libraries.scan.added', { count: added })}</span>}
            </>
          )}
        </div>
        <div className={`row-actions${l.mode === 'managed' ? ' three' : ''}`}>
          <button type="button" className="btn" disabled={running} onClick={onScan}>
            <RescanIcon spin={running} />
            {t('libraries.scan.button')}
          </button>
          <button type="button" className="btn" onClick={onEdit} aria-label={`${t('libraries.edit')}: ${l.name}`}>
            <PencilIcon />
            {t('libraries.edit')}
          </button>
          {l.mode === 'managed' && (
            <button type="button" className="btn" onClick={onOrganise} aria-label={`${t('libraries.organise')}: ${l.name}`}>
              <OrganiseIcon />
              {t('libraries.organise')}
            </button>
          )}
        </div>
      </div>
    </section>
  )
}

const SPINES = [
  [12, 52],
  [10, 60],
  [14, 48],
  [11, 56],
]
const LEAN = 12
const ISSUES = [
  [66, 0],
  [62, 3],
  [64, -2],
  [58, 2],
  [60, -1],
]

/**
 * A small shelf picture per kind. Book: four spines, the last one leans on its neighbour. Manga:
 * five equal volumes. Comic: a flat pile. Colours come from the theme's spine tokens. On hover one
 * piece moves (see libraries.css).
 */
export function ShelfArt({ kind, size = 1 }: { kind: MediaKind; size?: number }) {
  const sp = (n: number) => ({ '--c': `var(--spine-${n}-bg)`, '--f': `var(--spine-${n}-fg)` })
  return (
    <div className={`lb-art ${kind}`} aria-hidden="true" style={{ '--s': size } as CSSProperties}>
      {kind === 'book' &&
        SPINES.map(([w, h], i) => (
          <span
            key={i}
            className={i === 3 ? 'lb-sp lean' : 'lb-sp'}
            style={{ ...sp(i + 1), width: w, height: h, marginLeft: i === 3 ? Math.round(h * Math.sin((LEAN * Math.PI) / 180)) : undefined } as CSSProperties}
          />
        ))}
      {kind === 'manga' &&
        [0, 1, 2, 3, 4].map((i) => <span key={i} className="lb-sp lb-vol" style={sp(i < 3 ? 5 : 7) as CSSProperties} />)}
      {kind === 'comic' && (
        <div className="lb-pile">
          {ISSUES.map(([w, dx], i) => (
            <span key={i} className="lb-issue" style={{ ...sp(i + 1), width: w, '--dx': `${dx}px` } as CSSProperties} />
          ))}
        </div>
      )}
    </div>
  )
}

/** The confirmation before a library is removed (role alertdialog, above the edit sheet). */
function ConfirmRemove({ library, onCancel, onDone }: { library: Library | null; onCancel: () => void; onDone: (name: string) => void }) {
  return createPortal(<AnimatePresence>{library && <ConfirmPanel key={library.id} library={library} onCancel={onCancel} onDone={onDone} />}</AnimatePresence>, document.body)
}

function ConfirmPanel({ library: l, onCancel, onDone }: { library: Library; onCancel: () => void; onDone: (name: string) => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const root = useRef<HTMLDivElement>(null)
  const cancel = useRef<HTMLButtonElement>(null)
  useBackClose(true, onCancel)
  const remove = useMutation({
    mutationFn: () => api('DELETE', `/libraries/${l.id}`),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['libraries'] })
      qc.invalidateQueries({ queryKey: ['users'] })
      onDone(l.name)
    },
  })
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null
    cancel.current?.focus()
    return () => before?.focus?.()
  }, [])
  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.stopPropagation()
      onCancel()
      return
    }
    if (e.key !== 'Tab' || !root.current) return
    const items = [...root.current.querySelectorAll<HTMLElement>('button:not(:disabled)')]
    const first = items[0]
    const last = items[items.length - 1]
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }
  const counts = t('libraries.and', { a: t(`libraries.groups.${l.kind}`, { count: l.series_count }), b: t(`libraries.units.${l.kind}`, { count: l.book_count }) })

  return (
    <motion.div
      className="lb-scrim"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.16 }}
      onMouseDown={(e) => e.target === e.currentTarget && onCancel()}
    >
      <motion.div
        ref={root}
        className="lb-confirm"
        role="alertdialog"
        aria-modal="true"
        aria-labelledby="lb-confirm-title"
        aria-describedby="lb-confirm-text"
        onKeyDown={onKey}
        initial={{ opacity: 0, y: 18, scale: 0.98 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 10, scale: 0.98 }}
        transition={{ duration: 0.22, ease: [0.2, 0.8, 0.2, 1] }}
      >
        <h2 id="lb-confirm-title">{t('libraries.deleteTitle', { name: l.name })}</h2>
        <div id="lb-confirm-text" className="lb-confirm-text">
          <ul>
            <li>{t('libraries.deleteGone', { counts })}</li>
            <li>{t('libraries.deleteLost')}</li>
          </ul>
          <div className="lb-keep">
            <ShieldOkIcon />
            <div>{t('libraries.deleteKeep')}</div>
          </div>
        </div>
        {remove.isError && <p className="error">{errorText(t, remove.error)}</p>}
        <div className="lb-confirm-foot">
          <button ref={cancel} type="button" className="btn" onClick={onCancel}>
            {t('actions.cancel')}
          </button>
          <button type="button" className="btn primary danger" disabled={remove.isPending} onClick={() => remove.mutate()}>
            <TrashIcon />
            {t('libraries.deleteConfirm')}
          </button>
        </div>
      </motion.div>
    </motion.div>
  )
}
