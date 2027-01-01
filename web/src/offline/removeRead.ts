// "Remove read books automatically", a setting of the device: a saved book leaves it once it is finished.
// The server is asked before anything is removed, and an open book stays. A book marked as read by hand on
// this device is not removed without asking. Files on the server are never touched.
import { useSyncExternalStore } from 'react'
import { readCachedProgress, storeCachedProgress, type StoredPosition } from './cache'
import type { OfflineBook } from './idb'
import { queuedMarks } from './marksQueue'
import { queuedProgress } from './progressQueue'
import { progressUrl } from './shared'
import { offlineBooks, offlineJobs, onOfflineChange, refreshOffline, removeOfflineBook, setKeepRead } from './store'

const KEY = 'tsundoku.offline.removeRead'
const PARALLEL = 4
const DEBOUNCE = 1500

const listeners = new Set<() => void>()
const emit = () => listeners.forEach((fn) => fn())

export function removeReadOn(): boolean {
  try {
    return localStorage.getItem(KEY) === '1'
  } catch {
    return false
  }
}

export function setRemoveRead(on: boolean) {
  try {
    if (on) localStorage.setItem(KEY, '1')
    else localStorage.removeItem(KEY)
  } catch {
    // storage blocked: the setting stays off
  }
  if (!on) asked = []
  emit()
  if (on) tidyReadSoon()
}

const subscribe = (fn: () => void) => {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}
export const useRemoveRead = () => useSyncExternalStore(subscribe, removeReadOn)

// ---- The question after marking as read by hand ----

// Only in memory: unanswered, the books stay (they have keepRead).
let asked: number[] = []

/** The books the question is about. */
export const askedBooks = () => asked
export const useAskedBooks = () => useSyncExternalStore(subscribe, askedBooks)

/** Takes the books out of the question that `gone` says yes to. */
export function dropAsked(gone: (bookId: number) => boolean) {
  const next = asked.filter((id) => !gone(id))
  if (next.length === asked.length) return
  asked = next
  emit()
}

// ---- What keeps a book on the device for the moment ----

const open = new Map<number, number>()
/** Marks whose request runs: nothing is removed until the books concerned have keepRead. */
let marking = 0
/** Counts the marks, to notice that a server answer is older than one of them. */
let marks = 0

const lockName = (bookId: number) => `tsundoku-reading-${bookId}`
/** Web Locks are missing in an insecure context; then only this tab is known. */
const webLocks = (): LockManager | undefined => globalThis.navigator?.locks

/** Called by a reader while it shows the book; returns the release. */
export function holdOpen(bookId: number): () => void {
  open.set(bookId, (open.get(bookId) ?? 0) + 1)
  let done = () => {}
  const released = new Promise<void>((resolve) => (done = resolve))
  // Shared, so that readers in other tabs count too. Released before it is granted, it ends at once when it is.
  void webLocks()
    ?.request(lockName(bookId), { mode: 'shared' }, () => released)
    .catch(() => {})
  let over = false
  return () => {
    if (over) return
    over = true
    const left = (open.get(bookId) ?? 1) - 1
    if (left > 0) open.set(bookId, left)
    else open.delete(bookId)
    done()
    tidyReadSoon()
  }
}

/** Runs `fn` unless a reader, here or in another tab, has the book; readers that open meanwhile wait. */
async function unlessOpen(bookId: number, fn: () => Promise<void>): Promise<void> {
  if (open.has(bookId)) return
  const locks = webLocks()
  if (!locks) return fn()
  await locks.request(lockName(bookId), { ifAvailable: true }, async (lock) => {
    if (lock) await fn()
  })
}

// ---- The sweep ----

