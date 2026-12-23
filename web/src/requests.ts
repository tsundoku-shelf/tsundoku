// Types and helpers of the settings behind requests: Prowlarr and the download clients (admin API).

export type ClientKind = 'qbittorrent' | 'transmission' | 'deluge' | 'sabnzbd' | 'nzbget'

export const CLIENT_KINDS: ClientKind[] = ['qbittorrent', 'transmission', 'deluge', 'sabnzbd', 'nzbget']

export type Protocol = 'torrent' | 'usenet'

export type Categories = { book: number[]; manga: number[]; comic: number[] }

/** GET /requests/prowlarr. The API key is never sent, only whether one is stored. */
export type ProwlarrSettings = {
  configured: boolean
  name: string
  base_url: string
  has_api_key: boolean
  enabled: boolean
  categories: Categories
}

/** An entry of GET /requests/download-clients. Passwords and API keys are never sent. */
export type DownloadClient = {
  id: number
  name: string
  kind: ClientKind
  protocol: Protocol
  base_url: string
  username: string
  has_password: boolean
  has_api_key: boolean
  category: string
  enabled: boolean
  priority: number
  remote_path: string
  local_path: string
  /** Take the download out of the client once it is in the library. */
  remove_after_import: boolean
}

/** One media type of GET /requests/import-targets: the managed libraries that can receive imports. */
export type ImportTarget = {
  /** What an admin chose; null: automatic (the only managed library of the type). */
  selected: number | null
  /** Where imports go now; null: nowhere. */
  effective: number | null
  libraries: { id: number; name: string }[]
}

export type ImportTargets = Record<'book' | 'manga' | 'comic', ImportTarget>

export const importTargetsKey = ['requests', 'import-targets'] as const

/** Answer of the test endpoints; a failed test is still HTTP 200. */
export type TestResult = { ok: boolean; version?: string; code?: string; error?: string }

export const prowlarrKey = ['requests', 'prowlarr'] as const
export const clientsKey = ['requests', 'download-clients'] as const

export const protocolOf = (kind: ClientKind): Protocol => (kind === 'sabnzbd' || kind === 'nzbget' ? 'usenet' : 'torrent')

/** What a client of this kind asks for. */
export const fieldsOf = (kind: ClientKind) => ({
  username: kind === 'qbittorrent' || kind === 'transmission' || kind === 'nzbget',
  password: kind !== 'sabnzbd',
  apiKey: kind === 'sabnzbd',
})

export const DEFAULT_URL: Record<ClientKind, string> = {
  qbittorrent: 'http://localhost:8080',
  transmission: 'http://localhost:9091',
  deluge: 'http://localhost:8112',
  sabnzbd: 'http://localhost:8080',
  nzbget: 'http://localhost:6789',
}

/** A Newznab category with its children (POST /requests/prowlarr/categories). */
export type CategoryNode = { id: number; name: string; children: CategoryNode[] }

/** Prowlarr's category tree, or the standard Newznab list (`source` "default") if Prowlarr could not be asked. */
export type CategoryTree = { source: 'prowlarr' | 'default'; items: CategoryNode[]; error?: string }

export const categoriesKey = ['requests', 'prowlarr', 'categories'] as const

export type PreferredProtocol = 'usenet' | 'torrent' | 'none'
export type RequestSettings = { preferred_protocol: PreferredProtocol }
export const requestSettingsKey = ['requests', 'settings'] as const

// ---------- The requests page (all users) ----------

export type RequestKind = 'book' | 'manga' | 'comic'

export type RequestStatus = 'pending' | 'approved' | 'searching' | 'downloading' | 'importing' | 'available' | 'failed' | 'denied' | 'cancelled'

/** Which list of the page: active requests, those waiting for approval, finished ones, failed ones. */
export type RequestFilter = 'open' | 'pending' | 'done' | 'failed'

