// Saving bookmarks and notes. A change is sent at once; what cannot be sent (offline, server
// unreachable or busy) is queued, the latest change per mark, and sent on the same occasions as the
// reading positions (offline/sync.ts). All requests for one mark go out one after the other.
import { storeCachedMarks, updateCachedMarks } from './cache'
import { idb, type QueuedMark } from './idb'

/** saved on the server, queued for later, refused by the server for good, or neither sent nor stored. */
export type WriteResult = 'saved' | 'queued' | 'refused' | 'lost'

/** Counts up when the queue is cleared (sign-out): older changes must not be queued again. */
let epoch = 0

let lastTime = 0
/** The current time as ISO string, never the same twice, so that changes have an order. */
export function opTime(): string {
  lastTime = Math.max(Date.now(), lastTime + 1)
  return new Date(lastTime).toISOString()
}

/** Stores a change unless a newer one of the mark is already queued. */
async function queueMark(op: QueuedMark, since: number): Promise<boolean> {
  if (since !== epoch) return true
  try {
    await idb.update<QueuedMark>('marks', op.id, (old) => (old && old.at > op.at ? old : op))
    return true
  } catch {
    return false // IndexedDB unavailable (private mode)
  }
}

/** Removes the queued change of a mark unless it is newer than `op`. */
async function unqueue(op: QueuedMark): Promise<void> {
  try {
    await idb.update<QueuedMark>('marks', op.id, (old) => (old && old.at > op.at ? old : undefined))
  } catch {
    // nothing queued
  }
}

export async function queuedMarks(bookId?: number): Promise<QueuedMark[]> {
  try {
    const all = await idb.all<QueuedMark>('marks')
    return all.filter((o) => bookId === undefined || o.bookId === bookId).sort((a, b) => a.at.localeCompare(b.at))
  } catch {
    return []
  }
}

export async function clearMarksQueue(): Promise<void> {
  epoch++
  try {
    await idb.clear('marks')
  } catch {
    // nothing queued
  }
}

const chains = new Map<string, Promise<unknown>>()

/** Runs `fn` after everything else for this mark; at once when there is nothing. */
function serial<T>(id: string, fn: () => Promise<T>): Promise<T> {
  const prev = chains.get(id)
  const next = prev ? prev.then(fn, fn) : fn()
  chains.set(id, next)
  const done = () => {
    if (chains.get(id) === next) chains.delete(id)
  }
  next.then(done, done)
  return next
}

// Browsers allow 64 KB of request bodies with keepalive at a time.
const KEEPALIVE_LIMIT = 60_000
let keepaliveBytes = 0

async function send(op: QueuedMark, updatedAt?: string): Promise<Response> {
  const m = op.op === 'put' ? op.mark : undefined
  const body = m && JSON.stringify({ kind: m.kind, locator: m.locator, percent: m.percent, label: m.label, quote: m.quote, text: m.text, updated_at: updatedAt })
  const size = body ? new TextEncoder().encode(body).length : 0
  // keepalive: a save that is running when the page is closed still arrives.
  const keepalive = keepaliveBytes + size < KEEPALIVE_LIMIT
  if (keepalive) keepaliveBytes += size
  try {
    return await fetch(`/api/v1/books/${op.bookId}/marks/${op.id}`, {
      method: op.op === 'put' ? 'PUT' : 'DELETE',
      credentials: 'same-origin',
      keepalive,
      headers: body ? { 'Content-Type': 'application/json' } : undefined,
      body,
    })
  } finally {
    if (keepalive) keepaliveBytes -= size
  }
}

/** Worth another try later: a lost session, too many requests or a server problem. */
const retryLater = (status: number) => status === 401 || status === 429 || status >= 500

/** Sends one change made now, or queues it. */
export function writeMark(op: QueuedMark): Promise<WriteResult> {
  const since = epoch
  // While an earlier request of this mark runs, keep the change on disk: the page may be closed.
  const stored = chains.has(op.id) ? queueMark(op, since) : null
  return serial(op.id, async () => {
    await stored
    const later = async (): Promise<WriteResult> => ((await queueMark(op, since)) ? 'queued' : 'lost')
    if (!navigator.onLine) return later()
    let res: Response
    try {
      res = await send(op)
    } catch {
      return later()
    }
    if (retryLater(res.status)) return later()
    await unqueue(op)
    if (!res.ok) return 'refused'
    await updateCachedMarks(op)
    return 'saved'
  })
}

let flushing: Promise<boolean> | null = null

/**
 * Sends the queued changes. Resolves to true when at least one reached the server. Stops at the
 * first network error, a lost session or a server problem and keeps the rest for the next try.
 */
export function flushMarks(): Promise<boolean> {
  flushing ??= doFlush().finally(() => {
    flushing = null
  })
  return flushing
}

async function doFlush(): Promise<boolean> {
  const sent = new Set<number>()
  for (const queued of await queuedMarks()) {
    const go = await serial(queued.id, async () => {
      // It may have been sent or replaced while waiting.
      const op = await idb.get<QueuedMark>('marks', queued.id).catch(() => undefined)
      if (!op) return true
      let res: Response
      try {
        res = await send(op, op.at)
      } catch {
        return false
      }
      if (retryLater(res.status)) return false
      // Saved, or refused for good: either way it is done. A newer change queued meanwhile stays.
      await unqueue(op)
      if (res.ok) {
        sent.add(op.bookId)
        await updateCachedMarks(op)
      }
      return true
    })
    if (!go) break
  }
  for (const bookId of sent) await refreshStored(bookId)
  return sent.size > 0
}

/** Brings the stored list of a downloaded book up to date with the server. */
async function refreshStored(bookId: number): Promise<void> {
  try {
    const res = await fetch(`/api/v1/books/${bookId}/marks`, { credentials: 'same-origin' })
    if (res.ok) await storeCachedMarks(bookId, ((await res.json()) as { marks: unknown[] }).marks)
  } catch {
    // the copy already has the sent changes
  }
}
