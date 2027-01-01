// Run with: node --test src/offline/store.test.ts
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { test } from 'node:test'

// The app code imports without extensions (the bundler resolves them); plain node needs the ".ts".
registerHooks({
  resolve(specifier, context, nextResolve) {
    try {
      return nextResolve(specifier, context)
    } catch (e) {
      if (!specifier.startsWith('.')) throw e
      return nextResolve(`${specifier}.ts`, context)
    }
  },
})

type Info = { title: string; series: string | null; number: number | null }
type Job = Info & { bookId: number; state: 'queued' | 'running' | 'failed'; seriesId?: number; auto?: boolean }
type Follow = { seriesId: number; userId: number; title: string; known: number[]; problems: Record<number, { n: number; quota?: boolean }> }
type Store = {
  enqueueDownloads(books: { id: number; title: string; series_title: string | null; number: number | null; series_id?: number }[], userId: number, narration?: boolean, extra?: { auto?: boolean }): void
  retryDownload(job: Job): void
  offlineJobs(): Record<number, Job>
  offlineFollows(): Follow[] | null
  changeFollow(seriesId: number, fn: (old: Follow | undefined) => Follow | undefined): Promise<void>
  cancelDownload(bookId: number): void
  stopAutoDownloads(match?: (job: Job) => boolean): Promise<void>
  removeAllOffline(): Promise<void>
  wipeOffline(): Promise<void>
  refreshOffline(): Promise<void>
}
// Not a literal: tsc would otherwise check the app code with the stricter resolution of the tests.
const path: string = './store.ts'
const { enqueueDownloads, retryDownload, offlineJobs, offlineFollows, changeFollow, cancelDownload, stopAutoDownloads, removeAllOffline, wipeOffline, refreshOffline } = (await import(path)) as Store

// Every download fails; IndexedDB does not exist at first, which the store tolerates.
globalThis.fetch = () => Promise.reject(new TypeError('offline'))
Object.defineProperty(globalThis, 'caches', { value: { open: async () => ({ keys: async () => [], match: async () => undefined, put: async () => {}, delete: async () => true }), delete: async () => true } })

const info = (job: Job) => ({ title: job.title, series: job.series, number: job.number })
const first: Info = { title: 'The First Volume', series: 'A Series', number: 1 }
const second: Info = { title: 'The Second Volume', series: 'A Series', number: 2 }

async function until(done: () => boolean) {
  for (let i = 0; i < 200 && !done(); i++) await new Promise((r) => setTimeout(r, 10))
  assert.ok(done(), 'timed out')
}
const allFailed = () => Object.values(offlineJobs()).every((j) => j.state === 'failed')

test('a download knows title, series and volume number from the start, also when it fails and is retried', async () => {
  enqueueDownloads(
    [first, second].map((b) => ({ id: b.number!, title: b.title, series_title: b.series, number: b.number })),
    7,
  )
  assert.equal(offlineJobs()[1].state, 'running')
  assert.equal(offlineJobs()[2].state, 'queued')
  assert.deepEqual(info(offlineJobs()[1]), first)
  assert.deepEqual(info(offlineJobs()[2]), second)

  await until(allFailed)
  assert.deepEqual(info(offlineJobs()[1]), first)
  assert.deepEqual(info(offlineJobs()[2]), second)

  retryDownload(offlineJobs()[1])
  assert.equal(offlineJobs()[1].state, 'running')
  assert.deepEqual(info(offlineJobs()[1]), first)
  await until(allFailed)
  assert.deepEqual(info(offlineJobs()[1]), first)
})