/** What the sweep needs of the app; handed in so that the decisions can be tested. */
export type RemoveReadDeps = {
  online: () => boolean
  fetch: (url: string, init: RequestInit) => Promise<Response>
  /** The index of saved books, read again. */
  books: () => Promise<OfflineBook[]>
  /** The entry as it is now. */
  book: (bookId: number) => OfflineBook | undefined
  hasJob: (bookId: number) => boolean
  /** The percent of an unsent reading position. */
  queuedPercent: (bookId: number) => Promise<number | undefined>
  hasQueuedMark: (bookId: number) => Promise<boolean>
  storedProgress: (bookId: number) => Promise<StoredPosition | null>
  /** Resolves to true when the stored progress changed. */
  storeProgress: (bookId: number, progress: StoredPosition | null) => Promise<boolean>
  setKeepRead: (bookId: number, keep: boolean) => Promise<void>
  remove: (bookId: number) => Promise<void>
  refresh: () => Promise<void>
}

type Answer = { progress: StoredPosition | null } | 'unknown' | 'signedOut'

async function parallel<T>(items: T[], fn: (item: T) => Promise<void>) {
  let next = 0
  const worker = async () => {
    while (next < items.length) await fn(items[next++])
  }
  await Promise.all(Array.from({ length: Math.min(PARALLEL, items.length) }, worker))
}

export function createRemoveRead(deps: RemoveReadDeps) {
  const busy = (id: number) => open.has(id) || marking > 0 || deps.hasJob(id)
  const unsent = async (id: number) => (await deps.queuedPercent(id)) !== undefined || (await deps.hasQueuedMark(id))

  // The service worker answers a saved book's progress from the stored copy when the network fails, and an
  // old copy must never lead to a removal. It looks the copy up by the full URL (sw.ts), so with a query
  // nothing is found and the request goes to the network untouched.
  async function ask(id: number): Promise<Answer> {
    try {
      const res = await deps.fetch(`${progressUrl(id)}?fresh`, { credentials: 'same-origin', cache: 'no-store' })
      if (res.status === 401) return 'signedOut'
      if (!res.ok) return 'unknown'
      const progress = (await res.json()) as StoredPosition | null
      if (progress !== null && typeof progress?.completed !== 'boolean') return 'unknown'
      return { progress }
    } catch {
      return 'unknown'
    }
  }

  async function sweep() {
    if (!removeReadOn() || !deps.online()) return
    let signedOut = false
    let stored = false
    await parallel(await deps.books(), async ({ bookId }) => {
      try {
        if (signedOut || !removeReadOn() || busy(bookId) || (await unsent(bookId))) return
        const before = marks
        const answer = await ask(bookId)
        if (answer === 'signedOut') signedOut = true
        if (signedOut || typeof answer === 'string') return
        await unlessOpen(bookId, async () => {
          if ((await deps.queuedPercent(bookId)) !== undefined || marks !== before) return
          if (await deps.storeProgress(bookId, answer.progress)) stored = true
          const book = deps.book(bookId)
          if (!book) return
          if (!answer.progress?.completed) {
            if (book.keepRead && marks === before) await deps.setKeepRead(bookId, false)
            return
          }
          if (book.keepRead || (await unsent(bookId))) return
          // The request took a while: look again, with nothing awaited before the removal.
          const now = deps.book(bookId)
          if (now && !now.keepRead && removeReadOn() && !busy(bookId) && marks === before) await deps.remove(bookId)
        })
      } catch {
        // this book is looked at again next time
      }
    })
    if (stored) await deps.refresh()
  }

  let running: Promise<void> | null = null
  let again = false
  /** One sweep at a time; a request during a run causes one more run afterwards. */
  function tidy(): Promise<void> {
    if (running) {
      again = true
      return running
    }
    running = (async () => {
      try {
        do {
          again = false
          await sweep().catch(() => {})
        } while (again)
      } finally {
        running = null
      }
    })()
    return running
  }

  /** The saved books that are finished already, as far as this device can tell. */
  async function findRead(): Promise<OfflineBook[]> {
    const books = await deps.books()
    const read = new Set<number>()
    await parallel(books, async ({ bookId }) => {
      const queued = await deps.queuedPercent(bookId)
      let done: boolean | undefined
      if (queued !== undefined) done = queued >= 0.999
      else {
        const answer = deps.online() ? await ask(bookId) : 'unknown'
        done = typeof answer === 'string' ? (await deps.storedProgress(bookId).catch(() => null))?.completed : answer.progress?.completed
      }
      if (done) read.add(bookId)
    })
    return books.filter((b) => read.has(b.bookId))
  }

  /**
   * Turns the setting on, with the answer for the books that are read already. "Remove" is an explicit
   * wish, so it also works offline; only a book that is open stays.
   */
  async function turnOn(read: OfflineBook[], keep: boolean) {
    // Before the setting is on: a sweep must not see these books without the answer.
    for (const { bookId } of read) await deps.setKeepRead(bookId, keep)
    setRemoveRead(true)
    if (!keep) for (const { bookId } of read) await unlessOpen(bookId, () => deps.remove(bookId))
  }

  /** Keeps the saved ones of the books just marked as read and asks about them. */
  async function keepAndAsk(ids: number[]) {
    if (ids.length === 0 || !removeReadOn()) return
    await deps.books()
    const saved = ids.filter((id) => deps.book(id))
    for (const id of saved) await deps.setKeepRead(id, true)
    const added = saved.filter((id) => !asked.includes(id))
    if (added.length === 0 || !removeReadOn()) return
    asked = [...asked, ...added]
    emit()
  }

  /**
   * Runs a request that marks books as read or unread by hand, or undoes that. `changed` names the books it
   * marked. No sweep removes anything until those read ones are kept and in the question.
   */
  async function duringMark<T>(request: () => Promise<T>, changed: (result: T) => { read?: number[]; unread?: number[] }): Promise<T> {
    marking++
    marks++
    try {
      const result = await request()
      const { read = [], unread = [] } = changed(result)
      dropAsked((id) => unread.includes(id))
      // The mark itself went through: a failure here must not look like it did not.
      await keepAndAsk(read).catch(() => {})
      return result
    } finally {
      marking--
      tidyReadSoon()
    }
  }

  /** "Remove" is an explicit wish (no server check); an open book is left to the next sweep. */
  async function answer(remove: boolean) {
    const ids = asked
    asked = []
    emit()
    if (!remove) return
    for (const id of ids) {
      await deps.setKeepRead(id, false)
      await unlessOpen(id, () => deps.remove(id))
    }
  }

  return { tidy, findRead, turnOn, duringMark, answer }
}

