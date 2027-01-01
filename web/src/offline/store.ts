// State of the offline books for the UI: the index of downloaded books, the running and queued
// downloads (one at a time), and the number of reading positions waiting to be sent. Module level,
// read with React's useSyncExternalStore.
import { useSyncExternalStore } from 'react'
import type { Book } from '../api/books'
import { deleteBookEntries, deleteNarrationEntries } from './cache'
import { downloadBook, downloadNarration, type DownloadFailure } from './download'
import { addKnown, addProblem } from './followRecords'
import { idb, type Follow, type OfflineBook } from './idb'
import { OFFLINE_CACHE } from './shared'
import { clearMarksQueue } from './marksQueue'
import { clearQueue, onQueueChange, queuedProgress } from './progressQueue'

export type Job = {
  bookId: number
  userId: number
  /** Known from the start, as the index only has the book once it is finished. */
  title: string
  series: string | null
  number: number | null
  state: 'queued' | 'running' | 'failed'
  /** 0..1 */
  fraction: number
  failure?: DownloadFailure
  /** The narration is saved as well; with `only` the book is on the device already. */
  narration?: boolean
  only?: boolean
  seriesId?: number | null
  /** Started by following the series, not by hand. */
  auto?: boolean
}

export type OfflineState = {
  /** The index is read from IndexedDB once; null until then. */
  books: OfflineBook[] | null
  jobs: Record<number, Job>
  /** Reading positions that wait for a connection. */
  pending: number
  /** Followed series; null until read. */
  follows: Follow[] | null
}

let state: OfflineState = { books: null, jobs: {}, pending: 0, follows: null }
/** Counts the wipes: what was started before one must not go on after it. */
let wipes = 0
let wiping = false
const listeners = new Set<() => void>()
const controllers = new Map<number, AbortController>()
const waiting: number[] = []
let running = false

function set(patch: Partial<OfflineState>) {
  state = { ...state, ...patch }
  listeners.forEach((fn) => fn())
}
const setJob = (job: Job | null, bookId: number) => {
  const jobs = { ...state.jobs }
  if (job) jobs[bookId] = job
  else delete jobs[bookId]
  set({ jobs })
}

/** Reads the index and the queue again. */
export async function refreshOffline() {
  const epoch = wipes
  try {
    const [books, queue, follows] = await Promise.all([idb.all<OfflineBook>('books'), queuedProgress(), idb.all<Follow>('follows')])
    books.sort((a, b) => b.downloadedAt.localeCompare(a.downloadedAt))
    set({ books, pending: queue.length, follows: wiping || epoch !== wipes ? [] : follows })
  } catch {
    set({ books: state.books ?? [], follows: state.follows ?? [] })
  }
}
onQueueChange(() => void refreshOffline())
if (typeof indexedDB !== 'undefined') void refreshOffline()

/** Called after every change of the state; returns the unsubscribe. */
export const onOfflineChange = (fn: () => void) => subscribe(fn)

const subscribe = (fn: () => void) => {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}
export const useOffline = () => useSyncExternalStore(subscribe, () => state)

/** The books of the offline index, once it has been read (null before). */
export const offlineBooks = () => state.books
/** The running, queued and failed downloads. */
export const offlineJobs = () => state.jobs
export const offlineFollows = () => state.follows
export const offlineWipes = () => wipes

function showFollow(seriesId: number, follow: Follow | undefined) {
  if (!state.follows) return
  const at = state.follows.findIndex((f) => f.seriesId === seriesId)
  if (follow === state.follows[at]) return
  const follows = [...state.follows]
  if (!follow) follows.splice(at, 1)
  else if (at < 0) follows.push(follow)
  else follows[at] = follow
  set({ follows })
}

/** Creates, changes or (with undefined) deletes a follow. The state changes at once, the database after. */
export async function changeFollow(seriesId: number, fn: (old: Follow | undefined) => Follow | undefined) {
  if (wiping) return
  const epoch = wipes
  showFollow(seriesId, fn(state.follows?.find((f) => f.seriesId === seriesId)))
  try {
    await idb.update<Follow>('follows', seriesId, fn)
    const now = await idb.get<Follow>('follows', seriesId)
    if (epoch === wipes) showFollow(seriesId, now)
  } catch {
    // storage blocked: it holds until the app is closed
  }
}

/** Changes the follow of a job's series, if there is one. */
function settle(job: Job, fn: (f: Follow) => Follow) {
  if (job.seriesId == null) return
  void changeFollow(job.seriesId, (f) => (f && f.userId === job.userId ? fn(f) : f))
}

