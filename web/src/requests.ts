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
}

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

/** "7020, 7030" to [7020, 7030]; anything that is not a number is dropped. */
export function parseCategories(s: string): number[] {
  return s
    .split(/[\s,;]+/)
    .map((p) => p.trim())
    .filter((p) => /^\d+$/.test(p))
    .map(Number)
}

export const formatCategories = (c: number[]) => c.join(', ')

// ---------- The requests page (all users) ----------

export type RequestKind = 'book' | 'manga' | 'comic'

export type RequestStatus = 'pending' | 'approved' | 'searching' | 'downloading' | 'importing' | 'available' | 'failed' | 'denied' | 'cancelled'

/** Which list of the page: active requests, those waiting for approval, finished ones. */
export type RequestFilter = 'open' | 'pending' | 'done'

/** An entry of GET /requests. `requested_by` is only sent to librarians and admins. */
export type RequestItem = {
  id: number
  media_type: RequestKind
  title: string
  author: string
  volume: number | null
  year: number
  isbn: string
  provider: string
  provider_id: string
  cover: string
  cover_url: string
  description: string
  language: string
  series_id: number | null
  status: RequestStatus
  status_detail: string
  requested_by: string
  mine: boolean
  can_approve: boolean
  can_deny: boolean
  can_cancel: boolean
  decided_at: string | null
  created_at: string
  updated_at: string
}

export type RequestList = { items: RequestItem[]; counts: Record<RequestFilter, number> }

/** A title found at the metadata providers (GET /requests/search). */
export type Hit = {
  key: string
  media_type: RequestKind
  provider: string
  provider_id: string
  title: string
  author: string
  year: number
  volume: number | null
  isbn: string
  summary: string
  cover: string
  cover_url: string
  sources: { id: string; name: string }[]
  in_library: boolean
  requested: boolean
}

export type SearchResult = { items: Hit[]; providers: number; failed: string[] }

export const requestsKey = ['requests', 'list'] as const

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