/** An entry of GET /requests. `requested_by` is only sent to librarians and admins. */
export type RequestItem = {
  id: number
  media_type: RequestKind
  title: string
  author: string
  /** Series name of a volume request; empty if the title is all there is. */
  series?: string
  volume: number | null
  year: number
  isbn: string
  provider: string
  provider_id: string
  cover: string
  cover_url: string
  /** Proves cover_url came from the server; sent back with it. */
  cover_sig: string
  description: string
  language: string
  series_id: number | null
  /** The volume an import created. */
  book_id: number | null
  status: RequestStatus
  status_detail: string
  /** While downloading or importing. Librarians and admins also get the client, the speed and the release. */
  download: Download | null
  /** When the worker looks for a release again, while searching. */
  next_search_at: string | null
  last_search_at: string | null
  search_attempts: number
  requested_by: string
  mine: boolean
  can_approve: boolean
  can_deny: boolean
  can_cancel: boolean
  can_pick: boolean
  can_control: boolean
  can_remove: boolean
  /** Import the finished download again (after a failed import). */
  can_retry_import: boolean
  decided_at: string | null
  created_at: string
  updated_at: string
}

export type DownloadState = 'queued' | 'downloading' | 'seeding' | 'paused' | 'checking' | 'processing' | 'completed' | 'error' | ''

export type Download = {
  state: DownloadState
  /** 0 to 1 */
  progress: number
  /** Seconds left; -1 if unknown. */
  eta: number
  speed?: number
  client?: string
  client_kind?: ClientKind
  release?: string
  indexer?: string
  protocol?: Protocol
  size?: number
}

/** A release found by the indexers (GET /requests/{id}/releases), with how well it fits. */
export type Release = {
  guid: string
  title: string
  indexer: string
  protocol: Protocol
  size: number
  seeders: number | null
  leechers: number | null
  publish_date: string | null
  age_days: number | null
  info_url?: string
  format: string
  /** "de", "en" ... "multi", or "" if the name tells none */
  language: string
  score: number
  breakdown: { name: string; points: number }[]
  /** Why it is out of the question; empty if it is not. */
  rejected?: string
  /** Why the worker would not grab it by itself; it can still be picked by hand. */
  not_auto?: string
  recommended: boolean
}

export type ReleaseList = { items: Release[]; query: string; wanted_language: string }

/** GET /requests/downloads/status */
export type ClientStatus = {
  id: number
  name: string
  kind: ClientKind
  protocol: Protocol
  enabled: boolean
  reachable: boolean
  error?: string
  active: number
  /** bytes per second */
  speed: number
}

export type DownloadsStatus = { clients: ClientStatus[]; active: number; speed: number }

export const downloadsStatusKey = ['requests', 'downloads', 'status'] as const

/** The statuses in which the page keeps asking the server for news. */
export const isMoving = (s: RequestStatus) => s === 'approved' || s === 'searching' || s === 'downloading' || s === 'importing'

/** How often the list of requests is asked for again: quicker while something is on the move. TanStack Query does not poll in a hidden tab. */
export const requestsRefetchInterval = (data: { items: { status: RequestStatus }[] } | undefined) => (data?.items.some((i) => isMoving(i.status)) ? 5_000 : 15_000)

/** Bytes per second as "4.1 MB/s". */
export function formatSpeed(bytes: number, lang: string): string {
  return `${formatSize(bytes, lang)}/s`
}

/** Bytes as "1.2 MB". */
export function formatSize(bytes: number, lang: string): string {
  const units: [string, number][] = [
    ['gigabyte', 1024 ** 3],
    ['megabyte', 1024 ** 2],
    ['kilobyte', 1024],
  ]
  const [unit, size] = units.find(([, s]) => bytes >= s) ?? ['byte', 1]
  return new Intl.NumberFormat(lang, { style: 'unit', unit, unitDisplay: 'short', maximumFractionDigits: bytes >= 1024 ** 2 ? 1 : 0 }).format(bytes / size)
}

