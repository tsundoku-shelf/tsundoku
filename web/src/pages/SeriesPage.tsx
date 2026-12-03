import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'
import { api, ApiError, type Book, type Series } from '../api'
import { atLeast, useAuth } from '../auth'
import { EditSheet } from '../components/metadata/EditSheet'
import { Cover } from '../components/shelf/Cover'
import { slotEntry, volumeEntry, type VolumeSlot } from '../components/shelf/entries'
import { Shelf } from '../components/shelf/Shelf'
import { splitRows, useWidth } from '../components/shelf/rows'
import { COMPACT_QUERY, shelfMetrics, useMedia } from '../components/shelf/spines'
import { PencilIcon } from '../components/icons'
import { formatRelease, isActiveVolume, requestsKey, volumesKey, watchedKey, type VolumesStatus } from '../requests'
import { BackButton } from './BackButton'
import { errorText } from './errors'

const PER_ROW = 9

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
  const rows = useMemo(() => {
    const m = shelfMetrics(compact)
    return splitRows(items, width, () => m.cover, m.gap, m.pad, PER_ROW)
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
  const series = q.data?.series
  const next = useMemo(() => (books ? nextToRead(books) : null), [books])
  const read = books?.filter((b) => (b.progress?.percent ?? 0) >= 0.999).length ?? 0

  const starts = rows.map((_, i) => rows.slice(0, i).reduce((n, r) => n + r.length, 1))
  const chips: { text: string; accent?: boolean }[] = []
  if (series) {
    if (series.year) chips.push({ text: String(series.year) })
    if (series.publisher) chips.push({ text: series.publisher })
    if (series.status) chips.push({ text: t(`metadata.edit.option.status.${series.status}`), accent: true })
    for (const g of series.genres ?? []) chips.push({ text: g })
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
        <div className="page-actions">
          {series && canEdit && (
            <button type="button" className="btn" onClick={() => setEditing({ type: 'series', id: series.id, title: series.title })}>
              <PencilIcon />
              {t('metadata.edit.open')}
            </button>
          )}
          {next && (
            <Link to={`/read/${next.book.id}`} className="btn primary">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M3 6c3-1 6-1 9 1 3-2 6-2 9-1v12c-3-1-6-1-9 1-3-2-6-2-9-1zM12 7v12" />
              </svg>
              {t(next.resume ? 'library.continueReading' : 'library.startReading')}
            </Link>
          )}
        </div>
      </div>
      {series && (series.summary || chips.length > 0) && (
        <section className="series-card" aria-label={t('metadata.about')}>
          <span className="series-cover">
            <Cover src={series.cover_url} title={series.title} />
          </span>
          <div className="series-text">
            {series.summary && <p className="series-summary">{series.summary}</p>}
            {chips.length > 0 && (
              <ul className="chips series-chips">
                {chips.map((c) => (
                  <li key={c.text} className={`chip${c.accent ? ' accent' : ''}`}>
                    {c.text}
                  </li>
                ))}
              </ul>
            )}
          </div>
        </section>
      )}
      {q.isError && (
        <p className="error">{q.error instanceof ApiError && q.error.status === 404 ? t('library.notFound') : t('errors.network')}</p>
      )}
      {series && vs && (
        <VolumesBar
          status={vs}
          lang={lang}
          busy={request.isPending}
          done={request.isSuccess ? { count: request.data.created.length, pending: vs.request_status === 'pending' } : null}
          error={request.error}
          onRequestAll={() => request.mutate(undefined)}
        />
      )}
      <div ref={box} className="shelves">
        {rows.map((row, i) => {
          const start = starts[i]
          return (
            <section key={i} aria-label={t('library.range', { from: start, to: start + row.length - 1 })}>
              <div className="section-head">
                <h2 className="label">{t('library.range', { from: start, to: start + row.length - 1 })}</h2>
                {i === 0 && <span className="meta">{t('library.readHint')}</span>}
              </div>
              <Shelf
                entries={row.map((it) =>
                  it.type === 'book'
                    ? volumeEntry(it.book, t, canEdit ? (v) => setEditing({ type: 'book', id: v.id, title: v.title }) : undefined)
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
function VolumesBar({ status: vs, lang, busy, done, error, onRequestAll }: { status: VolumesStatus; lang: string; busy: boolean; done: { count: number; pending: boolean } | null; error: unknown; onRequestAll: () => void }) {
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
        {vs.total !== null ? <strong>{t('req.vol.have', { have, total: vs.total })}</strong> : <span className="muted">{t('req.vol.noInfo')}</span>}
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
