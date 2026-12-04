import { useQuery } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { api } from './api'

/** What a series or a volume is, as far as the metadata API is concerned. */
export type TargetType = 'series' | 'book'

/** The segment of the API path: series and books. */
export const base = (type: TargetType, id: number) => `/${type === 'series' ? 'series' : 'books'}/${id}`

export type Person = { name: string; role: string }

export type SearchProviderRef = { id: string; name: string; scraper: boolean; series_via_books?: boolean }

/** GET/PATCH /series|books/{id}/metadata: values with the origin and lock of every field. */
export type MetadataEntry = {
  target_type: TargetType
  id: number
  library_id: number
  values: Record<string, unknown>
  /** "file", "nfo", "manual" or a provider ID; only fields that have a value. */
  origins: Record<string, string>
  locked: string[]
  cover_url: string
  roles: string[]
  fields: string[]
  search_providers: SearchProviderRef[]
}

export type Candidate = {
  provider: string
  external_id: string
  title: string
  alt_titles?: string[]
  authors?: string[]
  year?: number
  isbns?: string[]
  /** Address at the provider; to be sent back when the cover is chosen. */
  cover_url?: string
  /** The same image through our server, the only place the page may load it from. */
  cover_proxy?: string
  summary?: string
  url?: string
  publisher?: string
  language?: string
  pages?: number
  /** Hardcover, Paperback, E-Book, Audiobook, ... */
  format?: string
  series?: string
  series_index?: number
  /** Volumes of the series (a series hit) or of the series a book belongs to. */
  series_count?: number
  score: number
}

export type ReviewItem = {
  target_type: TargetType
  target_id: number
  title: string
  cover_url: string
  provider: string
  score: number
  /** Books of the series in the library (of the book's series for a book). */
  local_count?: number
  candidates: Candidate[]
}

export const entryKey = (type: TargetType, id: number) => ['metadata', 'entry', type, id] as const
export const reviewKey = (libraryId: number) => ['metadata', 'review', libraryId] as const

export function useEntry(type: TargetType, id: number, enabled = true) {
  return useQuery({ queryKey: entryKey(type, id), queryFn: () => api<MetadataEntry>('GET', `${base(type, id)}/metadata`), enabled })
}

/** Number of matches in a library that wait for a decision; only asked for librarians and admins. */
export function usePendingCount(libraryId: number, enabled: boolean) {
  return useQuery({
    queryKey: [...reviewKey(libraryId), 'count'],
    queryFn: async () => (await api<{ total: number }>('GET', `/libraries/${libraryId}/metadata/review?limit=1`)).total,
    enabled,
    refetchInterval: 30_000,
  })
}

/** Shown next to a value: where it came from. */
export function originLabel(t: TFunction, origin: string, providers: { id: string; name: string }[] = []) {
  if (origin === 'file' || origin === 'nfo' || origin === 'manual') return t(`metadata.origin.${origin}`)
  return providers.find((p) => p.id === origin)?.name ?? providerName(origin)
}

/** Cover URLs of covers changed in this session get a version, because the server lets browsers keep covers for an hour. */
const versions = new Map<string, number>()
export function bustCover(url: string) {
  versions.set(url, Date.now())
}
export function coverSrc(url: string) {
  const v = versions.get(url)
  return v ? `${url}?v=${v}` : url
}

/** Shows a candidate's year, authors and provider on one line. */
export function candidateMeta(c: Candidate, providerName: string) {
  return [c.year || null, c.authors?.slice(0, 3).join(', ') || null, providerName].filter(Boolean).join(' · ')
}


/** Providers' display names, for the labels; unknown IDs are shown capitalised. */
export function providerName(id: string) {
  const names: Record<string, string> = {
    openlibrary: 'Open Library', dnb: 'DNB', googlebooks: 'Google Books', hardcover: 'Hardcover', isbndb: 'ISBNdb',
    goodreads: 'Goodreads', amazon: 'Amazon', kobo: 'Kobo', anilist: 'AniList', mangadex: 'MangaDex',
    mangaupdates: 'MangaUpdates', comicvine: 'ComicVine', metron: 'Metron',
  }
  return names[id] ?? id.charAt(0).toUpperCase() + id.slice(1)
}
