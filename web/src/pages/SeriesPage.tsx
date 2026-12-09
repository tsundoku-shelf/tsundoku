import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import { api, ApiError, type Book, type Series } from '../api'
import { atLeast, useAuth } from '../auth'
import { ConfirmButton } from '../components/ConfirmButton'
import { useMarkSeriesRead } from '../components/readState'
import { BookDetail } from '../components/BookDetail'
import { SeriesOffline } from '../components/SeriesOffline'
import { EditSheet } from '../components/metadata/EditSheet'
import { Summary } from '../components/Summary'
import { Cover } from '../components/shelf/Cover'
import { slotEntry, volumeEntry, volumeNumber, type VolumeSlot } from '../components/shelf/entries'
import { Shelf } from '../components/shelf/Shelf'
import { justifyGap, splitRows, useWidth } from '../components/shelf/rows'
import { COMPACT_QUERY, shelfMetrics, useMedia } from '../components/shelf/spines'
import { CheckIcon, PencilIcon } from '../components/icons'
import { formatRelease, isActiveVolume, requestsKey, volumesKey, watchedKey, type VolumesStatus } from '../requests'
import { BackButton } from './BackButton'
import { errorText } from './errors'

/** The volume to read next: the one last read if unfinished, else the first unread, else the first. */
function nextToRead(books: Book[]): { book: Book; resume: boolean } | null {
  if (books.length === 0) return null
  const started = books.filter((b) => b.progress && b.progress.percent > 0)
  const last = started.sort((a, b) => b.progress!.updated_at.localeCompare(a.progress!.updated_at))[0]
  if (last && last.progress!.percent < 0.999) return { book: last, resume: true }
  const unread = books.find((b) => !b.progress || b.progress.percent < 0.999)
  return { book: unread ?? books[0], resume: false }
}

/** What stands on the shelf: a volume in the library, or a place for one that is not there yet. */
type ShelfItem = { type: 'book'; book: Book } | { type: 'slot'; slot: VolumeSlot }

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
    for (const r of vs.requested) add({ kind: 'requested', number: r.number, status: r.status, progress: r.progress })
    for (const n of vs.missing) add({ kind: 'missing', number: n })
    for (const a of vs.announced) add({ kind: 'announced', number: a.number, date: a.date, fetch: vs.watched })
  }
  // Volumes without a number stay at the end; the sort is stable, so books keep their order.
  list.sort((a, b) => (a.n === null ? 1 : 0) - (b.n === null ? 1 : 0) || (a.n !== null && b.n !== null ? a.n - b.n : 0))
  return list.map((e) => e.item)
}

