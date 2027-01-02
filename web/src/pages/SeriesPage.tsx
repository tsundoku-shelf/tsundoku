import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { api, ApiError } from '../api/client'
import type { Book, Series } from '../api/books'
import { atLeast, useAuth } from '../auth'
import { syncFollows } from '../offline/follow'
import { useOffline } from '../offline/store'
import { engineFor } from '../reader/settings'
import { ActionMenu, MenuConfirm } from '../components/ActionMenu'
import { useMarkSeriesRead } from '../components/readState'
import { toggleProps, useQuickRead } from '../components/quickRead'
import { BookDetail } from '../components/BookDetail'
import { SeriesOffline } from '../components/SeriesOffline'
import { useSeriesScan } from '../components/useSeriesScan'
import { EditSheet } from '../components/metadata/EditSheet'
import { VolumesDialog } from '../components/volumes/VolumesDialog'
import { SeriesBanner, SeriesHero } from '../components/SeriesHero'
import { isRtl } from '../components/shelf/traces'
import { slotEntry, volumeEntry, volumeNumber, type VolumeSlot } from '../components/shelf/entries'
import { shortVolumeTitle, volumeDisplayTitle } from '../components/shelf/volumeTitle'
import { Shelf } from '../components/shelf/Shelf'
import { segStyle } from '../components/seg'
import { justifyGap, splitRows, useWidth } from '../components/shelf/rows'
import { COMPACT_QUERY, shelfMetrics, useMedia } from '../components/shelf/spines'
import { CheckIcon, CircleIcon, DownloadIcon, PencilIcon, ResetIcon, TrashIcon } from '../components/icons'
import { formatRelease, isMoving, missingVolumesKey, requestsKey, volumesKey, watchedKey, type VolumesStatus } from '../api/requests'
import { OnBoardButton } from '../components/boards/OnBoardButton'
import { isOneShot } from '../components/boards/logic'
import { BackButton } from './BackButton'
import { RescanIcon } from '../components/libraryIcons'
import { errorText } from '../lib/errors'
import { LoadError } from '../components/LoadError'
import { SeriesList, type ShelfItem } from './SeriesList'
import { seriesViews, useSeriesView, type SeriesView } from './seriesView'

/** The volume to read next: the one last read if unfinished, else the first unread, else the first. */
function nextToRead(books: Book[]): { book: Book; resume: boolean } | null {
  if (books.length === 0) return null
  const started = books.filter((b) => b.progress && b.progress.percent > 0)
  const last = started.sort((a, b) => b.progress!.updated_at.localeCompare(a.progress!.updated_at))[0]
  if (last && last.progress!.percent < 0.999) return { book: last, resume: true }
  const unread = books.find((b) => !b.progress || b.progress.percent < 0.999)
  return { book: unread ?? books[0], resume: false }
}

/** The volumes in the library and the slots for the missing, requested and announced ones, in the order of the numbers. */
function shelfItems(books: Book[], vs: VolumesStatus | undefined): ShelfItem[] {
  const list: { item: ShelfItem; n: number | null }[] = books.map((book) => ({ item: { type: 'book', book }, n: book.number }))
  if (vs) {
    const have = new Set(books.map((b) => b.number))
    const add = (slot: VolumeSlot) => {
      if (!have.has(slot.number)) {
        have.add(slot.number)
        list.push({ item: { type: 'slot', slot }, n: slot.number })
      }
    }
    const title = (n: number) => vs.titles?.[String(n)] || undefined
    for (const r of vs.requested) add({ kind: 'requested', number: r.number, status: r.status, progress: r.progress, title: title(r.number) })
    for (const n of vs.missing) add({ kind: 'missing', number: n, title: title(n) })
    for (const a of vs.announced) add({ kind: 'announced', number: a.number, date: a.date, fetch: vs.watched, title: a.title || title(a.number) })
  }
  // Volumes without a number stay at the end; the sort is stable, so books keep their order.
  list.sort((a, b) => (a.n === null ? 1 : 0) - (b.n === null ? 1 : 0) || (a.n !== null && b.n !== null ? a.n - b.n : 0))
  return list.map((e) => e.item)
}

