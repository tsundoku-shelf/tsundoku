// Reading positions that could not be sent (offline, server unreachable). Only the latest position
// of each book is kept. They are sent when the app starts, when the connection returns and when the
// app comes back to the foreground, with the time they were read at (`updated_at`), so that the
// server keeps whichever reading is newer.
import { idb, type QueuedProgress } from './idb'

const listeners = new Set<() => void>()
/** Called after the queue changed. */
export function onQueueChange(fn: () => void) {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}
const changed = () => listeners.forEach((fn) => fn())

export async function queueProgress(p: QueuedProgress): Promise<void> {
  try {
    await idb.put('queue', p)
    changed()
  } catch {
    // IndexedDB unavailable (private mode): the position is lost like before
  }
}

export async function queuedProgress(): Promise<QueuedProgress[]> {
  try {
    return await idb.all<QueuedProgress>('queue')
  } catch {
    return []
  }
}

export async function clearQueue(): Promise<void> {
  try {
    await idb.clear('queue')
  } catch {
    // nothing queued
  }
  changed()
}

let flushing: Promise<boolean> | null = null

/**
 * Sends the queued positions. Resolves to true when at least one reached the server. Stops at the
 * first network error or a lost session and keeps the rest for the next try.
 */
export function flushProgress(): Promise<boolean> {
  flushing ??= doFlush().finally(() => {
    flushing = null
  })
  return flushing
}

async function doFlush(): Promise<boolean> {
  let sent = false
  for (const p of await queuedProgress()) {
    let res: Response
    try {
      res = await fetch(`/api/v1/books/${p.bookId}/progress`, {
        method: 'PUT',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ locator: p.locator, percent: p.percent, updated_at: p.updatedAt }),
      })
    } catch {
      break
    }
    if (res.status === 401 || res.status >= 500 || res.status === 429) break
    // Saved, or refused for good (the book is gone or no longer shared): either way it is done.
    // A newer position queued meanwhile stays.
    const now = await idb.get<QueuedProgress>('queue', p.bookId)
    if (now && now.updatedAt === p.updatedAt) await idb.del('queue', p.bookId)
    if (res.ok) sent = true
  }
  changed()
  return sent
}
