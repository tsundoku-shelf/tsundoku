import { useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { memo, useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type FormEvent, type ReactNode, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { Link, useNavigationType } from 'react-router'
import { api, ApiError } from '../../api/client'
import { errorText } from '../../lib/errors'
import { formatRelease, missingVolumesKey, requestsKey, volumesKey, watchedKey, type MissingSeries, type MissingVolumes } from '../../api/requests'
import { ActionMenu } from '../ActionMenu'
import { AuthorLink } from '../authors/AuthorLink'
import { displayName } from '../authors/authors'
import { CheckIcon, CloseIcon, DownloadIcon, PencilIcon, SearchIcon } from '../icons'
import { LoadError } from '../LoadError'
import { Notice } from '../Notice'
import { Select } from '../Select'
import { Cover } from '../shelf/Cover'
import { slotLabel, volumeNumber } from '../shelf/entries'
import { recallAnchor, rememberAnchor } from '../shelf/scrollMemory'
import { VolumesDialog } from '../volumes/VolumesDialog'
import { MISSING_SORTS, skippedNumbers, sortSeries, stripCells, volumeRanges, type CellState, type MissingSort } from './list'
import { scopeSearch, type MissingScope } from './query'
import './missing.css'

/** Volumes of one series, and series of unknown length, shown before "show all". */
const FIRST = 100

const MAX_TOTAL = 1000

/** After a lookup the list is asked again this often, for this long. */
const POLL_EVERY = 15_000
const POLL_FOR = 180_000

// Kept while a series page is open, so back returns to the same order, with the same lists open.
let lastSort: MissingSort = 'title'
const openSeries = new Set<number>()
const showingAll = new Set<number>()
const showingAllUnknown = new Set<string>()

/** A message outside the rows, as the row it is about may move or disappear. */
type Message = { id: number; text: string; undo?: number }
type Tell = (text: string, undo?: number) => void

const formatNumber = (n: number) => volumeNumber(n)!

/**
 * Back from a series page: put the list where it was. Rows off screen only have an estimated height
 * (content-visibility), so the position is that of the first row in view, not a number of pixels.
 */
function useListPosition(list: RefObject<HTMLDivElement | null>, restoreKey: string, ready: boolean) {
  const nav = useNavigationType()
  const restored = useRef(false)
  useLayoutEffect(() => {
    if (restored.current || !ready) return
    restored.current = true
    const anchor = nav === 'POP' ? recallAnchor(restoreKey) : undefined
    const row = anchor && list.current?.querySelector<HTMLElement>(`[data-series="${anchor.id}"]`)
    if (!row) return
    const place = () => {
      const off = row.getBoundingClientRect().top - anchor.top
      if (Math.abs(off) > 1) window.scrollBy({ top: off, behavior: 'instant' })
    }
    // The rows around it get their real height in the next frames and shift the page; put it back until the user acts.
    let frame = 0
    let n = 0
    const events = ['wheel', 'touchstart', 'pointerdown', 'keydown'] as const
    const stop = () => {
      cancelAnimationFrame(frame)
      for (const e of events) window.removeEventListener(e, stop)
    }
    const again = () => {
      place()
      if (++n < 10) frame = requestAnimationFrame(again)
      else stop()
    }
    for (const e of events) window.addEventListener(e, stop, { passive: true })
    place()
    frame = requestAnimationFrame(again)
  }, [ready, nav, restoreKey, list])
  // Remembered while scrolling, not read on unmount: by then the page may already be shorter and have clamped it.
  useLayoutEffect(() => {
    const save = () => {
      // The rows of all sections, top to bottom.
      const rows = list.current?.getElementsByClassName('mv-item')
      if (!rows?.length) return
      // Binary search for the first row that ends below the top of the window.
      let lo = 0
      let hi = rows.length - 1
      while (lo < hi) {
        const mid = (lo + hi) >> 1
        if (rows[mid].getBoundingClientRect().bottom > 0) hi = mid
        else lo = mid + 1
      }
      const row = rows[lo] as HTMLElement
      rememberAnchor(restoreKey, { id: row.dataset.series!, top: row.getBoundingClientRect().top })
    }
    window.addEventListener('scroll', save, { passive: true })
    return () => window.removeEventListener('scroll', save)
  }, [restoreKey, list])
}

/** What a saved number of volumes or a changed "complete" mark touches. */
const invalidateSeries = (qc: QueryClient, seriesId: number) =>
  Promise.all([['series'], ['book'], ['library'], ['libraries'], volumesKey(seriesId), watchedKey, missingVolumesKey].map((queryKey) => qc.invalidateQueries({ queryKey })))

type Props = { data?: MissingVolumes; failed: boolean; onRetry: () => void; restoreKey: string; scope: MissingScope }

/** The series with missing volumes, those with everything requested and those of unknown length. */
export function MissingView({ data, failed, onRetry, restoreKey, scope }: Props) {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const qc = useQueryClient()
  const [sort, setSortState] = useState(lastSort)
  const setSort = (s: MissingSort) => setSortState((lastSort = s))
  const groups = useMemo(() => {
    const items = data?.items ?? []
    const missing = items.filter((s) => !s.unknown && s.missing.length > 0)
    return { missing, requested: items.filter((s) => !s.unknown && s.missing.length === 0), unknown: items.filter((s) => s.unknown) }
  }, [data])
  const missing = useMemo(() => sortSeries(groups.missing, sort, lang), [groups, sort, lang])
  const root = useRef<HTMLDivElement>(null)
  useListPosition(root, restoreKey, (data?.items.length ?? 0) > 0)

  const [allUnknown, setAllUnknown] = useState<string | null>(null)
  const showAll = allUnknown === restoreKey || showingAllUnknown.has(restoreKey)

  const [message, setMessage] = useState<Message | null>(null)
  const tell = useCallback<Tell>((text, undo) => setMessage((m) => ({ id: (m?.id ?? 0) + 1, text, undo })), [])
  const closeMessage = useCallback(() => setMessage(null), [])

  const [poll, setPoll] = useState(0)
  const watch = useCallback(() => setPoll((n) => n + 1), [])
  useEffect(() => {
    if (!poll) return
    const every = setInterval(() => void qc.invalidateQueries({ queryKey: missingVolumesKey }), POLL_EVERY)
    const end = setTimeout(() => clearInterval(every), POLL_FOR + 500)
    return () => {
      clearInterval(every)
      clearTimeout(end)
    }
  }, [poll, qc])

  const [editing, setEditing] = useState<MissingSeries | null>(null)

  if (!data) return failed ? <LoadError onRetry={onRetry} /> : <div className="shelf-skeleton" aria-busy />

  const row = (s: MissingSeries) => <SeriesRow key={s.series_id} series={s} tell={tell} watch={watch} editVolumes={setEditing} />
  const sum = (items: MissingSeries[], count: number) => t('missing.sum', { count, series: t('library.series', { count: items.length }) })
  return (
    <div className="mv" ref={root}>
      {data.items.length === 0 && <Notice title={t('missing.emptyTitle')}>{t('missing.emptyBody')}</Notice>}
      {missing.length > 0 && (
        <Section title={t('missing.missingTitle')} sub={sum(missing, missing.reduce((n, s) => n + s.missing.length, 0))} end={
          <>
            <ul className="mv-legend">
              <li><b className="mv-cell shelf" aria-hidden="true" />{t('missing.legendShelf')}</li>
              <li><b className="mv-cell missing" aria-hidden="true" />{t('missing.legendMissing')}</li>
              <li><b className="mv-cell requested" aria-hidden="true" />{t('missing.legendRequested')}</li>
            </ul>
            <Select
              size="form"
              className="mv-sort"
              value={sort}
              onChange={(v) => setSort(v as MissingSort)}
              options={MISSING_SORTS.map((s) => ({ value: s, label: t(`missing.sort${s === 'title' ? 'Title' : s === 'most' ? 'Most' : 'Almost'}`) }))}
              aria-label={t('missing.sortLabel')}
            />
          </>
        }>
          {missing.map(row)}
        </Section>
      )}
      {groups.requested.length > 0 && (
        <Section title={t('missing.requestedTitle')} sub={sum(groups.requested, groups.requested.reduce((n, s) => n + s.requested.length, 0))}>
          {groups.requested.map(row)}
        </Section>
      )}
      {groups.unknown.length > 0 && (
        <Section
          title={t('missing.unknownTitle')}
          sub={
            <>
              <span className="mv-wide">{t('missing.unknownSum', { count: groups.unknown.length })}</span>
              <span className="mv-narrow">{groups.unknown.length}</span>
            </>
          }
          end={<LookupAll key={restoreKey} scope={scope} watch={watch} />}
          more={
            !showAll && groups.unknown.length > FIRST && (
              <button type="button" className="btn mv-more" onClick={() => {
                showingAllUnknown.add(restoreKey)
                setAllUnknown(restoreKey)
              }}>
                {t('missing.showAll', { n: groups.unknown.length })}
              </button>
            )
          }
        >
          {(showAll ? groups.unknown : groups.unknown.slice(0, FIRST)).map(row)}
        </Section>
      )}
      <Toast message={message} tell={tell} onClose={closeMessage} />
      {editing && <VolumesDialog seriesId={editing.series_id} title={editing.title} author={editing.author} onClose={() => setEditing(null)} />}
    </div>
  )
}

function Section({ title, sub, end, more, children }: { title: string; sub: ReactNode; end?: ReactNode; more?: ReactNode; children: ReactNode }) {
  const id = useId()
  return (
    <section className="mv-section" aria-labelledby={id}>
      <div className="mv-head">
        <h2 id={id}>{title}</h2>
        <span className="mv-sub">{sub}</span>
        {end && <div className="mv-head-end">{end}</div>}
      </div>
      <ul className="card mv-list">{children}</ul>
      {more}
    </section>
  )
}

/** Queues a metadata lookup for all series of unknown length in view. */
function LookupAll({ scope, watch }: { scope: MissingScope; watch: () => void }) {
  const { t } = useTranslation()
  const lookup = useMutation({
    mutationFn: () => api<{ queued: number }>('POST', `/missing-volumes/refresh${scopeSearch(scope)}`),
    onSuccess: watch,
  })
  return (
    <>
      <button type="button" className="btn mv-lookup" disabled={lookup.isPending} onClick={() => lookup.mutate()}>
        <SearchIcon />
        <span className="mv-wide">{t('missing.search')}</span>
        <span className="mv-narrow">{t('missing.searchShort')}</span>
      </button>
      <p className="mv-lookup-status" role="status">
        {lookup.isError && <span className="error">{lookup.error instanceof ApiError && lookup.error.status === 409 ? t('missing.noProvider') : errorText(t, lookup.error)}</span>}
        {lookup.isSuccess && <span>{lookup.data.queued > 0 ? t('missing.searching', { count: lookup.data.queued }) : t('missing.searchNone')}</span>}
      </p>
    </>
  )
}

/** The message after an action whose row may be gone, with Undo for "mark as complete". */
function Toast({ message, tell, onClose }: { message: Message | null; tell: Tell; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const box = useRef<HTMLDivElement>(null)
  const undo = useMutation({
    mutationFn: (id: number) => api('PUT', `/series/${id}/complete`, { on: false }),
    onSuccess: (_, id) => {
      onClose()
      return invalidateSeries(qc, id)
    },
    onError: (_, id) => tell(t('quickRead.undoFailed'), id),
  })
  useEffect(() => {
    if (!message) return
    // The focus would be lost with the row.
    box.current?.querySelector('button')?.focus({ preventScroll: true })
    if (message.undo !== undefined) return
    const timer = setTimeout(onClose, 10_000)
    return () => clearTimeout(timer)
  }, [message, onClose])
  // In the body, so no transformed ancestor holds it in place; the live region is there before its text.
  return createPortal(
    <div className="mv-toast" role="status" ref={box}>
      {message && (
        <div className="mv-toast-box">
          <span>{message.text}</span>
          {message.undo !== undefined && (
            <button type="button" disabled={undo.isPending} onClick={() => undo.mutate(message.undo!)}>
              {t('quickRead.undo')}
            </button>
          )}
          <button type="button" aria-label={t('actions.close')} onClick={onClose}>
            <CloseIcon />
          </button>
        </div>
      )}
    </div>,
    document.body,
  )
}

/** One cell per volume; the facts next to it say the same in words. */
function Strip({ cells, open }: { cells: CellState[]; open: boolean }) {
  return (
    <span className={`mv-strip${cells.length > 60 ? ' dense' : cells.length > 24 ? ' many' : ''}`} aria-hidden="true">
      {cells.map((state, i) => (
        <b key={i} className={`mv-cell ${state}`} />
      ))}
      {open && (
        <>
          <i className="mv-fade" />
          <em>?</em>
        </>
      )}
    </span>
  )
}

function ClockIcon() {
  return (
    <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5l3 2" />
    </svg>
  )
}

function Chevron() {
  return (
    <svg className="mv-chevron" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M6 9l6 6 6-6" />
    </svg>
  )
}

type RowProps = { series: MissingSeries; tell: Tell; watch: () => void; editVolumes: (s: MissingSeries) => void }

const SeriesRow = memo(function SeriesRow({ series: s, tell, watch, editVolumes }: RowProps) {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const qc = useQueryClient()
  const panel = useId()
  const [open, setOpenState] = useState(() => openSeries.has(s.series_id))
  const setOpen = (o: boolean) => {
    if (o) openSeries.add(s.series_id)
    else openSeries.delete(s.series_id)
    setOpenState(o)
  }
  const [all, setAll] = useState(() => showingAll.has(s.series_id))
  const request = useMutation({
    mutationFn: (numbers?: number[]) => api<{ created: unknown[] }>('POST', `/series/${s.series_id}/request-missing`, numbers ? { numbers } : {}),
    onSuccess: (res, numbers) => {
      // With nothing left to request the row moves to another section and takes its status line with it.
      if (res.created.length > 0 && s.missing.length > 0 && (numbers ?? s.missing).length >= s.missing.length) {
        tell(t('missing.forTitle', { title: s.title, text: t('req.vol.requestedDone', { count: res.created.length }) }))
      }
    },
    // Returned, so the buttons stay disabled until the list is up to date.
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: missingVolumesKey }),
        qc.invalidateQueries({ queryKey: volumesKey(s.series_id) }),
        qc.invalidateQueries({ queryKey: requestsKey }),
      ]),
  })
  const lookup = useMutation({
    mutationFn: () => api('POST', `/series/${s.series_id}/metadata/refresh`),
    onSuccess: watch,
  })
  const complete = useMutation({
    mutationFn: () => api('PUT', `/series/${s.series_id}/complete`, { on: true }),
    onSuccess: () => {
      tell(t('missing.marked', { title: s.title }), s.series_id)
      return invalidateSeries(qc, s.series_id)
    },
  })

  // The number of volumes, entered by hand.
  const [entering, setEntering] = useState(false)
  const [value, setValue] = useState('')
  const [invalid, setInvalid] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const enterButton = useRef<HTMLButtonElement>(null)
  const giveBackFocus = useRef(false)
  const save = useMutation({
    mutationFn: (total: number) => api('PUT', `/series/${s.series_id}/volumes`, { total, volumes: [], removed: [] }),
    onSuccess: (_, total) => {
      setEntering(false)
      tell(t('missing.saved', { count: total, title: s.title }))
      return invalidateSeries(qc, s.series_id)
    },
  })
  useEffect(() => {
    if (entering) input.current?.focus()
    else if (giveBackFocus.current) {
      giveBackFocus.current = false
      enterButton.current?.focus()
    }
  }, [entering])
  const startEntering = () => {
    setValue('')
    setInvalid(false)
    save.reset()
    setEntering(true)
  }
  const cancelEntering = () => {
    giveBackFocus.current = true
    save.reset()
    setInvalid(false)
    setEntering(false)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const n = Number(value.trim())
    const ok = /^\d+$/.test(value.trim()) && n >= 1 && n <= MAX_TOTAL
    setInvalid(!ok)
    if (ok && !save.isPending) save.mutate(n)
    else input.current?.focus()
  }

  const requested = useMemo(() => s.requested.map((r) => r.number), [s.requested])
  const skipped = useMemo(() => (s.unknown ? skippedNumbers(s.shelf, requested) : []), [s.unknown, s.shelf, requested])
  const cells = useMemo(() => stripCells({ shelf: s.shelf, missing: s.missing, requested, skipped }), [s.shelf, s.missing, requested, skipped])
  const volumes = useMemo(() => {
    if (!open) return []
    const byNumber = new Map(s.requested.map((r) => [r.number, r]))
    return [...new Set([...s.missing, ...byNumber.keys()])].sort((a, b) => a - b).map((number) => ({ number, request: byNumber.get(number) }))
  }, [open, s.missing, s.requested])

  const total = s.expected ?? s.total
  const have = s.unknown || total === null ? t('missing.count', { count: s.have }) : t('req.vol.haveNum', { have: s.have, total })
  const narrowHave = !s.unknown && <span className="mv-narrow mv-of"> · {have}</span>
  const nextDate = s.next ? formatRelease(s.next.date, lang) : ''
  const states = new Set(s.requested.map((r) => slotLabel({ kind: 'requested', number: r.number, status: r.status, progress: r.progress }, t, lang)))
  const done = request.isSuccess ? request.data.created.length : 0
  const requestLabel = s.missing.length > 1 ? t('missing.requestN', { n: s.missing.length }) : t('missing.request')
  const volumesLabel = t('missing.volumes', { title: s.title })
  const requestedText = requested.length > 0 && (
    <>
      <ClockIcon />
      <span>
        {t('missing.requestedList', { list: volumeRanges(requested, formatNumber) })}
        {s.missing.length === 0 && narrowHave}
      </span>
    </>
  )
  const error = request.error ?? lookup.error ?? complete.error ?? save.error

  return (
    <li className="mv-item" data-series={s.series_id}>
      <div className={`mv-row${entering ? ' entering' : ''}`}>
        <span className="mv-cover" aria-hidden="true">
          <Cover src={s.cover_url} title={s.title} />
        </span>
        <div className="mv-text">
          <h3 className="mv-title">
            <Link to={`/series/${s.series_id}`} state={{ fromGaps: true }}>
              <span>{s.title}</span>
            </Link>
          </h3>
          {s.author && <span className="mv-author">{s.author_id ? <AuthorLink id={s.author_id} name={s.author} /> : displayName(s.author)}</span>}
        </div>
        <span className="mv-have">{have}</span>
        <Strip cells={cells} open={s.unknown} />
        <div className="mv-facts">
          {s.missing.length > 0 && (
            <span>
              <strong>{t('missing.gaps', { list: volumeRanges(s.missing, formatNumber) })}</strong>
              {narrowHave}
            </span>
          )}
          {s.unknown && skipped.length > 0 && <span className="mv-muted">{t('missing.skipped', { list: volumeRanges(skipped, formatNumber) })}</span>}
          {s.unknown && skipped.length === 0 && s.shelf.length > 0 && <span className="mv-muted">{t('missing.range', { list: volumeRanges(s.shelf, formatNumber) })}</span>}
          {requestedText &&
            // A series of unknown length has its menu where the others have the chevron.
            (s.unknown ? (
              <button type="button" className="mv-muted mv-asked" aria-expanded={open} aria-controls={panel} aria-label={volumesLabel} onClick={() => setOpen(!open)}>
                {requestedText}
                <Chevron />
              </button>
            ) : (
              <span className="mv-muted mv-asked">{requestedText}</span>
            ))}
          {s.next && <span className="mv-muted">{nextDate ? t('req.vol.next', { number: s.next.number, date: nextDate }) : t('req.vol.announced')}</span>}
        </div>
        <div className="mv-act">
          {s.unknown ? (
            entering ? (
              <form
                className="mv-num"
                noValidate
                onSubmit={submit}
                onKeyDown={(e) => {
                  if (e.key !== 'Escape') return
                  e.preventDefault()
                  e.stopPropagation()
                  cancelEntering()
                }}
              >
                <label>
                  {t('missing.totalLabel')}
                  <input ref={input} type="text" inputMode="numeric" autoComplete="off" maxLength={4} value={value} aria-invalid={invalid || undefined} onChange={(e) => setValue(e.target.value)} />
                </label>
                <button type="submit" className={`btn icon${value ? ' primary' : ''}`} disabled={save.isPending} aria-label={t('missing.buttonAria', { label: t('actions.save'), title: s.title })}>
                  <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                    <path d="M5 12l5 5 9-10" />
                  </svg>
                </button>
              </form>
            ) : (
              <button ref={enterButton} type="button" className="btn mv-do" aria-label={t('missing.buttonAria', { label: t('missing.enterTotal'), title: s.title })} onClick={startEntering}>
                <PencilIcon />
                <span className="mv-lbl">{t('missing.enterTotal')}</span>
              </button>
            )
          ) : s.missing.length > 0 ? (
            <button type="button" className="btn mv-do" disabled={request.isPending} aria-label={t('missing.buttonAria', { label: requestLabel, title: s.title })} onClick={() => request.mutate(undefined)}>
              <DownloadIcon size={16} />
              <span className="mv-lbl">{requestLabel}</span>
            </button>
          ) : (
            states.size === 1 && <span className="mv-wait">{[...states][0]}</span>
          )}
        </div>
        <div className="mv-tool">
          {s.unknown ? (
            <ActionMenu label={t('missing.more', { title: s.title })}>
              <button type="button" role="menuitem" className="menuitem" disabled={lookup.isPending} onClick={() => lookup.mutate()}>
                <SearchIcon />
                {t('missing.lookup')}
              </button>
              <button type="button" role="menuitem" className="menuitem" onClick={() => editVolumes(s)}>
                <PencilIcon />
                {t('volumes.open')}
              </button>
              <button type="button" role="menuitem" className="menuitem" disabled={complete.isPending} onClick={() => complete.mutate()}>
                <CheckIcon />
                {t('req.complete.mark')}
              </button>
            </ActionMenu>
          ) : (
            <button type="button" className="btn icon mv-toggle" aria-expanded={open} aria-controls={panel} aria-label={volumesLabel} onClick={() => setOpen(!open)}>
              <Chevron />
            </button>
          )}
        </div>
      </div>
      <p className="mv-status" role="status">
        {invalid ? <span className="error">{t('missing.totalInvalid')}</span> : error && <span className="error">{errorText(t, error)}</span>}
        {!error && done > 0 && <span className="ok">{t('req.vol.requestedDone', { count: done })}</span>}
        {!error && lookup.isSuccess && <span className="ok">{t('missing.lookupQueued')}</span>}
      </p>
      <div id={panel} className="mv-panel" hidden={!open}>
        {open && (
          <>
            <ul className="mv-volumes">
              {(all ? volumes : volumes.slice(0, FIRST)).map(({ number, request: r }) => {
                const n = formatNumber(number)
                const title = s.titles[String(number)]
                return (
                  <li key={number} className="mv-volume">
                    <span className="mv-volume-no">{t('library.rangeOne', { n })}</span>
                    <span className="mv-volume-title">{title}</span>
                    {r ? (
                      <span className="chip mv-state">{slotLabel({ kind: 'requested', number, status: r.status, progress: r.progress }, t, lang)}</span>
                    ) : (
                      <button type="button" className="btn mv-one" disabled={request.isPending} aria-label={t('req.vol.requestAria', { number: n })} onClick={() => request.mutate([number])}>
                        {t('req.vol.request')}
                      </button>
                    )}
                  </li>
                )
              })}
            </ul>
            {!all && volumes.length > FIRST && (
              <button type="button" className="btn mv-more" onClick={() => {
                showingAll.add(s.series_id)
                setAll(true)
              }}>
                {t('missing.showAll', { n: volumes.length })}
              </button>
            )}
          </>
        )}
      </div>
    </li>
  )
})
