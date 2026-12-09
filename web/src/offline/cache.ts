// Helpers around the offline cache (Cache Storage).
import { belongsToBook, OFFLINE_CACHE, progressUrl } from './shared'

export const openOfflineCache = () => caches.open(OFFLINE_CACHE)

/** Removes everything stored for one book. */
export async function deleteBookEntries(bookId: number): Promise<void> {
  const cache = await openOfflineCache()
  const keys = await cache.keys()
  await Promise.all(keys.filter((r) => belongsToBook(new URL(r.url), bookId)).map((r) => cache.delete(r)))
}

/** Reading position stored with a book, as the server's GET /books/{id}/progress would give it. */
export type StoredPosition = { locator: string; percent: number; completed: boolean; updated_at: string }

export async function readCachedProgress(bookId: number): Promise<StoredPosition | null> {
  const cache = await openOfflineCache()
  const hit = await cache.match(progressUrl(bookId), { ignoreVary: true })
  if (!hit) return null
  try {
    return (await hit.json()) as StoredPosition | null
  } catch {
    return null
  }
}

const sqlTime = (iso: string) => new Date(iso).toISOString().slice(0, 19).replace('T', ' ')

/** Keeps the stored position of a downloaded book current, so that reopening it offline resumes there. */
export async function updateCachedProgress(bookId: number, locator: string, percent: number, updatedAt: string): Promise<void> {
  try {
    const cache = await openOfflineCache()
    if (!(await cache.match(progressUrl(bookId), { ignoreVary: true }))) return // not downloaded
    const body: StoredPosition = { locator, percent, completed: percent >= 0.999, updated_at: sqlTime(updatedAt) }
    await cache.put(progressUrl(bookId), new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } }))
  } catch {
    // no cache support or storage full: the position still goes to the server
  }
}
