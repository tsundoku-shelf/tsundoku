// What the page and the service worker agree on: the name of the offline cache, the URLs stored for a
// downloaded book, and which request URLs the service worker answers from that cache. No DOM or
// worker globals in here, so both tsconfigs can compile it.

/** Cache Storage cache that holds the downloaded books. Bumping the number drops old downloads. */
export const OFFLINE_CACHE = 'tsundoku-offline-v1'

const BASE = '/api/v1'

export const bookUrl = (id: number) => `${BASE}/books/${id}`
export const settingsUrl = (id: number) => `${BASE}/reader/settings?book=${id}`
export const progressUrl = (id: number) => `${BASE}/books/${id}/progress`
export const marksUrl = (id: number) => `${BASE}/books/${id}/marks`
export const fileUrl = (id: number) => `${BASE}/books/${id}/file`
export const narrationIndexUrl = (id: number) => `${BASE}/books/${id}/narration/index`
export const narrationAudioUrl = (id: number) => `${BASE}/books/${id}/narration/audio`
export const pagesUrl = (id: number) => `${BASE}/books/${id}/pages`
export const pageUrl = (id: number, n: number) => `${BASE}/books/${id}/pages/${n}`
export const thumbUrl = (id: number, n: number) => `${BASE}/books/${id}/pages/${n}/thumb`

/** Identifies the file behind a downloaded copy. The page count is not part of it: it can change without the file. */
export const marker = (b: { size_bytes?: number }) => `${b.size_bytes ?? 0}`

/** Whether the file on the server is another one than the downloaded one. Older markers are "size:pages". */
export const isOutdated = (stored: string, b: { size_bytes?: number }) => b.size_bytes !== undefined && stored.split(':')[0] !== marker(b)

/**
 * How the service worker treats a URL: `binary` (file, cover, page images) is served cache-first,
 * `json` (book, settings, progress, marks, page list) network-first with the stored copy as fallback.
 * Anything else is not part of a download. The saved narration neither: the reader reads it from the
 * cache itself.
 */
export function offlineKind(url: { pathname: string; search: string }): 'binary' | 'json' | null {
  const { pathname, search } = url
  if (/^\/api\/v1\/books\/\d+\/(file|cover|pages\/\d+(\/thumb)?)$/.test(pathname)) return 'binary'
  if (/^\/api\/v1\/books\/\d+(\/(progress|pages|marks))?$/.test(pathname)) return 'json'
  if (pathname === '/api/v1/reader/settings' && /^\?book=\d+$/.test(search)) return 'json'
  return null
}

/** True for a cached request that belongs to the book `id`. */
export function belongsToBook(url: { pathname: string; search: string }, id: number): boolean {
  if (url.pathname === `${BASE}/reader/settings`) return url.search === `?book=${id}`
  return url.pathname === `${BASE}/books/${id}` || url.pathname.startsWith(`${BASE}/books/${id}/`)
}