/** Downloads at once when the page of a followed series shows a volume that was not seen yet. */
function useFollowCheck(seriesId: number, userId: number | undefined, books: Book[] | undefined) {
  const { follows, books: saved, jobs } = useOffline()
  const followed = follows?.find((f) => f.seriesId === seriesId && f.userId === userId)
  const fresh = followed && saved ? (books ?? []).filter((b) => !followed.known.includes(b.id) && !jobs[b.id] && !saved.some((s) => s.bookId === b.id) && (b.progress?.percent ?? 0) < 0.999 && engineFor(b.format) !== 'unsupported').map((b) => b.id).join(',') : ''
  // Each volume only once: one that is held back or taken by another tab must not ask again and again.
  const asked = useRef(new Set<string>())
  useEffect(() => {
    const added = fresh.split(',').filter((id) => id && !asked.current.has(id))
    if (added.length === 0 || userId === undefined || !navigator.onLine) return
    added.forEach((id) => asked.current.add(id))
    void syncFollows(userId)
  }, [fresh, userId])
}

/** A series as shelves of volumes standing frontal, each with its number. */
export default function SeriesPage() {
  const { t, i18n } = useTranslation()
  const id = Number(useParams().id)
  const user = useAuth().data?.user
  const canEdit = atLeast(user?.role, 'librarian')
  const [editing, setEditing] = useState<{ type: 'series' | 'book'; id: number; title: string } | null>(null)
  const [editVolumes, setEditVolumes] = useState(false)
  const qc = useQueryClient()
  const navigate = useNavigate()
  // Opened from the list of gaps: the back button returns to that list rather than to the library's shelves.
  const fromGaps = (useLocation().state as { fromGaps?: boolean } | null)?.fromGaps === true
  const [params, setParams] = useSearchParams()
  const bandParam = Number(params.get('band'))
  const band = Number.isInteger(bandParam) && bandParam > 0 ? bandParam : null
  // Whether the sheet was opened from the shelf (then Back closes it) or the page was opened with it (then it is
  // closed by replacing the address, so Back does not leave the site).
  const sawClosed = useRef(band === null)
  useEffect(() => {
    if (band === null) sawClosed.current = true
  }, [band])
  // Gaps, requested and announced volumes. While one is being fetched the page asks again every few seconds
  // (react-query pauses this in a hidden tab), and the shelf with it, since the volume turns up there once imported.
  const volumes = useQuery({
    queryKey: volumesKey(id),
    queryFn: () => api<VolumesStatus>('GET', `/series/${id}/volumes-status`),
    refetchInterval: (query) => (query.state.data?.requested.some((r) => isMoving(r.status)) ? 5_000 : false),
  })
  const vs = volumes.data
  const moving = vs?.requested.some((r) => isMoving(r.status)) ?? false
  const q = useQuery({
    queryKey: ['series', id],
    queryFn: () => api<{ series: Series; books: Book[] }>('GET', `/series/${id}`),
    refetchInterval: moving ? 5_000 : false,
  })
  useFollowCheck(id, user?.id, q.data?.books)
  const [view, setView] = useSeriesView()
  const scan = useSeriesScan(id)
  const box = useRef<HTMLDivElement>(null)
  const width = useWidth(box)
  const compact = useMedia(COMPACT_QUERY)
  const books = q.data?.books
  const items = useMemo(() => shelfItems(books ?? [], vs), [books, vs])
  const { rows, gap } = useMemo(() => {
    const m = shelfMetrics(compact)
    const rows = splitRows(items, width, () => m.cover, m.gap, m.pad)
    return { rows, gap: justifyGap(rows, width, m.cover, m.gap, m.pad) }
  }, [items, width, compact])
  const request = useMutation({
    mutationFn: (numbers?: number[]) =>
      api<{ created: unknown[] }>('POST', `/series/${id}/request-missing`, numbers ? { numbers } : {}),
    onSettled: () => {
      qc.invalidateQueries({ queryKey: volumesKey(id) })
      qc.invalidateQueries({ queryKey: requestsKey })
      qc.invalidateQueries({ queryKey: missingVolumesKey })
    },
  })
  const lang = i18n.language
  const detail = useMemo(() => (band === null ? undefined : books?.find((b) => b.id === band)), [books, band])
  // The list leaves out summary and genres; the full volume comes from its own request (same key as the book page).
  const full = useQuery({
    queryKey: ['book', detail?.id],
    queryFn: () => api<Book>('GET', `/books/${detail!.id}`),
    enabled: detail !== undefined,
    placeholderData: detail,
  })
  const reduce = useReducedMotion()
  const card = useRef<HTMLElement>(null)
  const inner = useRef<HTMLDivElement>(null)
  // The card follows the height of its content, so switching between series and volume does not jump.
  const hasCard = !!q.data?.series && detail !== undefined
  const [height, setHeight] = useState<number>()
  useLayoutEffect(() => {
    const el = inner.current
    if (!el) return
    const ro = new ResizeObserver(() => setHeight(el.offsetHeight))
    ro.observe(el)
    setHeight(el.offsetHeight)
    return () => {
      ro.disconnect()
      setHeight(undefined)
    }
  }, [hasCard])
  const volumeTo = (b: Book) => ({ search: `?band=${b.id}` })
  const closeDetail = () => {
    if (sawClosed.current) navigate(-1)
    else setParams((p) => { p.delete('band'); return p }, { replace: true })
  }
  const series = q.data?.series
  // A one-shot goes on a board as its series.
  const oneShot = !!series && !!books && isOneShot(series, books)
  const seriesName = series?.title ?? books?.[0]?.series_title ?? null
  // What providers know as the title of a volume's number (also for owned volumes): stands in for an empty or generic own title.
  const knownTitle = (b: Book) => (b.number === null ? null : vs?.titles?.[String(b.number)] || null)
  const listTitle = (b: Book) => (shortVolumeTitle(b.title, seriesName, b.number) === null ? volumeDisplayTitle(b.title, seriesName, knownTitle(b), b.number) ?? b.title : b.title)
  // Escape goes back to the series, unless a sheet is open on top.
  useEffect(() => {
    if (band === null || editing) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented && !document.querySelector('[role=dialog]')) closeDetail()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })
  // Opening a volume from a shelf that is scrolled away brings the card into view.
  useEffect(() => {
    const el = card.current
    if (band === null || !el) return
    const top = el.getBoundingClientRect().top
    if (top < 70 || top > window.innerHeight * 0.5) el.scrollIntoView({ block: 'start', behavior: reduce ? 'auto' : 'smooth' })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [band === null])
  const next = useMemo(() => (books ? nextToRead(books) : null), [books])
  const read = books?.filter((b) => (b.progress?.percent ?? 0) >= 0.999).length ?? 0
  const markAll = useMarkSeriesRead(id)
  const toggleRead = useQuickRead()
  const allRead = !!books && books.length > 0 && read === books.length
  const shelfStatus = useShelfStatus({
    id,
    status: vs,
    onShelf: books?.length ?? series?.book_count ?? 0,
    lang,
    busy: request.isPending,
    done: request.isSuccess ? { count: request.data.created.length, pending: vs?.request_status === 'pending' } : null,
    error: request.error,
    onRequestAll: () => request.mutate(undefined),
  })

  /** Heading of a board: the numbers of its first and last numbered volume, as the tags show them. */
  const rangeLabel = (row: ShelfItem[]) => {
    const nums = row.map((it) => (it.type === 'book' ? it.book.number : it.slot.number)).filter((n): n is number => n !== null)
    if (nums.length === 0) return t('library.rangeMore')
    const from = volumeNumber(nums[0])
    const to = volumeNumber(nums[nums.length - 1])
    return from === to ? t('library.rangeOne', { n: from }) : t('library.range', { from, to })
  }
  const back = <BackButton to={series ? `/library/${series.library_id}` : '/library'} label={t('library.title')} history={fromGaps} />
  const hasBooks = !!books && books.length > 0
  // A series without volumes exists only because someone asked for it; staff can take it away again.
  const removable = canEdit && !!books && books.length === 0
  const remove = useMutation({
    mutationFn: () => api('DELETE', `/series/${id}`),
    onSuccess: () => {
      for (const queryKey of [['library'], ['libraries'], requestsKey, watchedKey, missingVolumesKey]) void qc.invalidateQueries({ queryKey })
      navigate(series ? `/library/${series.library_id}` : '/library', { replace: true })
      qc.removeQueries({ queryKey: ['series', id] })
    },
  })
  // Rare actions in the "⋯" menu: offline, mark all read or unread, mark the series as complete.
  // Both directions are there for a partly read series: read while something is left, unread once anything is started.
  const anyProgress = !!books?.some((b) => (b.progress?.percent ?? 0) > 0)
  const readAllItem = hasBooks ? (
    <>
      {!allRead && (
        <button type="button" role="menuitem" className="menuitem" disabled={markAll.isPending} onClick={() => markAll.mutate(true)}>
          <CheckIcon />
          {t('library.markAllRead')}
        </button>
      )}
      {anyProgress && <MenuConfirm icon={<CircleIcon />} label={t('library.markAllUnread')} question={t('library.markAllUnreadAsk')} disabled={markAll.isPending} onConfirm={() => markAll.mutate(false)} />}
    </>
  ) : null
  const actions = series && (
    <>
      {(hasBooks || shelfStatus.mark || canEdit) && (
        <ActionMenu label={t('actions.moreActions')}>
          {hasBooks && <SeriesOffline series={series} books={books} />}
          {readAllItem}
          {shelfStatus.mark}
          {canEdit && (
            <button type="button" role="menuitem" className="menuitem" onClick={() => setEditVolumes(true)}>
              <PencilIcon />
              {t('volumes.open')}
            </button>
          )}
          {canEdit && (
            <button type="button" role="menuitem" className="menuitem" disabled={scan.running} onClick={scan.start}>
              <RescanIcon />
              {t('seriesScan.check')}
            </button>
          )}
          {removable && <MenuConfirm icon={<TrashIcon />} label={t('library.removeSeries')} question={t('library.removeSeriesAsk')} disabled={remove.isPending} onConfirm={() => remove.mutate()} />}
        </ActionMenu>
      )}
      {canEdit && (
        <button type="button" className="btn edit" aria-label={t('metadata.edit.open')} title={t('metadata.edit.open')} onClick={() => setEditing({ type: 'series', id: series.id, title: series.title })}>
          <PencilIcon />
          <span className="head-edit-lbl">{t('actions.edit')}</span>
        </button>
      )}
      {next && (
        <Link to={`/read/${next.book.id}`} className="btn primary" aria-label={t(next.resume ? 'library.continueReading' : 'library.startReading')}>
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M3 6c3-1 6-1 9 1 3-2 6-2 9-1v12c-3-1-6-1-9 1-3-2-6-2-9-1zM12 7v12" />
          </svg>
          {next.resume ? (
            t('library.continueReading')
          ) : (
            <>
              <span className="lbl-long">{t('library.startReading')}</span>
              <span className="lbl-short">{t('library.read')}</span>
            </>
          )}
        </Link>
      )}
      <OnBoardButton key={series.id} item={{ type: 'series', id: series.id }} title={series.title} />
    </>
  )
  const fade = {
    initial: reduce ? false : { opacity: 0, y: 10 },
    animate: { opacity: 1, y: 0 },
    exit: { opacity: 0, y: -6, transition: { duration: reduce ? 0 : 0.1 } },
    transition: { duration: reduce ? 0 : 0.2, ease: [0.2, 0.8, 0.2, 1] as [number, number, number, number] },
  }
  return (
    <div className="page-wide">
      {!series && (
        <div className="page-head">
          {back}
          <div className="page-head-text">
            <h1 className="page-title" />
          </div>
        </div>
      )}
      {series && (
        <AnimatePresence mode="wait" initial={false}>
          {detail ? (
            <motion.section
              key="card"
              ref={card}
              className="head-slot"
              initial={false}
              animate={height === undefined ? undefined : { height }}
              transition={reduce ? { duration: 0 } : { type: 'spring', stiffness: 220, damping: 30, mass: 0.9 }}
            >
              <div ref={inner}>
                <AnimatePresence mode="wait" initial={false}>
                  <motion.div key={`b${detail.id}`} {...fade}>
                    <BookDetail
                      book={full.data ?? detail}
                      siblings={books ?? []}
                      variant="card"
                      volumeTo={volumeTo}
                      replace
                      onEdit={canEdit ? () => setEditing({ type: 'book', id: detail.id, title: detail.title }) : undefined}
                      onClose={closeDetail}
                      manage={canEdit}
                      banner={<SeriesBanner series={series} />}
                      knownTitle={knownTitle(detail)}
                      boardItem={oneShot ? { ref: { type: 'series', id: series.id }, title: series.title } : undefined}
                    />
                  </motion.div>
                </AnimatePresence>
              </div>
            </motion.section>
          ) : (
            <motion.div key="series" className="series-top" {...fade}>
              <SeriesHero series={series} books={books} read={read} toggle={books && books.length > 0 ? toggleProps(t, { kind: 'series', id, title: series.title }, allRead, toggleRead, { read, total: books.length }) : undefined} back={back} shelf={shelfStatus.shelf} actions={actions} note={scan.note} />
            </motion.div>
          )}
        </AnimatePresence>
      )}
      {remove.isError && (
        <p className="error" role="alert">
          {errorText(t, remove.error)}
        </p>
      )}
      {q.isError &&
        (q.error instanceof ApiError && q.error.status === 404 ? <LoadError kind="notFound" message={t('library.notFound')} /> : <LoadError onRetry={() => void q.refetch()} />)}
      {series && items.length > 0 && (
        <div className="series-view-bar">
          <div className="seg" style={segStyle(seriesViews.length, seriesViews.indexOf(view))} role="group" aria-label={t('library.seriesView.label')}>
            {seriesViews.map((v) => (
              <button key={v} type="button" aria-pressed={view === v} onClick={() => setView(v)}>
                {t(`library.seriesView.${v}`)}
              </button>
            ))}
          </div>
        </div>
      )}
      <div ref={box} className="shelves series-shelves">
        {view === 'list' ? (
          <SeriesList items={items} band={band} titleOf={listTitle} volumeTo={volumeTo} lang={lang} onEdit={canEdit ? (v) => setEditing({ type: 'book', id: v.id, title: v.title }) : undefined} onRequest={(n) => request.mutate([n])} onToggle={toggleRead} />
        ) : (
          rows.map((row, i) => {
            const range = rangeLabel(row)
            return (
              <section key={i} aria-label={range}>
                <div className="section-head">
                  <h2 className="label">{range}</h2>
                </div>
                <Shelf
                  gap={gap}
                  entries={row.map((it) =>
                    it.type === 'book'
                      ? volumeEntry(it.book, t, canEdit ? (v) => setEditing({ type: 'book', id: v.id, title: v.title }) : undefined, volumeTo(it.book), it.book.id === band, isRtl(it.book, series), true, series?.title ?? it.book.series_title ?? null, knownTitle(it.book), toggleRead)
                      : slotEntry(it.slot, t, lang, (n) => request.mutate([n])),
                  )}
                />
              </section>
            )
          })
        )}
        {vs && vs.extras.length > 0 && (
          <ExtraVolumes extras={vs.extras} owned={books ?? []} lang={lang} seriesTitle={series?.title ?? null} view={view} width={width} compact={compact} onRequest={(n) => request.mutate([n])} />
        )}
      </div>
      {editVolumes && series && <VolumesDialog seriesId={series.id} title={series.title} author={series.author ?? ''} onClose={() => setEditVolumes(false)} />}
      {editing && <EditSheet type={editing.type} id={editing.id} title={editing.title} onClose={() => setEditing(null)} />}
    </div>
  )
}