/** Seconds as "1 min", "2 hr" in the UI language (rounded to the biggest unit). */
export function formatDuration(secs: number, lang: string): string {
  const [unit, size]: [string, number] = secs >= 86400 ? ['day', 86400] : secs >= 3600 ? ['hour', 3600] : secs >= 60 ? ['minute', 60] : ['second', 1]
  return new Intl.NumberFormat(lang, { style: 'unit', unit, unitDisplay: 'short', maximumFractionDigits: 0 }).format(Math.max(1, Math.round(secs / size)))
}

export type RequestList = { items: RequestItem[]; counts: Record<RequestFilter, number> }

/** One provider's entry of a hit that was merged from several. */
export type HitEdition = { provider: string; provider_name: string; provider_id: string; title: string; year: number; isbn: string; cover: string }

/** A title found at the metadata providers (GET /requests/search). */
export type Hit = {
  key: string
  media_type: RequestKind
  provider: string
  provider_id: string
  title: string
  author: string
  authors: string[]
  year: number
  volume: number | null
  series: string
  isbn: string
  summary: string
  cover: string
  cover_url: string
  /** Proves cover_url came from the server; sent back with it. */
  cover_sig: string
  editions: HitEdition[]
  sources: { id: string; name: string }[]
  in_library: boolean
  requested: boolean
  /** Manga and comic hits are always series. */
  kind: 'series' | 'book'
  /** Number of volumes the provider states; 0: unknown. */
  volumes: number
  status: '' | 'ongoing' | 'ended' | 'hiatus' | 'cancelled'
  /** Omnibus, box set and the like. */
  collection: boolean
  /** Series hits: the matching series in a library the user may see. */
  series_id: number | null
  /** Series hits: one per provider, best first; else empty. */
  refs: { provider: string; id: string }[]
}

export type SearchResult = { items: Hit[]; providers: number; failed: string[] }

export const requestsKey = ['requests', 'list'] as const

/** GET /requests/series: what the providers know about a series found by the search. */
export type SeriesPreview = {
  media_type: RequestKind
  title: string
  authors: string[]
  author: string
  year: number
  summary: string
  cover: string
  status: Hit['status']
  total: number | null
  sources: { id: string; name: string }[]
  failed: string[]
  /** Ascending; without box sets and collections. */
  volumes: SeriesVolume[]
  /** Already in a visible library. */
  series_id: number | null
  /** Managed libraries of the type the user may see. */
  libraries: { id: number; name: string }[]
  library_id: number | null
  language: string
  request_status: 'approved' | 'pending'
  can_watch: boolean
}

export type SeriesVolume = { number: number; title: string; author: string; date: string; released: boolean; extra: boolean }

/** POST /requests/series */
export type CreateSeriesResult = { series_id: number; library_id: number; created: boolean; requested: number; existing: number; skipped: number[] }

/** The body of POST /requests for a title that was found. */
export const requestBody = (h: Hit) => ({
  media_type: h.media_type,
  title: h.title,
  author: h.author,
  volume: h.volume,
  year: h.year || 0,
  isbn: h.isbn,
  provider: h.provider,
  provider_id: h.provider_id,
  cover_url: h.cover_url,
  cover_sig: h.cover_sig,
  description: h.summary,
})

/** The body of POST /requests to ask again for what an earlier request named. */
export const repeatBody = (r: RequestItem) => ({
  media_type: r.media_type,
  title: r.title,
  author: r.author,
  volume: r.volume,
  year: r.year,
  isbn: r.isbn,
  provider: r.provider,
  provider_id: r.provider_id,
  cover_url: r.cover_url,
  cover_sig: r.cover_sig,
  description: r.description,
  language: r.language,
  series_id: r.series_id,
})

/** "3 hours ago" in the UI language. */
export function relativeTime(iso: string, lang: string, now = Date.now()): string {
  const secs = Math.round((new Date(iso).getTime() - now) / 1000)
  const rtf = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' })
  const steps: [Intl.RelativeTimeFormatUnit, number][] = [
    ['year', 31536000],
    ['month', 2592000],
    ['week', 604800],
    ['day', 86400],
    ['hour', 3600],
    ['minute', 60],
  ]
  for (const [unit, size] of steps) {
    if (Math.abs(secs) >= size) return rtf.format(Math.round(secs / size), unit)
  }
  return rtf.format(0, 'second')
}

