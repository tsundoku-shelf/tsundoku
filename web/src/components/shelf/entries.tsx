import type { TFunction } from 'i18next'
import { Link, type To } from 'react-router'
import { PencilIcon } from '../icons'
import { bookTarget, volumeCaption } from '../boards/logic'
import type { Book, Series } from '../../api/books'
import { formatRelease, type RequestStatus } from '../../api/requests'
import { toggleProps, type QuickTarget, type QuickToggle } from '../quickRead'
import { Cover } from './Cover'
import { SeriesBundle } from './SeriesBundle'
import type { ShelfEntry } from './Shelf'
import { fitSpines, shelfMetrics, spineCount, type SpineFit } from './spines'
import { readCounts } from './hideRead'
import { isRtl, readState } from './traces'
import { shortVolumeTitle, volumeDisplayTitle } from './volumeTitle'

/** Item of a library shelf: a series bundle or a standalone volume. */
export type LibraryItem = { type: 'series'; series: Series; fit?: SpineFit } | { type: 'book'; book: Book }

/** Narrows a long series to the row width (see fitSpines); other items are returned as they are. */
export function fitItem(item: LibraryItem, width: number, compact: boolean): LibraryItem {
  if (item.type !== 'series' || item.series.one_shot || item.series.book_count === 0 || !width) return item
  const m = shelfMetrics(compact)
  const fit = fitSpines(spineCount(item.series), width - m.pad, compact)
  return fit ? { ...item, fit } : item
}

const COVER_WIDTH = 'calc(var(--shelf-h) * 2 / 3)'

/** A cover that opens the detail of the volume (the page, or `to`); reading starts from there. With `traces` it shows
 * the reading state (ribbon, dog-ear, sheen); `rtl` puts the traces on the manga side. */
function readCover(book: Book, t: TFunction, to: To = `/book/${book.id}`, current = false, traces = true, rtl = isRtl(book), name = book.title) {
  return (
    <Link to={to} className="cover-link" aria-current={current || undefined} aria-label={t('library.openVolume', { title: name })}>
      <Cover src={book.cover_url} title={book.title} traces={traces ? { state: readState(book), rtl, id: book.id } : undefined} />
    </Link>
  )
}

/** Upper bound of the item's width in px at the default shelf height, for packing rows. */
export function itemSize(item: LibraryItem, compact = false) {
  const m = shelfMetrics(compact)
  if (item.type === 'book' || item.series.one_shot || item.series.book_count === 0) return m.cover
  const n = item.fit?.shown ?? spineCount(item.series)
  if (item.fit) return item.fit.w
  return Math.max(m.minItem, n * m.spine + (n - 1) * 3)
}

export function itemKey(item: LibraryItem) {
  return item.type === 'series' ? `s${item.series.id}` : `b${item.book.id}`
}

/** "3" or "3.5"; volume numbers can be fractional. */
export function volumeNumber(n: number | null) {
  return n === null ? undefined : String(Number.isInteger(n) ? n : Math.round(n * 10) / 10)
}

/** The toggle of a single volume or book, under its cover. */
function bookToggle(book: Book, t: TFunction, title: string, onToggle?: QuickToggle) {
  if (!onToggle) return undefined
  const target: QuickTarget = { kind: 'book', id: book.id, seriesId: book.series_id, title }
  return toggleProps(t, target, readState(book) === 'read', onToggle)
}

/** `traces` shows the reading state on standalone covers; leave it off where the list carries no progress (search).
 * With `onToggle` the tag marks the item (a bundle: the whole series) read or unread. */
export function libraryEntry(item: LibraryItem, t: TFunction, open: (seriesId: number) => void, traces = true, onToggle?: QuickToggle): ShelfEntry {
  if (item.type === 'series') {
    const s = item.series
    const one = s.one_shot
    if (one) {
      // A one-shot stands like a standalone volume: its whole cover, which leads to the volume on the series page.
      const toggle = bookToggle(one, t, s.title, onToggle)
      const text = one.authors?.[0]?.display_name || one.authors?.[0]?.name || s.author || (toggle ? one.format.toUpperCase() : '')
      return {
        key: itemKey(item),
        width: COVER_WIDTH,
        node: readCover(one, t, `/series/${s.id}?band=${one.id}`, false, traces, isRtl(one, s)),
        tag: { title: s.title, wrap: true, text, progress: one.progress?.percent, toggle },
      }
    }
    if (s.book_count === 0) {
      // Created through the request search, nothing there yet: there are no spines to show, so its cover stands in.
      return {
        key: itemKey(item),
        width: COVER_WIDTH,
        node: (
          <Link to={`/series/${s.id}`} className="cover-link" aria-label={s.title}>
            <Cover src={s.cover_url} title={s.title} />
          </Link>
        ),
        tag: { title: s.title, wrap: true, text: t('library.noVolumesYet') },
      }
    }
    const n = item.fit?.shown ?? spineCount(s)
    const { done, total } = readCounts(s)
    const toggle = onToggle && toggleProps(t, { kind: 'series', id: s.id, title: s.title }, total > 0 && done === total, onToggle, { read: done, total })
    return {
      key: itemKey(item),
      width: item.fit ? `${item.fit.w}px` : `max(var(--min-item), calc(${n} * var(--sw) + ${n - 1} * var(--spine-gap)))`,
      node: <SeriesBundle series={s} fit={item.fit} onOpen={() => open(s.id)} />,
      tag: { title: s.title, wrap: n <= 2, text: t('library.volumes', { count: s.book_count }), toggle },
    }
  }
  // A single volume of a series (on a board) is named after the series and leads to the series page.
  const b = item.book
  const name = volumeCaption(b)
  return {
    key: itemKey(item),
    width: COVER_WIDTH,
    node: readCover(b, t, bookTarget(b), false, traces, isRtl(b), name),
    tag: { title: name, wrap: true, text: b.authors?.[0]?.display_name || b.authors?.[0]?.name || b.format.toUpperCase(), progress: b.progress?.percent, toggle: bookToggle(b, t, name, onToggle) },
  }
}

