import { useQuery } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { api } from './client'
import type { MediaKind } from './libraries'
import i18n from '../i18n'
import { relativeTimeByUnit } from '../lib/relativeTime'

/** One input of a provider's credentials form. With several fields the credentials are sent as a JSON object keyed by name. */
export type CredentialField = { name: string; label: string; secret: boolean }

/** A choice of a provider (a store, a language), rendered as a select. An empty value means "default". */
export type SettingField = { name: string; default: string; options: { value: string; label: string }[] }

/** GET/PUT /metadata/settings (admin): options of the metadata service as a whole. */
export type MetadataSettings = { prefer_plot_summaries: boolean }

/** An entry of GET /metadata/providers (admin). The key itself is never sent, only whether one is stored. */
export type MetadataProvider = {
  id: string
  name: string
  description: string
  key_url: string
  paid: boolean
  default_enabled: boolean
  media_types: MediaKind[]
  enabled: boolean
  requires_credentials: boolean
  credentials_set: boolean
  /** The inputs of the credentials form; one API key unless the provider needs more (Metron: username and password). */
  credential_fields: CredentialField[]
  /** Reads web pages instead of an API: off by default, may break, may be against the site's terms. */
  scraper: boolean
  /** Options the provider declares; the chosen values are in settings. */
  setting_fields: SettingField[]
  settings: Record<string, unknown>
  /** Position per media type, 0 = asked first. */
  priority: Partial<Record<MediaKind, number>>
}

/** GET /metadata/jobs */
export type MetadataJobs = {
  queue: { queued: number; delayed: number; running: number; failed: number; writeback: number }
  idle: boolean
  refresh_interval_hours: number
}

/** What a series or a volume is, as far as the metadata API is concerned. */
export type TargetType = 'series' | 'book'

/** The segment of the API path: series and books. */
export const base = (type: TargetType, id: number) => `/${type === 'series' ? 'series' : 'books'}/${id}`

export type Person = { name: string; role: string }

export type SearchProviderRef = { id: string; name: string; scraper: boolean; series_via_books?: boolean; series_count_in_details?: boolean }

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
  /** Books only: the title of their series. */
  series_title?: string
  fields: string[]
  search_providers: SearchProviderRef[]
  /** Series only: the series picture. */
  banner?: SeriesBanner
  /** Providers the entry is matched with (auto or confirmed), newest first. */
  matches: ProviderMatch[]
}

/** One provider match of an entry; matched_at is RFC 3339 or null. */
export type ProviderMatch = { provider: string; status: string; matched_at: string | null }

/** "3 days ago" in the language of the interface; empty for an invalid date. */
export function relativeTime(iso: string, now = Date.now()) {
  return relativeTimeByUnit(iso, i18n.language, now, '')
}

/** Where the series picture comes from: "upload", "file" (a picture file in the folder), a provider ID, "generated" (cut from a cover) or "" (none). */
export type SeriesBanner = {
  version: number
  source: string
  /** The volume a generated picture was cut from. */
  book_id: number
  can_generate: boolean
  /** The picture is also written into the series folder (managed library with write-back). */
  writeback: boolean
  /** Volumes with a cover, in order. */
  volumes: { id: number; number: number | null; title: string }[]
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
  /** Proves cover_url was offered by the server for this entry; PUT .../cover needs it. */
  cover_sig?: string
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
  /** Series hits: ongoing, ended, hiatus or cancelled where the provider says. */
  status?: string
  /** Series details: the volumes the provider lists. */
  volumes?: CandidateVolume[]
  /** How well the evidence says this is the entry looked for, 0..1 ("Übereinstimmung"). */
  score: number
  /** How much the record says about itself, 0..1; only orders hits of equal score. */
  completeness?: number
  /** Score plus a little for completeness; the order of the hits. Absent in matches stored before it existed. */
  rank?: number
  /** What each signal found out; unknown signals are not listed. */
  reasons?: MatchReason[]
}

export type MatchSignal = 'title' | 'series' | 'author' | 'year' | 'isbn' | 'language' | 'publisher' | 'volumes' | 'volume_number' | 'media' | 'agreement'
export type MatchVerdict = 'match' | 'partial' | 'mismatch'
export type MatchReason = { signal: MatchSignal; verdict: MatchVerdict }

/** Orders hits best first: by rank (score plus completeness), else by score. */
export const byRank = (x: Candidate, y: Candidate) => (y.rank ?? y.score) - (x.rank ?? x.score)

export type CandidateVolume = { number: number; title?: string; year?: number }