const app = createRemoveRead({
  online: () => navigator.onLine,
  fetch: (url, init) => fetch(url, init),
  books: async () => {
    await refreshOffline()
    return offlineBooks() ?? []
  },
  book: (bookId) => offlineBooks()?.find((b) => b.bookId === bookId),
  hasJob: (bookId) => {
    const job = offlineJobs()[bookId]
    return !!job && job.state !== 'failed'
  },
  queuedPercent: async (bookId) => (await queuedProgress()).find((p) => p.bookId === bookId)?.percent,
  hasQueuedMark: async (bookId) => (await queuedMarks(bookId)).length > 0,
  storedProgress: readCachedProgress,
  storeProgress: storeCachedProgress,
  setKeepRead,
  remove: removeOfflineBook,
  refresh: refreshOffline,
})

export const tidyRead = app.tidy
export const findRead = app.findRead
export const turnOnRemoveRead = app.turnOn
export const duringMark = app.duringMark
export const answerRemoveRead = app.answer
// A book that left the device by other means (also at sign-out) leaves the question.
onOfflineChange(() => {
  const books = offlineBooks()
  if (books) dropAsked((id) => !books.some((b) => b.bookId === id))
})

let timer: ReturnType<typeof setTimeout> | undefined
export function tidyReadSoon() {
  clearTimeout(timer)
  timer = setTimeout(() => void tidyRead(), DEBOUNCE)
}
