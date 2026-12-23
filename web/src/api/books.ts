import { api } from './client'
import type { Library } from './libraries'

/** name is the stored name (edit that); display_name is how the library of the book writes author names. */
export type Author = { id: number; name: string; display_name?: string; role: string }

export type Progress = { percent: number; updated_at: string }

export type Series = {
  /** The only volume of a one-shot (see the server's library.IsOneShot); only in shelf lists. The shelf shows it like a standalone volume. */
  one_shot?: Book
  id: number
  library_id: number
  title: string
  author: string | null
  /** The author the series is filed under; the name links to /author/:id. */
  author_id?: number | null
  year: number | null
  status: string | null
  total_volumes: number | null
  summary?: string | null
  publisher?: string | null
  language?: string | null
  genres?: string[]
  tags?: string[]
  book_count: number
  /** Kind of the series' library. */
  library_kind?: 'book' | 'manga' | 'comic'
  cover_url: string
  /** "rtl" for manga; null or absent: the library's default (manga: right to left). */
  reading_direction?: string | null
  /** Cover URLs of every volume (by volume number; the hover fan uses the first FAN_MAX); "" where a volume has no cover. Series lists only. */
  volume_covers?: string[]
  /** Cover colours ("#rrggbb", "" if unknown) of every volume (one spine each). Series lists only. */
  volume_colors?: string[]
  /** Titles of every volume ("" for none); shown on colour spines. Series lists only. */
  volume_titles?: string[]
  /** The user's progress (0..1, 1 when completed) in every volume, in the same order; absent when all are 0. Series lists only. */
  volume_progress?: number[]
  /** Version of the series picture (a wide image, banner.* / fanart.* or AniList), 0 or absent: none. Fetch it from /series/{id}/banner?v=<banner>. */
  banner?: number
  /** Where the picture comes from: "upload", "file", a provider ID, "generated" or "". */
  banner_source?: string
  /** Where the motif of the picture is, [x, y] as fractions (0..1) of its width and height; absent until worked out. The shelf crops around it. */
  banner_focus?: [number, number]
  /** Width / height of the picture (present with banner_focus). */
  banner_aspect?: number
}

export type Book = {
  id: number
  library_id: number
  series_id: number | null
  title: string
  number: number | null
  format: string
  /** Read from the file, not editable. */
  page_count: number | null
  /** page_count is an estimate: the e-book has no fixed pages. */
  page_count_estimated?: boolean
  size_bytes?: number
  year: number | null
  cover_url: string
  /** Dominant colour of the cover ("#rrggbb"), "" if there is no cover or no colour yet. */
  cover_color?: string
  authors: Author[]
  series_title: string | null
  library_kind: Library['kind']
  progress?: Progress
  /** Only set by GET /books/{id}. */
  release_date?: string | null
  publisher?: string | null
  language?: string | null
  isbn?: string | null
  summary?: string | null
  age_rating?: string | null
  genres?: string[]
}

/** GET /books/spotlight; the endpoint answers 204 (no body) when nothing qualifies. */
export type SpotlightBook = Book & { summary?: string | null }
export type Spotlight = { book: SpotlightBook; series: Series | null }

/** PUT /books/{id}/read: marks a book as read or unread; answers with the new stored progress (null if unread without any). */
export function markRead(bookId: number, read: boolean) {
  return api<{ percent: number; completed: boolean; locator: string; updated_at: string } | null>('PUT', `/books/${bookId}/read`, { read })
}

/** The stored progress of one book; a book without any has locator "" and percent 0. */
export type ProgressState = { book_id: number; locator: string; percent: number; completed: boolean }

/** PUT /series/{id}/read: the same for every volume of the series the user can see; `changed` is how many volumes were touched,
 * `previous` their state before. */
export function markSeriesRead(seriesId: number, read: boolean) {
  return api<{ changed: number; previous: ProgressState[] }>('PUT', `/series/${seriesId}/read`, { read })
}

/** GET /books/{id}/progress, as a state that can be restored. */
export async function getProgressState(bookId: number): Promise<ProgressState> {
  const p = await api<{ percent: number; completed: boolean; locator: string } | null>('GET', `/books/${bookId}/progress`)
  return { book_id: bookId, locator: p?.locator ?? '', percent: p?.percent ?? 0, completed: p?.completed ?? false }
}

/** PUT /progress/restore: puts earlier states back (the undo of marking read or unread). */
export function restoreProgress(items: ProgressState[]) {
  return api('PUT', '/progress/restore', { items })
}