/** What a download needs to know about its book. */
type DownloadBook = Pick<Book, 'id' | 'title' | 'series_title' | 'number'> & Partial<Pick<Book, 'series_id'>>
const fromInfo = (bookId: number, { title, series, number }: Pick<Job, 'title' | 'series' | 'number'>): DownloadBook => ({ id: bookId, title, series_title: series, number })

type Extra = Pick<Job, 'narration' | 'only' | 'seriesId' | 'auto'>

function queue({ id: bookId, title, series_title: series, number, series_id: seriesId }: DownloadBook, userId: number, extra: Extra) {
  waiting.push(bookId)
  setJob({ bookId, userId, title, series, number, seriesId, state: 'queued', fraction: 0, ...extra }, bookId)
}

/** Puts books in the download queue (those already downloaded or queued are skipped). */
export function enqueueDownloads(books: DownloadBook[], userId: number, narration = false, extra: Pick<Job, 'seriesId' | 'auto'> = {}) {
  for (const book of books) {
    const id = book.id
    const job = state.jobs[id]
    if (job && job.state !== 'failed') {
      // Now asked for by hand as well: it is not an automatic one any more.
      if (job.auto && !extra.auto) setJob({ ...job, auto: undefined }, id)
      continue
    }
    if (state.books?.some((b) => b.bookId === id)) continue
    queue(book, userId, { narration, ...extra })
  }
  void pump()
}

/** Saves (or renews) the narration of a book that is on the device. */
export function enqueueNarration(book: DownloadBook, userId: number, extra: Pick<Job, 'seriesId' | 'auto'> = {}) {
  const job = state.jobs[book.id]
  if (job && job.state !== 'failed') return
  queue(book, userId, { narration: true, only: true, ...extra })
  void pump()
}

/** Starts a failed download again. */
export function retryDownload(job: Job) {
  const book = fromInfo(job.bookId, job)
  const extra = { seriesId: job.seriesId, auto: job.auto }
  if (job.only) enqueueNarration(book, job.userId, extra)
  else enqueueDownloads([book], job.userId, job.narration, extra)
}

/** Runs `fn` while no other tab downloads the book; false if one does. */
async function asOnlyTab(bookId: number, fn: () => Promise<void>): Promise<boolean> {
  const locks = globalThis.navigator?.locks
  if (!locks) {
    await fn()
    return true
  }
  return locks.request(`tsundoku-download-${bookId}`, { ifAvailable: true }, async (lock) => {
    if (lock) await fn()
    return !!lock
  })
}

async function pump() {
  if (running) return
  running = true
  try {
    for (let id = waiting.shift(); id !== undefined; id = waiting.shift()) {
      const job = state.jobs[id]
      if (!job || job.state !== 'queued') continue // cancelled while waiting
      const ctl = new AbortController()
      controllers.set(id, ctl)
      setJob({ ...job, state: 'running' }, id)
      const epoch = wipes
      try {
        const progress = (fraction: number) => {
          const cur = state.jobs[id]
          if (cur?.state === 'running' && fraction - cur.fraction >= 0.005) setJob({ ...cur, fraction }, id)
        }
        const mine = await asOnlyTab(id, async () => {
          // Another tab may have saved it while this one waited for its turn.
          if (job.auto && (await idb.get('books', id).catch(() => undefined))) return
          if (job.only) await downloadNarration(id, ctl.signal, progress)
          else await downloadBook(id, job.userId, ctl.signal, progress, job.narration)
        })
        if (mine) settle(state.jobs[id] ?? job, (f) => addKnown(f, [id]))
        setJob(null, id)
      } catch (e) {
        const reason = (e as { reason?: DownloadFailure }).reason ?? 'failed'
        const cur = state.jobs[id] ?? job
        if (cur.auto && (reason === 'failed' || reason === 'quota')) {
          const estimate = reason === 'quota' ? await storageEstimate() : null
          if (!ctl.signal.aborted) {
            const at = new Date().toISOString()
            settle(cur, (f) => addProblem(f, id, at, reason === 'quota', estimate && estimate.quota - estimate.usage))
          }
        }
        const gone = reason === 'cancelled' || ctl.signal.aborted || epoch !== wipes
        setJob(gone ? null : { ...cur, state: 'failed', fraction: 0, failure: reason }, id)
        // A full disk stops the queue: the next books would fail the same way.
        if (reason === 'quota') {
          for (const w of waiting.splice(0)) setJob(null, w)
        }
      } finally {
        controllers.delete(id)
      }
      await refreshOffline()
    }
  } finally {
    running = false
  }
}