/** Extra volumes (fractions, companion books, numbers beyond the total): not gaps, so apart from the main rows and
 * collapsed. Same rows, board and slots as the shelf above (or list rows in the list view); the header opens them. */
function ExtraVolumes({ extras, owned, lang, seriesTitle, view, width, compact, onRequest }: { extras: VolumesStatus['extras']; owned: Book[]; lang: string; seriesTitle: string | null; view: SeriesView; width: number; compact: boolean; onRequest: (n: number) => void }) {
  const { t } = useTranslation()
  const reduce = useReducedMotion()
  const [open, setOpen] = useState(false)
  const panel = useId()
  const slots = useMemo<VolumeSlot[]>(() => {
    const have = new Set(owned.map((b) => b.number))
    return extras
      .filter((e) => !have.has(e.number))
      .map((e) => ({ kind: 'extra', number: e.number, date: e.date, title: shortVolumeTitle(e.title, seriesTitle, e.number) ?? undefined }))
  }, [extras, owned, seriesTitle])
  const { rows, gap } = useMemo(() => {
    const m = shelfMetrics(compact)
    const rows = splitRows(slots, width, () => m.cover, m.gap, m.pad)
    return { rows, gap: justifyGap(rows, width, m.cover, m.gap, m.pad) }
  }, [slots, width, compact])
  if (slots.length === 0) return null
  return (
    <section className="extras" aria-label={t('req.extras.head', { count: slots.length })}>
      <h2 className="extras-h">
        <button type="button" className="section-head extras-toggle" aria-expanded={open} aria-controls={open ? panel : undefined} onClick={() => setOpen(!open)}>
          <span className="extras-title">
            <span className="label">{t('req.extras.head', { count: slots.length })}</span>
            <svg className="extras-chev" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="m6 9 6 6 6-6" />
            </svg>
          </span>
          <span className="extras-hint">{t('req.extras.hint')}</span>
        </button>
      </h2>
      <AnimatePresence initial={false}>
        {open && (
          <motion.div
            key="panel"
            id={panel}
            className="extras-panel"
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: 'auto', opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={reduce ? { duration: 0 } : { duration: 0.28, ease: [0.4, 0, 0.2, 1] }}
          >
            {view === 'list' ? (
              <SeriesList items={slots.map((slot) => ({ type: 'slot', slot }))} band={null} volumeTo={() => ''} lang={lang} onRequest={onRequest} />
            ) : (
              <div className="extras-rows">
                {rows.map((row, i) => (
                  <Shelf key={i} gap={gap} entries={row.map((slot) => slotEntry(slot, t, lang, onRequest))} />
                ))}
              </div>
            )}
          </motion.div>
        )}
      </AnimatePresence>
    </section>
  )
}

