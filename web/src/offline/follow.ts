// "Follow" a series on this device: volumes added to it later are downloaded by themselves, while the app
// is open and online. A volume that was dealt with once (there when following began, downloaded,
// cancelled, read) is in Follow.known and stays out for good.
import { useSyncExternalStore } from 'react'
import type { Book, Series } from '../api/books'
import { engineFor } from '../reader/settings'
import { addKnown, withoutProblems } from './followRecords'
import type { Follow } from './idb'
import { changeFollow, enqueueDownloads, offlineBooks, offlineFollows, offlineJobs, offlineWipes, refreshOffline, stopAutoDownloads, storageEstimate, type Job } from './store'

const KEY = 'tsundoku.offline.followMobile'
const RETRY_AFTER = 24 * 60 * 60_000
const TRIES = 3
/** Share of the free space that automatic downloads may take, and what a book needs compared to its file. */
const BUDGET = 0.9
const NEED = 1.2

// ---- The connection ----

type Connection = { type?: string; saveData?: boolean; addEventListener?: (type: 'change', fn: () => void) => void; removeEventListener?: (type: 'change', fn: () => void) => void }
const connection = (): Connection | undefined => (globalThis.navigator as (Navigator & { connection?: Connection }) | undefined)?.connection

/** "Also over mobile data", a setting of the device. */
export function followMobile(): boolean {
  try {
    return localStorage.getItem(KEY) === '1'
  } catch {
    return false
  }
}

/** Whether automatic downloads have to wait for another connection. */
export function mobileBlocked(): boolean {
  return !followMobile() && (connectionType() === 'cellular' || (connectionType() === undefined && connection()?.saveData === true))
}

/** Undefined if the browser does not tell. */
const connectionType = () => {
  const type = connection()?.type
  return type === 'unknown' ? undefined : type
}
/** Data saving only counts where the type is missing: on Wi-Fi it must not hold anything back. */
const connectionKnown = () => connectionType() !== undefined || connection()?.saveData === true

// ---- Following ----

/** What following needs of the app; handed in so that the decisions can be tested. */
export type FollowDeps = {
  fetch: (url: string, init: RequestInit) => Promise<Response>
  now: () => number
  follows: () => Follow[] | null
  /** Creates, changes or deletes one record. */
  change: (seriesId: number, fn: (old: Follow | undefined) => Follow | undefined) => Promise<void>
  /** Reads the follows and the saved books again. */
  refresh: () => Promise<void>
  saved: () => number[]
  /** A download of the book is queued or running. */
  busy: (bookId: number) => boolean
  enqueue: (books: Book[], userId: number) => void
  stopAuto: (match: (job: Job) => boolean) => Promise<void>
  estimate: () => Promise<{ usage: number; quota: number } | null>
  blocked: () => boolean
  /** Changes when the offline data is wiped (sign-out). */
  epoch: () => number
}