/** Cancels a running or queued download and forgets a failed one. It is not downloaded by itself later. */
export function cancelDownload(bookId: number) {
  const job = state.jobs[bookId]
  if (job) settle(job, (f) => addKnown(f, [bookId]))
  halt(bookId)
}

/** Takes a download out of the queue without deciding anything about the book. */
function halt(bookId: number) {
  controllers.get(bookId)?.abort()
  const at = waiting.indexOf(bookId)
  if (at >= 0) waiting.splice(at, 1)
  if (!controllers.has(bookId)) setJob(null, bookId)
}

/** Cancels and waits until the download has cleaned up. */
async function stopDownload(bookId: number) {
  cancelDownload(bookId)
  await stopped(bookId)
}

async function stopped(bookId: number) {
  while (controllers.has(bookId)) await new Promise((r) => setTimeout(r, 50))
}

/** Stops automatic downloads (no Wi-Fi, series not followed any more); they stay wanted. */
export async function stopAutoDownloads(match: (job: Job) => boolean = () => true) {
  const ids = Object.values(state.jobs)
    .filter((j) => j.auto && match(j))
    .map((j) => j.bookId)
  // All out of the queue first, so that none starts while another is stopped.
  ids.forEach(halt)
  await Promise.all(ids.map(stopped))
}

export async function removeOfflineBook(bookId: number) {
  await stopDownload(bookId)
  await deleteBookEntries(bookId).catch(() => {})
  await idb.del('books', bookId).catch(() => {})
  await refreshOffline()
}

/** Sets or clears OfflineBook.keepRead. */
export async function setKeepRead(bookId: number, keep: boolean) {
  await idb.update<OfflineBook>('books', bookId, (b) => b && (!!b.keepRead === keep ? b : { ...b, keepRead: keep || undefined }))
  await refreshOffline()
}

/** Removes the saved narration only; the book stays. */
export async function removeOfflineNarration(bookId: number) {
  await stopDownload(bookId)
  await idb.update<OfflineBook>('books', bookId, (b) => b && { ...b, narration: undefined }).catch(() => {})
  await deleteNarrationEntries(bookId).catch(() => {})
  await refreshOffline()
}

/** Replaces the copy of a book whose file changed on the server (no-op if it was not downloaded). */
export async function redownload(bookId: number, userId: number) {
  await refreshOffline()
  const job = state.jobs[bookId]
  const saved = state.books?.find((b) => b.bookId === bookId)
  const info = saved ?? (job?.state === 'failed' ? undefined : job)
  if (!info) return
  await removeOfflineBook(bookId)
  enqueueDownloads([fromInfo(bookId, info)], userId, !!saved?.narration || !!job?.narration, { seriesId: job?.seriesId, auto: job?.auto })
}

/** Removes every downloaded book; positions that still wait to be sent stay. */
export async function removeAllOffline() {
  await Promise.all(Object.keys(state.jobs).map((id) => stopDownload(Number(id))))
  await caches.delete(OFFLINE_CACHE).catch(() => {})
  await idb.clear('books').catch(() => {})
  await refreshOffline()
}

/** Everything of the offline mode: downloads, index, queued positions and marks (sign-out, another user). */
export async function wipeOffline() {
  // Before anything else: changes of the previous user must not be sent in the name of the next one.
  const queues = Promise.all([clearQueue(), clearMarksQueue()])
  wipes++
  wiping = true
  const follows = idb.clear('follows').catch(() => {})
  for (const ctl of controllers.values()) ctl.abort()
  waiting.length = 0
  set({ jobs: {}, follows: [] })
  try {
    await caches.delete(OFFLINE_CACHE).catch(() => {})
    await idb.clear('books').catch(() => {})
    await Promise.all([queues, follows])
    set({ jobs: {}, books: [], follows: [], pending: 0 })
  } finally {
    wiping = false
  }
}

/** Total size and the browser's estimate of what the site may use. */
export async function storageEstimate(): Promise<{ usage: number; quota: number } | null> {
  try {
    const e = await navigator.storage?.estimate?.()
    return e?.quota ? { usage: e.usage ?? 0, quota: e.quota } : null
  } catch {
    return null
  }
}