/** As much of IndexedDB as idb.ts needs, in memory. */
function fakeIndexedDB() {
  const stores = new Map<string, { keyPath: string; rows: Map<unknown, unknown> }>()
  const request = (result: unknown) => ({ result, onsuccess: null as null | (() => void) })
  const db = {
    objectStoreNames: { contains: (n: string) => stores.has(n) },
    createObjectStore: (n: string, o: { keyPath: string }) => stores.set(n, { keyPath: o.keyPath, rows: new Map() }),
    transaction: (name: string) => {
      const { keyPath, rows } = stores.get(name)!
      const tx = { oncomplete: null as null | (() => void), objectStore: () => store }
      // Writes apply at once and reads when their turn comes, so that read-and-write pairs do not interleave.
      const done = (op: () => unknown) => {
        const req = request(undefined)
        setImmediate(() => {
          req.result = op()
          req.onsuccess?.()
          tx.oncomplete?.()
        })
        return req
      }
      const now = (write: () => void) => {
        write()
        return done(() => undefined)
      }
      const store = {
        get: (k: unknown) => done(() => rows.get(k)),
        getAll: () => done(() => [...rows.values()]),
        put: (v: Record<string, unknown>) => now(() => void rows.set(v[keyPath], v)),
        delete: (k: unknown) => now(() => void rows.delete(k)),
        clear: () => now(() => rows.clear()),
      }
      return tx
    },
  }
  return {
    open: () => {
      const req = { result: db, onupgradeneeded: null as null | (() => void), onsuccess: null as null | (() => void) }
      setImmediate(() => {
        req.onupgradeneeded?.()
        req.onsuccess?.()
      })
      return req
    },
  }
}

const volume = (id: number) => ({ id, title: `Volume ${id}`, series_title: 'A Series', number: id, series_id: 5 })
const follow = () => offlineFollows()!.find((f) => f.seriesId === 5)!

test('how a download of a followed series ends is noted in the follow', async () => {
  Object.defineProperty(globalThis, 'indexedDB', { configurable: true, value: fakeIndexedDB() })
  await refreshOffline()
  await changeFollow(5, () => ({ seriesId: 5, userId: 7, title: 'A Series', known: [], problems: {} }))

  // No connection: nothing is recorded.
  enqueueDownloads([volume(10)], 7, false, { auto: true })
  await until(() => offlineJobs()[10]?.state === 'failed')
  assert.deepEqual(follow().problems, {})

  // Stopped by the app: still wanted.
  enqueueDownloads([volume(11), volume(12)], 7, false, { auto: true })
  await stopAutoDownloads((j) => j.state !== 'failed')
  assert.equal(offlineJobs()[11], undefined)
  assert.equal(offlineJobs()[12], undefined)
  assert.deepEqual(follow().known, [])

  // A failure of the server is recorded for automatic ones, and a retry stays automatic.
  globalThis.fetch = async () => new Response('no', { status: 500 })
  enqueueDownloads([volume(13)], 7, false, { auto: true })
  await until(() => offlineJobs()[13]?.state === 'failed')
  assert.equal(follow().problems[13].n, 1)
  retryDownload(offlineJobs()[13])
  assert.equal(offlineJobs()[13].auto, true)
  assert.equal(offlineJobs()[13].seriesId, 5)
  await until(() => offlineJobs()[13]?.state === 'failed')
  assert.equal(follow().problems[13].n, 2)
  enqueueDownloads([volume(14)], 7)
  await until(() => offlineJobs()[14]?.state === 'failed')
  assert.equal(follow().problems[14], undefined)

  // Dismissed by the user.
  cancelDownload(13)
  assert.deepEqual(follow().known, [13])
  assert.deepEqual(follow().problems, {})

  // Removing everything cancels what is queued, too.
  enqueueDownloads([volume(15), volume(16)], 7, false, { auto: true })
  await removeAllOffline()
  assert.deepEqual(offlineJobs(), {})
  for (const id of [10, 14, 15, 16]) assert.ok(follow().known.includes(id), `${id}`)

  // Signing out forgets the follows at once.
  const wiped = wipeOffline()
  assert.deepEqual(offlineFollows(), [])
  await wiped
  await refreshOffline()
  assert.deepEqual(offlineFollows(), [])
})

test('a finished download is never downloaded by itself again', async () => {
  globalThis.fetch = async (url) => new Response(String(url).endsWith('/file') ? 'book' : JSON.stringify({ format: 'epub', title: 'Volume 20', series_title: 'A Series', number: 20, cover_url: '' }))
  await changeFollow(5, () => ({ seriesId: 5, userId: 7, title: 'A Series', known: [], problems: {} }))
  enqueueDownloads([volume(20)], 7, false, { auto: true })
  await until(() => !offlineJobs()[20])
  assert.deepEqual(follow().known, [20])
})