export type ReviewItem = {
  target_type: TargetType
  target_id: number
  title: string
  cover_url: string
  /** Providers with a pending suggestion for the entry. */
  providers: string[]
  /** Best score over the providers. */
  score: number
  /** Books of the series in the library (of the book's series for a book). */
  local_count?: number
  /** Candidates of all pending providers, best first. */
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

/** Server cover URLs carry "?v=<updated_at>", which changes with the cover. Covers changed in this session get a newer
 * version on top, so views still holding the old list data show the new image at once. The key is the URL without query. */
const versions = new Map<string, number>()
const withoutQuery = (url: string) => url.split('?')[0]
export function bustCover(url: string) {
  versions.set(withoutQuery(url), Date.now())
}
export function coverSrc(url: string) {
  const v = versions.get(withoutQuery(url))
  if (!v) return url
  // Replace an existing v, keep other parameters.
  const [path, query = ''] = url.split('?')
  const rest = query.split('&').filter((p) => p && !p.startsWith('v='))
  return `${path}?${[...rest, `v=${v}`].join('&')}`
}

/** Shows a candidate's year, authors and provider on one line. */
export function candidateMeta(c: Candidate, providerName: string) {
  return [c.year || null, c.authors?.slice(0, 3).join(', ') || null, providerName].filter(Boolean).join(' · ')
}


/** GET .../metadata/job: the lookup job of one entry (what a chosen match sets going). */
export type TargetJob = {
  state: 'none' | 'queued' | 'running' | 'retrying' | 'failed'
  kind?: string
  attempts?: number
  error?: string
  retry_in?: number
}

/** Follows the job of an entry once a second while it is pending. */
export function useTargetJob(type: TargetType, id: number, nonce: number, enabled: boolean) {
  return useQuery({
    queryKey: ['metadata', 'job', type, id, nonce],
    queryFn: () => api<TargetJob>('GET', `${base(type, id)}/metadata/job`),
    enabled,
    retry: false,
    gcTime: 0,
    refetchInterval: (q) => {
      const s = q.state.data?.state
      return s === 'none' || s === 'failed' ? false : 1000
    },
  })
}

const isEmpty = (v: unknown) => v == null || v === '' || v === 0 || (Array.isArray(v) && v.length === 0)

/** What a lookup changed: fields (and the cover) whose value or origin differs between two states of an entry. */
export function entryChanges(before: MetadataEntry, after: MetadataEntry) {
  const filled: string[] = []
  const changed: string[] = []
  for (const f of Object.keys(after.values)) {
    const a = after.values[f]
    const b = before.values[f]
    if (JSON.stringify(a) === JSON.stringify(b) && after.origins[f] === before.origins[f]) continue
    if (isEmpty(a)) continue
    ;(isEmpty(b) ? filled : changed).push(f)
  }
  const cover = after.origins.cover !== before.origins.cover
  return { filled, changed, cover, all: [...filled, ...changed] }
}

/** Providers' display names, for the labels; unknown IDs are shown capitalised. */
export function providerName(id: string) {
  const names: Record<string, string> = {
    openlibrary: 'Open Library', dnb: 'DNB', googlebooks: 'Google Books', hardcover: 'Hardcover', isbndb: 'ISBNdb',
    goodreads: 'Goodreads', amazon: 'Amazon', kobo: 'Kobo', anilist: 'AniList', mangadex: 'MangaDex',
    mangaupdates: 'MangaUpdates', kitsu: 'Kitsu', comicvine: 'ComicVine', metron: 'Metron',
    buecherserien: 'Bücherserien.de', applebooks: 'Apple Books', wikipedia: 'Wikipedia',
    // Removed provider; libraries still carry its values and matches.
    thalia: 'Thalia',
  }
  return names[id] ?? id.charAt(0).toUpperCase() + id.slice(1)
}

/**
 * The full record of a search candidate (the search answers carry an excerpt of the summary only).
 * Failures are not shown: the sheet keeps what the search delivered.
 */
export function candidateDetailsQuery(type: TargetType, id: number, c: Candidate, enabled = true) {
  const lang = (i18n.resolvedLanguage ?? '').slice(0, 2)
  return {
    queryKey: ['metadata', 'candidate', type, id, c.provider, c.external_id, lang],
    queryFn: () => api<Candidate>('GET', `${base(type, id)}/metadata/candidate?provider=${encodeURIComponent(c.provider)}&id=${encodeURIComponent(c.external_id)}&lang=${encodeURIComponent(lang)}`),
    enabled: enabled && !!c.provider && !!c.external_id,
    staleTime: 10 * 60_000,
    retry: false,
  }
}

export function useCandidateDetails(type: TargetType, id: number, c: Candidate, enabled = true) {
  return useQuery(candidateDetailsQuery(type, id, c, enabled))
}

/** The candidate with the details laid over it: only what the details have replaces what the search had. */
export function withDetails(c: Candidate, d: Candidate | undefined): Candidate {
  if (!d) return c
  const out: Candidate = { ...c }
  for (const k of ['alt_titles', 'authors', 'isbns', 'summary', 'url', 'publisher', 'language', 'pages', 'year', 'series', 'series_index', 'series_count', 'status', 'volumes', 'cover_url', 'cover_proxy', 'cover_sig'] as const) {
    const v = d[k]
    if (v !== undefined && v !== null && v !== '' && !(Array.isArray(v) && v.length === 0) && v !== 0) (out as Record<string, unknown>)[k] = v
  }
  return out
}

/** Providers that read web pages (slow, rate limited); mirrors `Scraper` in the provider infos. For lists that do not carry the flag. */
const scrapers = new Set(['amazon', 'buecherserien', 'goodreads', 'kobo'])
export const isScraper = (id: string) => scrapers.has(id)

/** A picture a provider offers for the series (GET /series/{id}/banner/candidates). */
export type BannerOffer = {
  provider: string
  provider_name: string
  external_id: string
  title: string
  /** Names the offer in POST /series/{id}/banner/choose. */
  token: string
  /** Where to show it from (our own server). */
  url: string
  width: number
  height: number
  /** The picture of the entry the series is matched with. */
  matched?: boolean
}


const GENERIC_VOLUME = /^(?:(?:band|bd|vol|volume|tome|tom|t|book|buch|teil|part|nr|no|n°|issue|livre|numero|número|volumen)\.?\s*)?#?\s*\d{1,4}(?:[.,]\d)?$|^第\s*\d{1,4}\s*[巻卷册冊集話话]$|^\d{1,4}\s*[巻卷册冊]$/i

/** True for a title that only says "volume N" ("Band 1", "Vol. 3", "#2", "第4巻", "7"), also with the series title in front. */
export function isGenericVolumeTitle(title: string, seriesTitle = '') {
  const t = title.trim()
  if (!t) return false
  if (GENERIC_VOLUME.test(t)) return true
  const s = seriesTitle.trim()
  return s !== '' && t.length > s.length && t.slice(0, s.length).toLowerCase() === s.toLowerCase() && GENERIC_VOLUME.test(t.slice(s.length).trim())
}

/** What the Identify dialog starts with: a real title as it is, a generic volume label as "Series N". */
export function identifyPrefill(title: string, seriesTitle?: string, number?: number | null) {
  const s = seriesTitle?.trim()
  if (!s || !isGenericVolumeTitle(title, s)) return title
  if (number != null) return `${s} ${number}`
  const m = /(\d{1,4}(?:[.,]\d)?)\D*$/.exec(title)
  return m ? `${s} ${m[1].replace(',', '.')}` : s
}

/** GET .../metadata/proposal: what a provider's record would write into each field of the entry. */
export type Proposal = {
  provider: string
  provider_name: string
  external_id: string
  /** Same keys and shapes as `values` of the entry view; only fields the provider has a value for. */
  values: Record<string, unknown>
  summary_kind: 'plot' | 'blurb' | ''
  cover_url: string
}

export function proposalQuery(type: TargetType, id: number, provider: string, externalId: string) {
  return {
    queryKey: ['metadata', 'proposal', type, id, provider, externalId],
    queryFn: () => api<Proposal>('GET', `${base(type, id)}/metadata/proposal?provider=${encodeURIComponent(provider)}&id=${encodeURIComponent(externalId)}`),
    staleTime: 10 * 60_000,
    retry: false,
  }
}

/** POST .../metadata/apply: the fields to take (with the list mode), the fields to keep as they are. */
export type ApplyBody = {
  provider: string
  external_id: string
  take: { field: string; mode?: 'replace' | 'add' }[]
  keep?: string[]
  match: boolean
}

export const applyProposal = (type: TargetType, id: number, body: ApplyBody) => api<MetadataEntry>('POST', `${base(type, id)}/metadata/apply`, body)

export type FieldSource = { provider: string; provider_name: string; external_id: string; title: string; score: number; language?: string }
export type FieldGroup = { value: unknown; summary_kind?: 'plot' | 'blurb' | ''; sources: FieldSource[]; providers: number; best_score: number; same_as_current: boolean }
export type FieldSearchResult = {
  field: string
  current?: { value?: unknown; origin?: string }
  groups: FieldGroup[]
  asked: number
  failed?: { provider: string; provider_name: string; error: string; code?: string; retry_after?: number }[]
}

/** Fields the field search (the magnifier of the edit form) can ask for. */
export const SEARCHABLE: Record<TargetType, string[]> = {
  series: ['summary', 'original_title', 'alt_titles', 'publisher', 'year', 'status', 'total_volumes', 'genres', 'tags', 'authors', 'age_rating', 'language'],
  book: ['summary', 'publisher', 'release_date', 'year', 'isbn', 'authors', 'age_rating', 'language'],
}