/**
 * The state of the shelf for the toolbar of the head card: how many volumes are there, the switch for fetching new
 * volumes and the button that requests what is missing, plus the result of the request. `mark` is the menu item that
 * marks the series as complete (or undoes it). Both are null when there is nothing to show.
 */
function useShelfStatus({ id, status: vs, onShelf, lang, busy, done, error, onRequestAll }: { id: number; status: VolumesStatus | undefined; onShelf: number; lang: string; busy: boolean; done: { count: number; pending: boolean } | null; error: unknown; onRequestAll: () => void }): { shelf: ReactNode; mark: ReactNode } {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const watch = useMutation({
    mutationFn: (on: boolean) => api('PUT', `/series/${id}/watch`, { on }),
    onSettled: () => {
      qc.invalidateQueries({ queryKey: volumesKey(id) })
      qc.invalidateQueries({ queryKey: watchedKey })
      qc.invalidateQueries({ queryKey: requestsKey })
    },
  })
  const complete = useMutation({
    mutationFn: (on: boolean) => api('PUT', `/series/${id}/complete`, { on }),
    onSettled: () => {
      qc.invalidateQueries({ queryKey: volumesKey(id) })
      qc.invalidateQueries({ queryKey: watchedKey })
      qc.invalidateQueries({ queryKey: missingVolumesKey })
    },
  })
  const none = { shelf: null, mark: null }
  if (!vs) return none
  const missing = vs.missing.length
  const canMark = vs.can_watch || vs.marked_complete
  const have = vs.total === null ? 0 : vs.owned.filter((n) => Number.isInteger(n) && n >= 1 && n <= vs.total!).length
  const next = vs.announced[0]
  // A finished series gets no new volumes: with gaps the button replaces the switch, without gaps the switch goes away.
  const finishedGaps = vs.finished && missing > 0
  if (vs.total === null && !next && missing === 0 && vs.requested.length === 0 && !vs.can_watch && !vs.watched && !vs.marked_complete) return none
  const open = missing > 0 || vs.announced.length > 0 || vs.extras.length > 0
  const mark =
    canMark && vs.marked_complete ? (
      <button type="button" role="menuitem" className="menuitem" disabled={complete.isPending} onClick={() => complete.mutate(false)}>
        <ResetIcon />
        {t('req.complete.undo')}
      </button>
    ) : canMark && open ? (
      <button type="button" role="menuitem" className="menuitem" disabled={complete.isPending} onClick={() => complete.mutate(true)}>
        <CheckIcon />
        {t('req.complete.mark')}
      </button>
    ) : null
  const nextDate = next ? formatRelease(next.date, lang) : ''
  const shelf = (
    <>
      <div className="head-shelf" role="group" aria-label={t('req.vol.section')}>
        <span className="head-have">
          <span className={`head-dot${vs.total !== null ? (missing === 0 ? ' ok' : ' gap') : ''}`} aria-hidden="true" />
          {vs.total !== null ? (
            <>
              <strong>{t('req.vol.haveNum', { have, total: vs.total })}</strong>
              <span>{t('req.vol.haveRest')}</span>
            </>
          ) : (
            <strong>{t('req.vol.onShelf', { count: onShelf })}</strong>
          )}
          {vs.total === null && <span className="muted small head-sub">{t('req.vol.noTotal')}</span>}
          {next && <span className="muted small head-sub">{nextDate ? t('req.vol.next', { number: next.number, date: nextDate }) : t('req.vol.announced')}</span>}
        </span>
        {vs.marked_complete ? (
          <span className="muted small">{t('req.complete.done')}</span>
        ) : finishedGaps || (vs.finished && vs.complete) ? null : vs.can_watch ? (
          <span className="head-watch">
            <span id="vol-watch-label" title={t('req.watch.hint')}>
              {t('req.watch.label')}
            </span>
            <span id="vol-watch-hint" className="head-sr">
              {t('req.watch.hint')}
            </span>
            <button type="button" className="switch" role="switch" aria-checked={vs.watched} aria-labelledby="vol-watch-label" aria-describedby="vol-watch-hint" disabled={watch.isPending} onClick={() => watch.mutate(!vs.watched)} />
          </span>
        ) : (
          vs.watched && !(vs.finished && vs.complete) && <span className="muted small">{t('req.watch.passive')}</span>
        )}
        {missing > 0 && (
          <button type="button" className="btn" disabled={busy} onClick={onRequestAll}>
            {finishedGaps && <DownloadIcon size={16} />}
            {finishedGaps ? t('req.vol.loadMissing', { count: missing }) : t('req.vol.requestMissing', { n: missing })}
          </button>
        )}
      </div>
      <p className="head-status" role="status">
        {(watch.isError || complete.isError) && <span className="error">{t('req.watch.failed')}</span>}
        {error != null && <span className="error">{errorText(t, error)}</span>}
        {done && done.count > 0 && !error && <span className="ok">{t(done.pending ? 'req.vol.requestedDonePending' : 'req.vol.requestedDone', { count: done.count })}</span>}
      </p>
    </>
  )
  return { shelf, mark }
}
