// State of the offline books for the UI: the index of downloaded books, the running and queued
// downloads (one at a time), and the number of reading positions waiting to be sent. Module level,
// read with React's useSyncExternalStore.
import { useSyncExternalStore } from 'react'
import type { Book } from '../api/books'
import { deleteBookEntries, deleteNarrationEntries } from './cache'
import { downloadBook, downloadNarration, type DownloadFailure } from './download'
import { idb, type OfflineBook } from './idb'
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
}

export type OfflineState = {
  /** The index is read from IndexedDB once; null until then. */
  books: OfflineBook[] | null
  jobs: Record<number, Job>
  /** Reading positions that wait for a connection. */
  pending: number
}

let state: OfflineState = { books: null, jobs: {}, pending: 0 }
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
  try {
    const [books, queue] = await Promise.all([idb.all<OfflineBook>('books'), queuedProgress()])
    books.sort((a, b) => b.downloadedAt.localeCompare(a.downloadedAt))
    set({ books, pending: queue.length })
  } catch {
    set({ books: state.books ?? [] })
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

/** What a download needs to know about its book. */
type DownloadBook = Pick<Book, 'id' | 'title' | 'series_title' | 'number'>
const fromInfo = (bookId: number, { title, series, number }: Pick<Job, 'title' | 'series' | 'number'>): DownloadBook => ({ id: bookId, title, series_title: series, number })

function queue({ id: bookId, title, series_title: series, number }: DownloadBook, userId: number, extra: Pick<Job, 'narration' | 'only'>) {
  waiting.push(bookId)
  setJob({ bookId, userId, title, series, number, state: 'queued', fraction: 0, ...extra }, bookId)
}

/** Puts books in the download queue (those already downloaded or queued are skipped). */
export function enqueueDownloads(books: DownloadBook[], userId: number, narration = false) {
  for (const book of books) {
    const id = book.id
    const job = state.jobs[id]
    if (job && job.state !== 'failed') continue
    if (state.books?.some((b) => b.bookId === id)) continue
    queue(book, userId, { narration })
  }
  void pump()
}

/** Saves (or renews) the narration of a book that is on the device. */
export function enqueueNarration(book: DownloadBook, userId: number) {
  const job = state.jobs[book.id]
  if (job && job.state !== 'failed') return
  queue(book, userId, { narration: true, only: true })
  void pump()
}

/** Starts a failed download again. */
export function retryDownload(job: Job) {
  const book = fromInfo(job.bookId, job)
  if (job.only) enqueueNarration(book, job.userId)
  else enqueueDownloads([book], job.userId, job.narration)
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
      try {
        const progress = (fraction: number) => {
          const cur = state.jobs[id]
          if (cur?.state === 'running' && fraction - cur.fraction >= 0.005) setJob({ ...cur, fraction }, id)
        }
        if (job.only) await downloadNarration(id, ctl.signal, progress)
        else await downloadBook(id, job.userId, ctl.signal, progress, job.narration)
        setJob(null, id)
      } catch (e) {
        const reason = (e as { reason?: DownloadFailure }).reason ?? 'failed'
        setJob(reason === 'cancelled' ? null : { ...job, state: 'failed', fraction: 0, failure: reason }, id)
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

/** Cancels a running or queued download and forgets a failed one. */
export function cancelDownload(bookId: number) {
  controllers.get(bookId)?.abort()
  const at = waiting.indexOf(bookId)
  if (at >= 0) waiting.splice(at, 1)
  if (!controllers.has(bookId)) setJob(null, bookId)
}

/** Cancels and waits until the download has cleaned up. */
async function stopDownload(bookId: number) {
  cancelDownload(bookId)
  while (controllers.has(bookId)) await new Promise((r) => setTimeout(r, 50))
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
  enqueueDownloads([fromInfo(bookId, info)], userId, !!saved?.narration || !!job?.narration)
}

/** Removes every downloaded book; positions that still wait to be sent stay. */
export async function removeAllOffline() {
  for (const ctl of controllers.values()) ctl.abort()
  waiting.length = 0
  await caches.delete(OFFLINE_CACHE).catch(() => {})
  await idb.clear('books').catch(() => {})
  await refreshOffline()
}

/** Everything of the offline mode: downloads, index, queued positions and marks (sign-out, another user). */
export async function wipeOffline() {
  // Before anything else: changes of the previous user must not be sent in the name of the next one.
  const queues = Promise.all([clearQueue(), clearMarksQueue()])
  for (const ctl of controllers.values()) ctl.abort()
  waiting.length = 0
  await caches.delete(OFFLINE_CACHE).catch(() => {})
  await idb.clear('books').catch(() => {})
  await queues
  set({ jobs: {}, books: [], pending: 0 })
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