/** A series as shelves of volumes standing frontal, each with its number. */
export default function SeriesPage() {
  const { t, i18n } = useTranslation()
  const id = Number(useParams().id)
  const canEdit = atLeast(useAuth().data?.user?.role, 'librarian')
  const [editing, setEditing] = useState<{ type: 'series' | 'book'; id: number; title: string } | null>(null)
  const qc = useQueryClient()
  const navigate = useNavigate()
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
    refetchInterval: (query) => (query.state.data?.requested.some((r) => isActiveVolume(r.status)) ? 5_000 : false),
  })
  const vs = volumes.data
  const moving = vs?.requested.some((r) => isActiveVolume(r.status)) ?? false
  const q = useQuery({
    queryKey: ['series', id],
    queryFn: () => api<{ series: Series; books: Book[] }>('GET', `/series/${id}`),
    refetchInterval: moving ? 5_000 : false,
  })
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
  const hasSeries = !!q.data?.series
  const [height, setHeight] = useState<number>()
  useLayoutEffect(() => {
    const el = inner.current
    if (!el) return
    const ro = new ResizeObserver(() => setHeight(el.offsetHeight))
    ro.observe(el)
    setHeight(el.offsetHeight)
    return () => ro.disconnect()
  }, [hasSeries])
  const volumeTo = (b: Book) => ({ search: `?band=${b.id}` })
  const closeDetail = () => {
    if (sawClosed.current) navigate(-1)
    else setParams((p) => { p.delete('band'); return p }, { replace: true })
  }
  const series = q.data?.series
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
  const allRead = !!books && books.length > 0 && read === books.length

  /** Heading of a board: the numbers of its first and last numbered volume, as the tags show them. */
  const rangeLabel = (row: ShelfItem[]) => {
    const nums = row.map((it) => (it.type === 'book' ? it.book.number : it.slot.number)).filter((n): n is number => n !== null)
    if (nums.length === 0) return t('library.rangeMore')
    const from = volumeNumber(nums[0])
    const to = volumeNumber(nums[nums.length - 1])
    return from === to ? t('library.rangeOne', { n: from }) : t('library.range', { from, to })
  }
  const chips: string[] = series?.genres ?? []
  const facts: { label: string; value: string }[] = []
  if (series) {
    if (series.author) facts.push({ label: t('library.fact.author'), value: series.author })
    if (series.publisher) facts.push({ label: t('library.fact.publisher'), value: series.publisher })
    if (series.year) facts.push({ label: t('library.fact.year'), value: String(series.year) })
    facts.push({ label: t('library.fact.volumes'), value: String(series.book_count) })
    if (books) facts.push({ label: t('library.fact.read'), value: t('library.fact.readOf', { read, total: books.length }) })
    if (series.status) facts.push({ label: t('library.fact.status'), value: t(`metadata.edit.option.status.${series.status}`) })
  }
  return (
    <div className="page-wide">
      <div className="page-head">
        <BackButton to={series ? `/library/${series.library_id}` : '/library'} label={t('library.title')} />
        <div className="page-head-text">
          <h1 className="page-title">{series?.title}</h1>
          {series && (
            <span className="page-meta">
              {[series.author, t('library.volumes', { count: series.book_count }), read > 0 && t('library.readCount', { count: read })]
                .filter(Boolean)
                .join(' · ')}
            </span>
          )}
        </div>
        <div className="page-actions pair">
          {series && canEdit && (
            <button type="button" className="btn" aria-label={t('metadata.edit.open')} onClick={() => setEditing({ type: 'series', id: series.id, title: series.title })}>
              <PencilIcon />
              <span className="lbl-long">{t('metadata.edit.open')}</span>
              <span className="lbl-short">{t('actions.edit')}</span>
            </button>
          )}
          {books && <SeriesOffline books={books} />}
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
        </div>
      </div>
      {series && (
        <motion.section
          ref={card}
          className={`series-card${series.summary || detail ? '' : ' bare'}`}
          aria-label={t('metadata.about')}
          initial={false}
          animate={height === undefined ? undefined : { height }}
          transition={reduce ? { duration: 0 } : { type: 'spring', stiffness: 220, damping: 30, mass: 0.9 }}
        >
          <div ref={inner}>
            <AnimatePresence mode="wait" initial={false}>
              {detail ? (
                <motion.div
                  key={`b${detail.id}`}
                  initial={reduce ? false : { opacity: 0, y: 10 }}
                  animate={{ opacity: 1, y: 0 }}
                  exit={{ opacity: 0, y: -6, transition: { duration: reduce ? 0 : 0.1 } }}
                  transition={{ duration: reduce ? 0 : 0.2, ease: [0.2, 0.8, 0.2, 1] }}
                >
                  <BookDetail
                    book={full.data ?? detail}
                    siblings={books ?? []}
                    variant="card"
                    volumeTo={volumeTo}
                    replace
                    onEdit={canEdit ? () => setEditing({ type: 'book', id: detail.id, title: detail.title }) : undefined}
                    onClose={closeDetail}
                    manage={canEdit}
                  />
                </motion.div>
              ) : (
                <motion.div
                  key="series"
                  initial={reduce ? false : { opacity: 0, y: 10 }}
                  animate={{ opacity: 1, y: 0 }}
                  exit={{ opacity: 0, y: -6, transition: { duration: reduce ? 0 : 0.1 } }}
                  transition={{ duration: reduce ? 0 : 0.2, ease: [0.2, 0.8, 0.2, 1] }}
                >
                  <div className="series-main">
                    <span className="series-cover">
                      <Cover src={series.cover_url} title={series.title} />
                    </span>
                    <div className="series-text">
                      {series.summary ? <Summary className="series-summary" text={series.summary} /> : <p className="series-summary muted small">{t('library.noDescription')}</p>}
                      {chips.length > 0 && (
                        <ul className="chips series-chips">
                          {chips.map((c) => (
                            <li key={c} className="chip">
                              {c}
                            </li>
                          ))}
                        </ul>
                      )}
                      <dl className="series-facts">
                        {facts.map((f) => (
                          <div key={f.label} className="series-fact">
                            <dt>{f.label}</dt>
                            <dd>{f.value}</dd>
                          </div>
                        ))}
                      </dl>
                      {books && books.length > 0 && (
                        <div className="series-read">
                          {allRead ? (
                            <ConfirmButton
                              label={t('library.markAllUnread')}
                              question={t('library.markAllUnreadAsk')}
                              disabled={markAll.isPending}
                              onConfirm={() => markAll.mutate(false)}
                            />
                          ) : (
                            <button type="button" className="btn" disabled={markAll.isPending} onClick={() => markAll.mutate(true)}>
                              <CheckIcon />
                              {t('library.markAllRead')}
                            </button>
                          )}
                        </div>
                      )}
                    </div>
                  </div>
                  {vs && (
                    <VolumesBar
                      status={vs}
                      onShelf={books?.length ?? series.book_count}
                      lang={lang}
                      busy={request.isPending}
                      done={request.isSuccess ? { count: request.data.created.length, pending: vs.request_status === 'pending' } : null}
                      error={request.error}
                      onRequestAll={() => request.mutate(undefined)}
                    />
                  )}
                </motion.div>
              )}
            </AnimatePresence>
          </div>
        </motion.section>
      )}
      {q.isError && (
        <p className="error">{q.error instanceof ApiError && q.error.status === 404 ? t('library.notFound') : t('errors.network')}</p>
      )}
      <div ref={box} className="shelves">
        {rows.map((row, i) => {
          const range = rangeLabel(row)
          return (
            <section key={i} aria-label={range}>
              <div className="section-head">
                <h2 className="label">{range}</h2>
                {i === 0 && <span className="meta hint">{t('library.readHint')}</span>}
              </div>
              <Shelf
                gap={gap}
                entries={row.map((it) =>
                  it.type === 'book'
                    ? volumeEntry(it.book, t, canEdit ? (v) => setEditing({ type: 'book', id: v.id, title: v.title }) : undefined, volumeTo(it.book), it.book.id === band)
                    : slotEntry(it.slot, t, lang, (n) => request.mutate([n])),
                )}
              />
            </section>
          )
        })}
      </div>
      {editing && <EditSheet type={editing.type} id={editing.id} title={editing.title} onClose={() => setEditing(null)} />}
    </div>
  )
}

