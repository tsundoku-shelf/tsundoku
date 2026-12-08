// A tiny IndexedDB wrapper: one database, two stores keyed by book id.
//  - books: the index of downloaded books (what the "On this device" page lists)
//  - queue: reading positions that could not be sent yet (the latest one per book)

export type OfflineBook = {
  bookId: number
  userId: number
  title: string
  series: string | null
  number: number | null
  cover: string
  format: string
  engine: 'epub' | 'pdf' | 'comic'
  /** Size of everything stored for the book. */
  bytes: number
  /** ISO time of the download. */
  downloadedAt: string
  /** Size and page count of the file at download time, to notice a changed file. */
  marker: string
}

export type QueuedProgress = { bookId: number; locator: string; percent: number; updatedAt: string }

type StoreName = 'books' | 'queue'

let db: Promise<IDBDatabase> | null = null

function open(): Promise<IDBDatabase> {
  db ??= new Promise((resolve, reject) => {
    const req = indexedDB.open('tsundoku-offline', 1)
    req.onupgradeneeded = () => {
      req.result.createObjectStore('books', { keyPath: 'bookId' })
      req.result.createObjectStore('queue', { keyPath: 'bookId' })
    }
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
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
  get: <T>(store: StoreName, key: number) => run<T | undefined>(store, 'readonly', (s) => s.get(key)),
  put: (store: StoreName, value: OfflineBook | QueuedProgress) => run(store, 'readwrite', (s) => s.put(value)),
  del: (store: StoreName, key: number) => run(store, 'readwrite', (s) => s.delete(key)),
  clear: (store: StoreName) => run(store, 'readwrite', (s) => s.clear()),
}
