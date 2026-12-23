import type { TFunction } from 'i18next'
import type { Book } from '../api/books'
import { volumeNumber } from './shelf/entries'

/** The volumes before and after `id` in the series order. */
export function neighbours(list: Book[], id: number) {
  const i = list.findIndex((b) => b.id === id)
  return { prev: i > 0 ? list[i - 1] : null, next: i >= 0 && i < list.length - 1 ? list[i + 1] : null }
}

/** "Volume 3 · Series · Authors" */
export function bookMeta(book: Book, t: TFunction) {
  const number = volumeNumber(book.number)
  const authors = book.authors.map((a) => a.display_name || a.name).join(', ')
  return [number && t('book.volume', { n: number }), book.series_title, authors].filter(Boolean).join(' · ')
}

/** Where a volume's details are: the series card for a volume in a series, else the book's own page. */
export function bookDetailPath(book: Pick<Book, 'id' | 'series_id'>) {
  return book.series_id != null ? `/series/${book.series_id}?band=${book.id}` : `/book/${book.id}`
}