/** Summary of the gaps, the switch for fetching new volumes and the button that requests what is missing. */
function VolumesBar({ status: vs, onShelf, lang, busy, done, error, onRequestAll }: { status: VolumesStatus; onShelf: number; lang: string; busy: boolean; done: { count: number; pending: boolean } | null; error: unknown; onRequestAll: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const watch = useMutation({
    mutationFn: (on: boolean) => api('PUT', `/series/${vs.series_id}/watch`, { on }),
    onSettled: () => {
      qc.invalidateQueries({ queryKey: volumesKey(vs.series_id) })
      qc.invalidateQueries({ queryKey: watchedKey })
      qc.invalidateQueries({ queryKey: requestsKey })
    },
  })
  const missing = vs.missing.length
  const have = vs.total === null ? 0 : vs.owned.filter((n) => Number.isInteger(n) && n >= 1 && n <= vs.total!).length
  const next = vs.announced[0]
  if (vs.total === null && !next && missing === 0 && vs.requested.length === 0 && !vs.can_watch && !vs.watched) return null
  const nextDate = next ? formatRelease(next.date, lang) : ''
  return (
    <section className="vol-bar" aria-label={t('req.vol.section')}>
      <div className="vol-bar-text">
        {vs.total !== null ? <strong>{t('req.vol.have', { have, total: vs.total })}</strong> : <strong>{t('req.vol.onShelf', { count: onShelf })}</strong>}
        {vs.total === null && <span className="muted small">{t('req.vol.noTotal')}</span>}
        {next && (
          <span className="muted small">
            {nextDate ? t('req.vol.next', { number: next.number, date: nextDate }) : t('req.vol.announced')}
          </span>
        )}
      </div>
      <div className="vol-bar-ctl">
        {vs.can_watch ? (
          <div className="vol-watch">
            <span className="vol-watch-text">
              <span id="vol-watch-label">{t('req.watch.label')}</span>
              <span className="muted small">{t('req.watch.hint')}</span>
            </span>
            <button type="button" className="switch" role="switch" aria-checked={vs.watched} aria-labelledby="vol-watch-label" disabled={watch.isPending} onClick={() => watch.mutate(!vs.watched)} />
          </div>
        ) : (
          vs.watched && <p className="vol-watch-note muted small">{t('req.watch.passive')}</p>
        )}
        {missing > 0 && (
          <button type="button" className="btn primary" disabled={busy} onClick={onRequestAll}>
            {t('req.vol.requestMissing', { n: missing })}
          </button>
        )}
      </div>
      <p className="vol-bar-status" role="status">
        {watch.isError && <span className="error">{t('req.watch.failed')}</span>}
        {error != null && <span className="error">{errorText(t, error)}</span>}
        {done && done.count > 0 && !error && <span className="ok">{t(done.pending ? 'req.vol.requestedDonePending' : 'req.vol.requestedDone', { count: done.count })}</span>}
      </p>
    </section>
  )
}