export function createFollow(deps: FollowDeps) {
  const find = (seriesId: number, userId: number) => deps.follows()?.find((f) => f.seriesId === seriesId && f.userId === userId)

  /** Follows the series: of the volumes it has now only `wantedIds` are still to be downloaded. */
  function follow(series: { id: number; title: string }, userId: number, allBookIds: number[], wantedIds: number[]): Promise<void> {
    const wanted = new Set(wantedIds)
    return deps.change(series.id, (old) => {
      const prev = old?.userId === userId ? old : undefined
      return {
        seriesId: series.id,
        userId,
        title: series.title,
        known: [...new Set([...(prev?.known ?? []), ...allBookIds])].filter((id) => !wanted.has(id)),
        problems: withoutProblems(prev?.problems ?? {}, wantedIds),
        hold: wanted.size > 0 ? undefined : prev?.hold,
        checkedAt: prev?.checkedAt,
      }
    })
  }

  /** The records removed by unfollow, with the epoch of the removal. */
  const removed = new WeakMap<Follow, number>()

  /** Saved books stay, and downloads started by hand go on. */
  async function unfollow(seriesId: number) {
    const record = deps.follows()?.find((f) => f.seriesId === seriesId)
    if (record) removed.set(record, deps.epoch())
    const gone = deps.change(seriesId, () => undefined)
    await Promise.all([gone, deps.stopAuto((j) => j.seriesId === seriesId)])
  }

  /** Takes an unfollow back with the same record; not after a sign-out, and not for another user. */
  async function restoreFollow(record: Follow) {
    if (removed.get(record) !== deps.epoch() || (user !== null && record.userId !== user)) return
    await deps.change(record.seriesId, (old) => old ?? record)
  }

  type Problem = Follow['problems'][number]
  const waited = (p: Problem) => deps.now() - Date.parse(p.at) >= RETRY_AFTER

  /** A full disk not long ago, anywhere but at this book: nothing else is started. */
  const full = (userId: number, bookId: number) =>
    !!deps.follows()?.some((f) => f.userId === userId && Object.entries(f.problems).some(([id, p]) => Number(id) !== bookId && p.quota && p.n < TRIES && !waited(p)))

  /** Looks at one series; returns false when nothing more should be done. */
  async function check(seriesId: number, userId: number, epoch: number, run: { taken: number }): Promise<boolean> {
    let res: Response
    let body: { series?: Series; books?: Book[] } | null
    try {
      res = await deps.fetch(`/api/v1/series/${seriesId}`, { credentials: 'same-origin', cache: 'no-store' })
      if (res.status === 401) return false
      if (!res.ok && res.status !== 404) return true
      body = await res.json()
    } catch {
      return true // also a 404 that is not the server's own answer
    }
    if (deps.epoch() !== epoch) return false
    if (res.status === 404) {
      // The series is gone or not visible any more; what is saved stays.
      if (body && typeof body === 'object') await deps.change(seriesId, (f) => (f?.userId === userId ? undefined : f))
      return true
    }
    const title = body?.series?.title
    const books = body?.books
    if (typeof title !== 'string' || !Array.isArray(books)) return true

    await deps.refresh()
    const estimate = await deps.estimate()
    // From here to the enqueueing nothing is awaited, so the follow cannot go away in between.
    if (deps.epoch() !== epoch) return false
    const record = find(seriesId, userId)
    if (!record) return true
    const free = estimate ? estimate.quota - estimate.usage : null
    const saved = new Set(deps.saved())
    const supported = books.filter((b) => engineFor(b.format) !== 'unsupported')
    const dealt = supported.filter((b) => (b.progress?.percent ?? 0) >= 0.999 || saved.has(b.id)).map((b) => b.id)
    const skip = new Set([...record.known, ...dealt])
    const blocked = deps.blocked()
    const held = { wifi: 0, room: 0, failed: 0 }
    const take: Book[] = []
    for (const book of supported) {
      if (skip.has(book.id) || deps.busy(book.id)) continue
      const size = book.size_bytes ?? 0
      const p = record.problems[book.id]
      if (p) {
        const grown = !!p.quota && free !== null && p.free != null && free - p.free >= size
        if (p.n >= TRIES || !(waited(p) || grown)) {
          held[p.quota && p.n < TRIES ? 'room' : 'failed']++
          continue
        }
      }
      if (blocked) held.wifi++
      else if (full(userId, book.id) || (free !== null && size * NEED > free * BUDGET - run.taken)) held.room++
      else {
        run.taken += size * NEED
        take.push(book)
      }
    }
    if (take.length > 0) deps.enqueue(take.map((b) => ({ ...b, series_id: seriesId })), userId)

    const reason = (['wifi', 'room', 'failed'] as const).find((r) => held[r] > 0)
    await deps.change(seriesId, (f) => {
      if (!f || f.userId !== userId) return f
      return { ...addKnown(f, dealt), title, checkedAt: new Date(deps.now()).toISOString(), hold: reason && { reason, count: held[reason] } }
    })
    return true
  }

  async function runAll(userId: number) {
    const epoch = deps.epoch()
    await deps.refresh()
    const run = { taken: 0 }
    for (const { seriesId } of (deps.follows() ?? []).filter((f) => f.userId === userId)) {
      if (deps.epoch() !== epoch) return
      try {
        if (!(await check(seriesId, userId, epoch, run))) return
      } catch {
        // this series is looked at again next time
      }
    }
  }

  let running: Promise<void> | null = null
  let again = false
  let user: number | null = null
  /** One run at a time; a request during a run causes one more run afterwards. */
  function sync(userId: number): Promise<void> {
    user = userId
    if (running) {
      again = true
      return running
    }
    running = (async () => {
      try {
        do {
          again = false
          await runAll(user!).catch(() => {})
        } while (again)
      } finally {
        running = null
      }
    })()
    return running
  }

  let stopped = false
  /** The connection or the setting for mobile data changed. */
  async function networkChanged() {
    if (deps.blocked()) {
      stopped = true
      await deps.stopAuto((j) => j.state !== 'failed')
    } else if (user !== null && (stopped || deps.follows()?.some((f) => f.hold?.reason === 'wifi'))) {
      stopped = false
      await sync(user)
    }
  }

  /** Looks again for the user of the last run. */
  const resync = () => (user === null ? Promise.resolve() : sync(user))

  return { follow, unfollow, restoreFollow, sync, resync, networkChanged }
}

const app = createFollow({
  fetch: (url, init) => fetch(url, init),
  now: () => Date.now(),
  follows: offlineFollows,
  change: changeFollow,
  refresh: refreshOffline,
  saved: () => (offlineBooks() ?? []).map((b) => b.bookId),
  busy: (bookId) => {
    const job = offlineJobs()[bookId]
    return !!job && job.state !== 'failed'
  },
  // Without narration.
  enqueue: (books, userId) => {
    for (const book of books) enqueueDownloads([book], userId, false, { seriesId: book.series_id, auto: true })
  },
  stopAuto: stopAutoDownloads,
  estimate: storageEstimate,
  blocked: mobileBlocked,
  epoch: offlineWipes,
})

export const follow = app.follow
export const unfollow = app.unfollow
export const restoreFollow = app.restoreFollow
export const syncFollows = app.sync

connection()?.addEventListener?.('change', () => void app.networkChanged())

const listeners = new Set<() => void>()
export function setFollowMobile(on: boolean) {
  try {
    if (on) localStorage.setItem(KEY, '1')
    else localStorage.removeItem(KEY)
  } catch {
    // storage blocked: the setting stays off
  }
  listeners.forEach((fn) => fn())
  void app.networkChanged()
  if (on) void app.resync()
}

const subscribe = (fn: () => void) => {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}
export const useFollowMobile = () => useSyncExternalStore(subscribe, followMobile)

const onConnection = (fn: () => void) => {
  connection()?.addEventListener?.('change', fn)
  return () => connection()?.removeEventListener?.('change', fn)
}
/** Whether the browser tells what kind of connection this is. */
export const useConnectionKnown = () => useSyncExternalStore(onConnection, connectionKnown)
