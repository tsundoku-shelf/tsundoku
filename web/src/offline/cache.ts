// Helpers around the offline cache (Cache Storage).
import type { QueuedMark } from './idb'
import { belongsToBook, marksUrl, OFFLINE_CACHE, progressUrl } from './shared'

export const openOfflineCache = () => caches.open(OFFLINE_CACHE)

/** Removes the saved narration of a book. */
export async function deleteNarrationEntries(bookId: number): Promise<void> {
  const cache = await openOfflineCache()
  const keys = await cache.keys()
  await Promise.all(keys.filter((r) => new URL(r.url).pathname.startsWith(`/api/v1/books/${bookId}/narration/`)).map((r) => cache.delete(r)))
}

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

/** An ISO time in the format of the server's JSON: UTC, "YYYY-MM-DD HH:MM:SS". */
export const sqlTime = (iso: string) => new Date(iso).toISOString().slice(0, 19).replace('T', ' ')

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

/** Takes over the server's answer for a downloaded book; true when the stored position changed. */
export async function storeCachedProgress(bookId: number, position: StoredPosition | null): Promise<boolean> {
  try {
    const cache = await openOfflineCache()
    const hit = await cache.match(progressUrl(bookId), { ignoreVary: true })
    const body = JSON.stringify(position)
    if (!hit || (await hit.text()) === body) return false
    await cache.put(progressUrl(bookId), new Response(body, { headers: { 'Content-Type': 'application/json' } }))
    return true
  } catch {
    return false
  }
}

// One after the other: two changes must not read the same stored list.
let marksWrite: Promise<void> = Promise.resolve()
function changeMarks(bookId: number, change: (old: { id: string }[] | null) => unknown[] | null): Promise<void> {
  marksWrite = marksWrite.then(async () => {
    try {
      const cache = await openOfflineCache()
      // The stored progress marks a downloaded book; books downloaded before marks existed get their list here.
      if (!(await cache.match(progressUrl(bookId), { ignoreVary: true }))) return
      const hit = await cache.match(marksUrl(bookId), { ignoreVary: true })
      const marks = change(hit ? ((await hit.json()) as { marks: { id: string }[] }).marks : null)
      if (marks) await cache.put(marksUrl(bookId), new Response(JSON.stringify({ marks }), { headers: { 'Content-Type': 'application/json' } }))
    } catch {
      // no cache support or storage full
    }
  })
  return marksWrite
}

/** Stores the list of bookmarks and notes with a downloaded book. */
export const storeCachedMarks = (bookId: number, marks: unknown[]) => changeMarks(bookId, () => marks)

/** Applies a change that reached the server to the stored list, if there is one. */
export const updateCachedMarks = (op: QueuedMark) =>
  changeMarks(op.bookId, (old) => {
    if (!old) return null
    const rest = old.filter((m) => m.id !== op.id)
    return op.op === 'put' && op.mark ? [...rest, op.mark] : rest
  })
