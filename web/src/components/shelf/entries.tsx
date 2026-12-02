import type { TFunction } from 'i18next'
import { Link } from 'react-router'
import { PencilIcon } from '../icons'
import type { Book, Series } from '../../api'
import { Cover } from './Cover'
import { SeriesBundle } from './SeriesBundle'
import type { ShelfEntry } from './Shelf'
import { spineCount } from './spines'

/** Item of a library shelf: a series bundle or a standalone volume. */
export type LibraryItem = { type: 'series'; series: Series } | { type: 'book'; book: Book }

const COVER_WIDTH = 'calc(var(--shelf-h) * 2 / 3)'
/** Even a one-spine bundle gets this much room, so its tag stays readable. */
const MIN_WIDTH = 76

/** A cover that opens the reader. */
function readCover(book: Book, t: TFunction, badge?: string) {
  return (
    <Link to={`/read/${book.id}`} className="cover-link" aria-label={t('library.readVolume', { title: book.title })}>
      <Cover src={book.cover_url} title={book.title} badge={badge} className="cover-lift" />
    </Link>
  )
}

/** Upper bound of the item's width in px at the default shelf height, for packing rows. */
export function itemSize(item: LibraryItem) {
  if (item.type === 'book') return 100
  const n = spineCount(item.series)
  return Math.max(MIN_WIDTH, n * 26 + (n - 1) * 3)
}

export function itemKey(item: LibraryItem) {
  return item.type === 'series' ? `s${item.series.id}` : `b${item.book.id}`
}

/** "3" or "3.5"; volume numbers can be fractional. */
export function volumeNumber(n: number | null) {
  return n === null ? undefined : String(Number.isInteger(n) ? n : Math.round(n * 10) / 10)
}

export function libraryEntry(item: LibraryItem, t: TFunction, open: (seriesId: number) => void): ShelfEntry {
  if (item.type === 'series') {
    const s = item.series
    const n = spineCount(s)
    return {
      key: itemKey(item),
      width: `max(${MIN_WIDTH}px, calc(${n} * 26px + ${n - 1} * var(--spine-gap)))`,
      node: <SeriesBundle series={s} onOpen={() => open(s.id)} />,
      tag: { text: t('library.volumes', { count: s.book_count }) },
    }
  }
  const b = item.book
  return {
    key: itemKey(item),
    width: COVER_WIDTH,
    node: readCover(b, t),
    tag: { text: b.format.toUpperCase(), progress: b.progress?.percent },
  }
}

/** A volume on a shelf; librarians get a small button that opens the metadata editor. */
export function volumeEntry(book: Book, t: TFunction, onEdit?: (book: Book) => void): ShelfEntry {
  return {
    key: book.id,
    width: COVER_WIDTH,
    node: onEdit ? (
      <>
        {readCover(book, t, volumeNumber(book.number))}
        <button type="button" className="vol-edit" onClick={() => onEdit(book)} aria-label={t('metadata.edit.editVolume', { title: book.title })}>
          <PencilIcon />
        </button>
      </>
    ) : (
      readCover(book, t, volumeNumber(book.number))
    ),
    tag: book.progress ? { text: `${Math.round(book.progress.percent * 100)}%`, progress: book.progress.percent } : undefined,
  }
}