// ---------- Missing volumes and watched series (stage 5) ----------

/** GET /series/{id}/volumes-status */
export type VolumesStatus = {
  series_id: number
  /** Volumes of the series according to the metadata; null if unknown. */
  total: number | null
  checked_at: string | null
  owned: number[]
  /** Released volumes that are neither on the shelf nor requested. */
  missing: number[]
  /** Titles of the known volumes by number ("3", "10.5"); volumes without a known title are left out. */
  titles?: Record<string, string>
  /** Provider that gave the title and date of a volume in the language of the series, by number. */
  title_sources?: Record<string, string>
  requested: { number: number; request_id: number; status: RequestStatus; progress: number | null; mine: boolean }[]
  announced: { number: number; date: string; title?: string }[]
  /** Fractions (0.5, 1.5) and, for finished series, numbers beyond the total: not gaps, requested one by one. */
  extras: { number: number; date: string; title?: string }[]
  /** Staff marked the series as complete: no gaps, announced or extra volumes are reported. */
  marked_complete: boolean
  watched: boolean
  /** Only for librarians and admins. */
  watched_by?: string
  can_watch: boolean
  /** The metadata says the series is over. */
  finished: boolean
  /** Nothing missing and nothing announced (needs volume information). */
  complete: boolean
  /** The state a request of this user starts in. */
  request_status: RequestStatus
}

export const volumesKey = (seriesId: number) => ['series', seriesId, 'volumes'] as const

/** An entry of GET /requests/watched (librarians and admins). */
export type WatchedSeries = {
  series_id: number
  library_id: number
  title: string
  author: string
  media_type: RequestKind
  cover_url: string
  watched_by: string
  next: { number: number; date: string } | null
  missing: number
  checked_at: string | null
}

export const watchedKey = ['requests', 'watched'] as const

/** The statuses of a requested volume that change by themselves, so the page keeps asking. */
export const isActiveVolume = (s: RequestStatus) => s === 'approved' || s === 'searching' || s === 'downloading' || s === 'importing'

/**
 * A release date as the UI shows it: "6 Jan." (the year too when it is not this one), "Mar 2027" for a month, "2027"
 * for a year. Empty if there is none.
 */
export function formatRelease(date: string, lang: string, now = new Date()): string {
  const m = /^(\d{4})(?:-(\d{2})(?:-(\d{2}))?)?$/.exec(date)
  if (!m) return ''
  const year = Number(m[1])
  if (!m[2]) return String(year)
  const month = Number(m[2]) - 1
  if (!m[3]) return new Intl.DateTimeFormat(lang, { month: 'short', year: 'numeric', timeZone: 'UTC' }).format(new Date(Date.UTC(year, month, 1)))
  const d = new Date(Date.UTC(year, month, Number(m[3])))
  return new Intl.DateTimeFormat(lang, year === now.getFullYear() ? { day: 'numeric', month: 'short', timeZone: 'UTC' } : { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' }).format(d)
}

// ---------- All missing volumes at once ----------

/** A series of GET /missing-volumes: it has at least one missing or requested (not yet arrived) volume. */
export type MissingSeries = {
  series_id: number
  library_id: number
  title: string
  author: string
  author_id: number | null
  media_type: RequestKind
  cover_url: string
  /** Volumes of the series according to the metadata; null if unknown. */
  total: number | null
  have: number
  finished: boolean
  missing: number[]
  titles: Record<string, string>
  requested: VolumesStatus['requested']
  next: { number: number; date: string; title?: string } | null
}

export type MissingVolumes = {
  /** Sorted by title. */
  items: MissingSeries[]
  missing_total: number
  /** Series whose number of volumes is unknown, so gaps cannot be shown. */
  unknown: number
}

export const missingVolumesKey = ['missing-volumes'] as const
