import { api, apiForm, type Paged } from '../../api'
import type { LibraryItem } from '../shelf/entries'

/** The cover of one work of an author, as the shelf uses it: the first volume of a series or a standalone volume. */
export type AuthorCover = { title: string; cover_url: string; cover_color: string }

/** One author in the authors view of a library (GET /libraries/{id}/authors). */
export type AuthorSummary = {
  id: number
  name: string
  /** Never empty: "Last, First" if the file did not say. */
  sort_name: string
  born: string | null
  died: string | null
  /** author, writer, artist, ... */
  roles: string[]
  series_count: number
  /** Volumes of their series plus their standalone volumes. */
  book_count: number
  /** At most three. */
  covers: AuthorCover[]
  /** Versioned address of the portrait, null if there is none. */
  portrait_url: string | null
}

export type AuthorDetail = {
  id: number
  name: string
  sort_name: string
  biography: string | null
  born: string | null
  died: string | null
  website: string | null
  roles: string[]
  portrait_url: string | null
  /** Where the portrait comes from: local (a file in the author folder), upload, wikipedia, openlibrary, anilist, comicvine; '' if none. */
  portrait_source: string
}

/** What the portrait endpoints answer after a change. */
export type PortraitState = { portrait_url: string | null; portrait_source: string; locked: boolean }

export const PORTRAIT_TYPES = ['image/png', 'image/jpeg', 'image/webp']
export const PORTRAIT_MAX_BYTES = 8 << 20

/** GET /authors/{id}: the author, the libraries their works are in, and the works as shelf items (all libraries mixed). */
export type AuthorPageData = {
  author: AuthorDetail
  libraries: { id: number; name: string; kind: 'book' | 'manga' | 'comic' }[]
  total: number
  items: LibraryItem[]
}

/** Authors of a library, sorted by sort name by the server. */
export function libraryAuthorsQuery(id: number) {
  return {
    queryKey: ['library', id, 'authors'] as const,
    queryFn: async (): Promise<AuthorSummary[]> => (await api<Paged<AuthorSummary>>('GET', `/libraries/${id}/authors`)).items,
  }
}

export function authorQuery(id: number) {
  return { queryKey: ['author', id] as const, queryFn: () => api<AuthorPageData>('GET', `/authors/${id}`), retry: false }
}

/** The four-digit year at the start of a date like "1948" or "1948-05-17"; '' if there is none. */
export function yearOf(date: string | null | undefined): string {
  return /^\s*(\d{4})/.exec(date ?? '')?.[1] ?? ''
}

/** "1948–2015", "1948–" (still alive as far as we know) or "–2015"; '' if neither is known. */
export function lifeYears(born: string | null, died: string | null): string {
  const b = yearOf(born)
  const d = yearOf(died)
  if (!b && !d) return ''
  return `${b}–${d}`
}

/** Letters for the monogram: first letters of the first and the last word ("Ursula K. Le Guin" gives UG); one for a single word. */
export function initials(name: string): string {
  const words = name
    .split(/[\s.]+/)
    .map((w) => w.replace(/^[^\p{L}\p{N}]+/u, ''))
    .filter(Boolean)
  if (words.length === 0) return '?'
  const first = Array.from(words[0])[0]
  if (words.length === 1) return first.toLocaleUpperCase()
  return (first + Array.from(words[words.length - 1])[0]).toLocaleUpperCase()
}

/** The letter an author is filed under: first letter of the sort name without accents, '#' for anything but A to Z. */
export function letterOf(sortName: string): string {
  const c = sortName
    .trim()
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .charAt(0)
    .toLocaleUpperCase()
  return /^[A-Z]$/.test(c) ? c : '#'
}

export function uploadPortrait(id: number, file: File): Promise<PortraitState> {
  const form = new FormData()
  form.append('file', file)
  return apiForm<PortraitState>('POST', `/authors/${id}/portrait`, form)
}

export const removePortrait = (id: number) => api<PortraitState>('DELETE', `/authors/${id}/portrait`)

export const refetchPortrait = (id: number) => api<PortraitState>('POST', `/authors/${id}/portrait/refetch`)

const HUES = [8, 28, 44, 96, 160, 196, 224, 268, 322]

/** A calm hue (degrees) for the cover of an author, the same one every time. */
export function hueOf(name: string): number {
  let h = 0
  for (const c of name) h = (h * 31 + (c.codePointAt(0) ?? 0)) >>> 0
  return HUES[h % HUES.length]
}
