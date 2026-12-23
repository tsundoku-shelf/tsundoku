import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useLayoutEffect, useMemo, useRef, useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigationType } from 'react-router'
import { api } from '../../api'
import { errorText } from '../../pages/errors'
import { formatRelease, missingVolumesKey, requestsKey, volumesKey, type MissingSeries, type MissingVolumes } from '../../requests'
import { AuthorLink } from '../authors/AuthorLink'
import { displayName } from '../authors/authors'
import { DownloadIcon } from '../icons'
import { LoadError } from '../LoadError'
import { Notice } from '../Notice'
import { Select } from '../Select'
import { Cover } from '../shelf/Cover'
import { slotLabel, volumeNumber } from '../shelf/entries'
import { recallAnchor, rememberAnchor } from '../shelf/scrollMemory'
import { MISSING_SORTS, sortSeries, volumeRanges, type MissingSort } from './list'
import './missing.css'

/** Volumes of one series shown before "show all". */
const FIRST = 100

// Kept while a series page is open, so back returns to the same order, with the same volume lists open.
let lastSort: MissingSort = 'title'
const openSeries = new Set<number>()
const showingAll = new Set<number>()

/**
 * Back from a series page: put the list where it was. Rows off screen only have an estimated height
 * (content-visibility), so the position is that of the first row in view, not a number of pixels.
 */
function useListPosition(list: RefObject<HTMLUListElement | null>, restoreKey: string, ready: boolean) {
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
      const rows = list.current?.children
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

/** The missing and requested volumes of all series in view, one card per series. */
export function MissingView({ data, failed, onRetry, restoreKey }: { data?: MissingVolumes; failed: boolean; onRetry: () => void; restoreKey: string }) {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const [sort, setSortState] = useState(lastSort)
  const setSort = (s: MissingSort) => setSortState((lastSort = s))
  const items = useMemo(() => sortSeries(data?.items ?? [], sort, lang), [data, sort, lang])
  const list = useRef<HTMLUListElement>(null)
  useListPosition(list, restoreKey, items.length > 0)

  if (!data) return failed ? <LoadError onRetry={onRetry} /> : <div className="shelf-skeleton" aria-busy />

  const gaps = data.items.filter((s) => s.missing.length > 0).length
  const pending = data.request_status === 'pending'
  return (
    <div className="mv">
      {items.length === 0 ? (
        <Notice title={t('missing.emptyTitle')}>{t('missing.emptyBody')}</Notice>
      ) : (
        <>
          <div className="mv-head">
            <h2 className="mv-sum">{data.missing_total > 0 ? t('missing.head', { count: data.missing_total, series: t('library.series', { count: gaps }) }) : t('missing.headRequested')}</h2>
            <Select
              size="form"
              className="mv-sort"
              value={sort}
              onChange={(v) => setSort(v as MissingSort)}
              options={MISSING_SORTS.map((s) => ({ value: s, label: t(`missing.sort${s === 'title' ? 'Title' : s === 'most' ? 'Most' : 'Almost'}`) }))}
              aria-label={t('missing.sortLabel')}
            />
          </div>
          <ul className="mv-list" ref={list}>
            {items.map((s) => (
              <SeriesRow key={s.series_id} series={s} pending={pending} />
            ))}
          </ul>
        </>
      )}
      {data.unknown > 0 && <p className="mv-unknown muted small">{t('missing.unknown', { count: data.unknown })}</p>}
    </div>
  )
}

function SeriesRow({ series: s, pending }: { series: MissingSeries; pending: boolean }) {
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
    // Returned, so the buttons stay disabled until the list is up to date.
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: missingVolumesKey }),
        qc.invalidateQueries({ queryKey: volumesKey(s.series_id) }),
        qc.invalidateQueries({ queryKey: requestsKey }),
      ]),
  })
  const volumes = useMemo(() => {
    if (!open) return []
    const requested = new Map(s.requested.map((r) => [r.number, r]))
    return [...new Set([...s.missing, ...requested.keys()])].sort((a, b) => a - b).map((number) => ({ number, request: requested.get(number) }))
  }, [open, s.missing, s.requested])
  const nextDate = s.next ? formatRelease(s.next.date, lang) : ''
  const done = request.isSuccess ? request.data.created.length : 0

  return (
    <li className="card mv-item" data-series={s.series_id}>
      <div className="mv-row">
        <span className="mv-cover" aria-hidden="true">
          <Cover src={s.cover_url} title={s.title} />
        </span>
        <div className="mv-text">
          <h3 className="mv-title">
            <Link to={`/series/${s.series_id}`} state={{ fromGaps: true }}>
              {s.title}
            </Link>
          </h3>
          {s.author && <span className="mv-author">{s.author_id ? <AuthorLink id={s.author_id} name={s.author} /> : displayName(s.author)}</span>}
          <span className="mv-have">{s.total === null ? t('req.vol.onShelf', { count: s.have }) : `${t('req.vol.haveNum', { have: s.have, total: s.total })} ${t('req.vol.haveRest')}`}</span>
          {s.missing.length > 0 && <span className="mv-numbers">{t('missing.numbers', { list: volumeRanges(s.missing, (n) => volumeNumber(n)!) })}</span>}
          {(s.requested.length > 0 || s.next) && (
            <span className="muted small">
              {[s.requested.length > 0 && t('missing.requested', { count: s.requested.length }), s.next && (nextDate ? t('req.vol.next', { number: s.next.number, date: nextDate }) : t('req.vol.announced'))]
                .filter(Boolean)
                .join(' · ')}
            </span>
          )}
        </div>
        <div className="mv-actions">
          {s.missing.length > 0 && (
            <button type="button" className="btn mv-all" disabled={request.isPending} onClick={() => request.mutate(undefined)}>
              <DownloadIcon size={16} />
              {t('req.vol.requestMissing', { n: s.missing.length })}
            </button>
          )}
          <button type="button" className="btn icon mv-toggle" aria-expanded={open} aria-controls={panel} aria-label={t('missing.volumes', { title: s.title })} onClick={() => setOpen(!open)}>
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M6 9l6 6 6-6" />
            </svg>
          </button>
        </div>
      </div>
      <p className="mv-status" role="status">
        {request.isError && <span className="error">{errorText(t, request.error)}</span>}
        {done > 0 && <span className="ok">{t(pending ? 'req.vol.requestedDonePending' : 'req.vol.requestedDone', { count: done })}</span>}
      </p>
      <div id={panel} hidden={!open}>
        {open && (
          <>
            <ul className="mv-volumes">
              {(all ? volumes : volumes.slice(0, FIRST)).map(({ number, request: r }) => {
                const n = volumeNumber(number)!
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
}