/** A volume on a shelf; `detailTo` is where its cover leads (default: the detail page), and librarians get a small
 * button that opens the metadata editor. With `seriesTitle` (the series page) the title of the volume, shortened by the
 * series name, stands under the number; where the book's own title is empty or generic ("Band 3"), `knownTitle` (the
 * title providers know for that number) stands there instead. */
export function volumeEntry(book: Book, t: TFunction, onEdit?: (book: Book) => void, detailTo?: To, selected = false, rtl = isRtl(book), traces = true, seriesTitle?: string | null, knownTitle?: string | null, onToggle?: QuickToggle): ShelfEntry {
  const own = seriesTitle === undefined ? null : shortVolumeTitle(book.title, seriesTitle, book.number)
  const volTitle = seriesTitle === undefined ? null : volumeDisplayTitle(book.title, seriesTitle, knownTitle, book.number)
  return {
    key: book.id,
    selected,
    width: COVER_WIDTH,
    node: onEdit ? (
      <>
        {readCover(book, t, detailTo, selected, traces, rtl)}
        <button type="button" className="vol-edit" onClick={() => onEdit(book)} aria-label={t('metadata.edit.editVolume', { title: book.title })}>
          <PencilIcon />
        </button>
      </>
    ) : (
      readCover(book, t, detailTo, selected, traces, rtl)
    ),
    tag: { text: volumeNumber(book.number) ?? '–', read: (book.progress?.percent ?? 0) >= 0.999, progress: book.progress?.percent, volTitle: volTitle ?? undefined, volTitleFull: volTitle ? (own ? book.title : knownTitle ?? undefined) : undefined, toggle: bookToggle(book, t, book.title, onToggle) },
  }
}

/** A place on a series shelf for a volume that is not there (yet). */
export type VolumeSlot =
  | { kind: 'missing'; number: number; title?: string }
  | { kind: 'extra'; number: number; date: string; title?: string }
  | { kind: 'requested'; number: number; status: RequestStatus; progress: number | null; title?: string }
  | { kind: 'announced'; number: number; date: string; fetch: boolean; title?: string }

/** Text on a slot, and the state it stands for. */
export function slotLabel(slot: VolumeSlot, t: TFunction, lang: string): string {
  switch (slot.kind) {
    case 'missing':
      return t('req.vol.missing')
    case 'extra': {
      const date = formatRelease(slot.date, lang)
      return date ? t('req.extras.labelDate', { date }) : t('req.extras.label')
    }
    case 'requested':
      if (slot.status === 'downloading') return t('req.vol.downloading', { percent: Math.round((slot.progress ?? 0) * 100) })
      if (slot.status === 'importing') return t('req.vol.importing')
      return t(slot.status === 'pending' ? 'req.vol.pending' : 'req.vol.queued')
    case 'announced': {
      const date = formatRelease(slot.date, lang)
      if (!date) return t(slot.fetch ? 'req.vol.announcedFetch' : 'req.vol.announced')
      return t(slot.fetch ? 'req.vol.outFetch' : 'req.vol.out', { date })
    }
  }
}

/** A dashed slot for a missing volume (with a Request button under the board), a slot with progress for one that is
 * being fetched, a dotted one for a volume that is announced. */
export function slotEntry(slot: VolumeSlot, t: TFunction, lang: string, onRequest?: (number: number) => void): ShelfEntry {
  const number = volumeNumber(slot.number) ?? ''
  const label = slotLabel(slot, t, lang)
  const tone = slot.kind === 'missing' || slot.kind === 'extra' ? 'miss' : slot.kind === 'requested' ? 'load' : 'soon'
  const progress = slot.kind === 'requested' && slot.status === 'downloading' ? slot.progress : null
  return {
    key: `slot${slot.number}`,
    width: COVER_WIDTH,
    node: (
      <div className={`slot slot-${tone}`} role="group" aria-label={slot.title ? t('req.vol.slotAriaTitled', { number, title: slot.title, state: label }) : t('req.vol.slotAria', { number, state: label })} title={slot.title}>
        <span className="slot-no">{number}</span>
        {slot.title && <span className="slot-title">{slot.title}</span>}
        <span className="slot-label">{label}</span>
        {progress !== null && (
          <span className="bar slot-bar" aria-hidden="true">
            <span style={{ width: `${Math.round(progress * 100)}%` }} />
          </span>
        )}
      </div>
    ),
    below:
      (slot.kind === 'missing' || slot.kind === 'extra') && onRequest ? (
        <button type="button" className="btn slot-btn" aria-label={t('req.vol.requestAria', { number })} onClick={() => onRequest(slot.number)}>
          {t('req.vol.request')}
        </button>
      ) : undefined,
  }
}
