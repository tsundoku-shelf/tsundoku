import { api, apiForm, type Paged } from '../../api/client'
import type { LibraryItem } from '../shelf/entries'

/** The cover of one work of an author, as the shelf uses it: the first volume of a series or a standalone volume. */
export type AuthorCover = { title: string; cover_url: string; cover_color: string }

/** One author in the authors view of a library (GET /libraries/{id}/authors). */
export type AuthorSummary = {
  id: number
  name: string
  /** How the library writes author names (naming_author); in the view of all libraries "Last, First" only if all of them say so. */
  display_name?: string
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
  /** How the libraries of the author write author names; see AuthorSummary. */
  display_name?: string
  sort_name: string
  biography: string | null
  born: string | null
  died: string | null
  website: string | null
  roles: string[]
  /** Other spellings of the name (renamed or merged authors); files that carry them lead to this author. */
  aliases: string[]
  portrait_url: string | null
  /** Where the portrait comes from: local (a file in the author folder), upload, wikipedia, openlibrary, anilist, comicvine; '' if none. */
  portrait_source: string
  /** False for a reader and for a librarian who lacks a library the author is also in; only an admin may change them then. */
  can_edit: boolean
}

/** What the portrait endpoints answer after a change. */
export type PortraitState = { portrait_url: string | null; portrait_source: string; locked: boolean }

export const PORTRAIT_TYPES = ['image/png', 'image/jpeg', 'image/webp']
/** An author in a list of merge candidates. */
export type AuthorBrief = {
  id: number
  name: string
  aliases: string[]
  portrait_url: string | null
  series_count: number
  book_count: number
  libraries: { id: number; name: string; kind: string }[]
  /** Only in suggestions: same words in any order, a spelling variant, or the same surname with initials. */
  match?: 'same' | 'similar' | 'initials'
}

export type DuplicateGroup = { likely: boolean; authors: AuthorBrief[] }

export type AuthorPatch = Partial<{ name: string; sort_name: string; biography: string; born: string; died: string; website: string }>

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

/** Authors of all libraries the user may see (of one kind, if given), each author once, sorted by sort name by the server. */
export function allAuthorsQuery(kind?: 'book' | 'manga' | 'comic') {
  return {
    queryKey: ['authors', kind ?? 'all'] as const,
    queryFn: async (): Promise<AuthorSummary[]> => (await api<Paged<AuthorSummary>>('GET', kind ? `/authors?kind=${kind}` : '/authors')).items,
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

/** Book cloths: oxblood, bottle green, navy, ochre, slate, plum, teal, sand, charcoal (hue, saturation %, lightness %). */
const CLOTHS: [number, number, number][] = [
  [352, 50, 27],
  [152, 40, 24],
  [220, 48, 27],
  [38, 66, 42],
  [205, 18, 38],
  [300, 30, 28],
  [184, 50, 25],
  [38, 42, 70],
  [30, 6, 23],
]

/** The cloth of an author's cover as CSS custom properties (Papier): the same one every time, and a cream or dark brown ink that reads on it. */
export function clothOf(name: string): Record<string, string> {
  let h = 0
  for (const c of name) h = (h * 31 + (c.codePointAt(0) ?? 0)) >>> 0
  const [hue, sat, lig] = CLOTHS[h % CLOTHS.length]
  return { '--mh': String(hue), '--ms': `${sat}%`, '--ml': `${lig}%`, '--mi': lig < 50 ? '#efdfb4' : '#4a3512' }
}

/** What stands on a narrow cover: the family name. The part of the sort name before the comma ("Last, First") if there is one, else the last word
 * of the name; parenthesised parts and a trailing "of Place" are dropped. */
export function surnameOf(name: string, sortName = ''): string {
  const clean = (s: string) => s.replace(/\([^)]*\)/g, ' ').replace(/\s+of\s+.+$/i, '').replace(/\s+/g, ' ').trim()
  if (sortName.includes(',')) {
    const before = clean(sortName.split(',')[0])
    if (before) return before
  }
  const words = clean(name).split(' ').filter(Boolean)
  return words[words.length - 1] ?? name
}

/** An author's name in natural order. Some files store "Last, First"; with exactly one comma that is turned around ("Sanderson, Brandon"
 * gives "Brandon Sanderson"). Display only: the stored name and the sort name are not touched. */
export function displayName(name: string): string {
  const parts = name.split(',')
  if (parts.length !== 2) return name.trim()
  const [last, first] = parts.map((p) => p.trim())
  return last && first ? `${first} ${last}` : name.trim()
}

/** The name to show: the one the library asks for (display_name), else the stored name in natural order. */
export const shownName = (a: { name: string; display_name?: string }): string => a.display_name || displayName(a.name)

/** What a rename or merge changes: the author page, the lists and everything that shows author names. */
export function authorsChanged(qc: { invalidateQueries: (o: { queryKey: readonly unknown[] }) => unknown }) {
  for (const key of [['author'], ['library'], ['libraries'], ['authors'], ['series'], ['book'], ['books'], ['search']]) qc.invalidateQueries({ queryKey: key })
}

export const patchAuthor = (id: number, patch: AuthorPatch) => api<{ id: number }>('PATCH', `/authors/${id}`, patch)

export const mergeAuthors = (target: number, from: number[], name?: string) => api<{ id: number }>('POST', `/authors/${target}/merge`, { from, name })

export const removeAlias = (id: number, alias: string) => api('DELETE', `/authors/${id}/aliases/${encodeURIComponent(alias)}`)

export function duplicatesOfQuery(id: number) {
  return { queryKey: ['authors', 'duplicates', id] as const, queryFn: async () => (await api<{ items: AuthorBrief[] }>('GET', `/authors/${id}/duplicates`)).items }
}

export function authorSearchQuery(q: string) {
  return { queryKey: ['authors', 'search', q] as const, queryFn: async () => (await api<{ items: AuthorBrief[] }>('GET', `/authors/search?q=${encodeURIComponent(q)}`)).items }
}

export function libraryDuplicatesQuery(id: number, enabled: boolean) {
  return { queryKey: ['library', id, 'authors', 'duplicates'] as const, enabled, queryFn: async () => (await api<{ groups: DuplicateGroup[] }>('GET', `/libraries/${id}/authors/duplicates`)).groups }
}
