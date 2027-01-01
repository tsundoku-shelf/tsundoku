// A tiny IndexedDB wrapper: one database with four stores.
//  - books: the index of downloaded books (what the "On this device" page lists)
//  - queue: reading positions that could not be sent yet (the latest one per book)
//  - marks: changes of bookmarks and notes that could not be sent yet (the latest one per mark)
//  - follows: series whose new volumes are downloaded by themselves (follow.ts)
import type { QueuedMark } from '../reader/marks/mark'

export type OfflineBook = {
  bookId: number
  userId: number
  title: string
  series: string | null
  number: number | null
  /** Missing for books saved before it was stored. */
  seriesId?: number
  cover: string
  format: string
  engine: 'epub' | 'pdf' | 'comic'
  /** Size of everything stored for the book, without the narration. */
  bytes: number
  /** The saved narration, if there is one. */
  narration?: { version: string; voice: string; voiceName: string; langs: string[]; bytes: number }
  /** ISO time of the download. */
  downloadedAt: string
  /** Size and page count of the file at download time, to notice a changed file. */
  marker: string
  /** Read already when saved, marked as read by hand or kept by choice: stays until read to the end again. */
  keepRead?: boolean
}

export type QueuedProgress = { bookId: number; locator: string; percent: number; updatedAt: string }

export type { QueuedMark }

export type Follow = {
  seriesId: number
  userId: number
  title: string
  /** Volumes that are dealt with and never downloaded by themselves (again). */
  known: number[]
  /** Failed automatic downloads by book ID; `free` is the space left after a full disk. */
  problems: Record<number, { n: number; at: string; quota?: boolean; free?: number | null }>
  /** Why new volumes are not downloading, as of the last check. */
  hold?: { reason: 'wifi' | 'room' | 'failed'; count: number }
  checkedAt?: string
}

type StoreName = 'books' | 'queue' | 'marks' | 'follows'

/** How long to wait for another tab with the old database version. */
const BLOCKED_WAIT = 3000

let db: Promise<IDBDatabase> | null = null

function open(): Promise<IDBDatabase> {
  db ??= new Promise((resolve, reject) => {
    const req = indexedDB.open('tsundoku-offline', 3)
    let gaveUp = false
    let timer: ReturnType<typeof setTimeout> | undefined
    // Only what is missing: the contents of older stores stay.
    req.onupgradeneeded = () => {
      const d = req.result
      const create = (name: StoreName, keyPath: string) => {
        if (!d.objectStoreNames.contains(name)) d.createObjectStore(name, { keyPath })
      }
      create('books', 'bookId')
      create('queue', 'bookId')
      create('marks', 'id')
      create('follows', 'seriesId')
    }
    // A tab of an older version keeps the database open: fail instead of waiting for ever.
    req.onblocked = () => {
      timer = setTimeout(() => {
        gaveUp = true
        reject(new Error('database blocked by another tab'))
      }, BLOCKED_WAIT)
    }
    req.onsuccess = () => {
      clearTimeout(timer)
      const d = req.result
      if (gaveUp) return d.close()
      // A newer version wants to upgrade: let go, the next call opens again.
      d.onversionchange = () => {
        d.close()
        db = null
      }
      resolve(d)
    }
    req.onerror = () => {
      clearTimeout(timer)
      reject(req.error)
    }
  })
  db.catch(() => {
    db = null
  })
  return db
}

async function run<T>(store: StoreName, mode: IDBTransactionMode, fn: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const d = await open()
  return new Promise<T>((resolve, reject) => {
    const tx = d.transaction(store, mode)
    const req = fn(tx.objectStore(store))
    tx.oncomplete = () => resolve(req.result)
    tx.onerror = () => reject(tx.error)
    tx.onabort = () => reject(tx.error)
  })
}

export const idb = {
  all: <T>(store: StoreName) => run<T[]>(store, 'readonly', (s) => s.getAll()),
  get: <T>(store: StoreName, key: number | string) => run<T | undefined>(store, 'readonly', (s) => s.get(key)),
  put: (store: StoreName, value: OfflineBook | QueuedProgress | QueuedMark | Follow) => run(store, 'readwrite', (s) => s.put(value)),
  del: (store: StoreName, key: number | string) => run(store, 'readwrite', (s) => s.delete(key)),
  /** Reads and writes one entry in one transaction; `fn` returns the new value, undefined to delete it. */
  update: <T>(store: StoreName, key: number | string, fn: (old: T | undefined) => T | undefined) =>
    run(store, 'readwrite', (s) => {
      const req = s.get(key)
      req.onsuccess = () => {
        const next = fn(req.result as T | undefined)
        if (next === undefined) s.delete(key)
        else if (next !== req.result) s.put(next)
      }
      return req
    }),
  clear: (store: StoreName) => run(store, 'readwrite', (s) => s.clear()),
}
