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
