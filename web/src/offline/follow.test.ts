// Run with: node --test src/offline/follow.test.ts
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { beforeEach, test } from 'node:test'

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

type Follow = {
  seriesId: number
  userId: number
  title: string
  known: number[]
  problems: Record<number, { n: number; at: string; quota?: boolean; free?: number | null }>
  hold?: { reason: string; count: number }
  checkedAt?: string
}
type Book = { id: number; format: string; size_bytes: number; progress?: { percent: number }; series_id?: number }
type Job = { bookId: number; seriesId?: number; auto?: boolean }
type Deps = {
  fetch: (url: string, init: RequestInit) => Promise<Response>
  now: () => number
  follows: () => Follow[] | null
  change: (seriesId: number, fn: (old: Follow | undefined) => Follow | undefined) => Promise<void>
  refresh: () => Promise<void>
  saved: () => number[]
  busy: (bookId: number) => boolean
  enqueue: (books: Book[], userId: number) => void
  stopAuto: (match: (job: Job) => boolean) => Promise<void>
  estimate: () => Promise<{ usage: number; quota: number } | null>
  blocked: () => boolean
  epoch: () => number
}
type Module = {
  createFollow(deps: Deps): {
    follow(series: { id: number; title: string }, userId: number, all: number[], wanted: number[]): Promise<void>
    unfollow(seriesId: number): Promise<void>
    restoreFollow(record: Follow): Promise<void>
    sync(userId: number): Promise<void>
    networkChanged(): Promise<void>
  }
  mobileBlocked(): boolean
}
type Records = { addKnown(f: Follow, ids: number[]): Follow; addProblem(f: Follow, id: number, at: string, quota: boolean, free: number | null): Follow }

const storage = new Map<string, string>()
Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: { getItem: (k: string) => storage.get(k) ?? null, setItem: (k: string, v: string) => void storage.set(k, v), removeItem: (k: string) => void storage.delete(k) },
})
const browser = (connection?: { type?: string; saveData?: boolean }) => Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { onLine: true, connection } })
browser()

// Not a literal: tsc would otherwise check the app code with the stricter resolution of the tests.
const path: string = './follow.ts'
const recordsPath: string = './followRecords.ts'
const { createFollow, mobileBlocked } = (await import(path)) as Module
const { addKnown, addProblem } = (await import(recordsPath)) as Records

beforeEach(() => {
  storage.clear()
  browser()
})

const HOUR = 60 * 60_000
const MB = 1_000_000
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const book = (id: number, extra: Partial<Book> = {}): Book => ({ id, format: 'cbz', size_bytes: 10 * MB, ...extra })

/** A device that follows series 5 since it had the volumes 1 and 2. */
async function device(extra: number[] = [3]) {
  const w = {
    books: [book(1), book(2), ...extra.map((id) => book(id))],
    follows: [] as Follow[],
    saved: new Set<number>(),
    jobs: new Map<number, Job>(),
    enqueued: [] as number[],
    asked: [] as { url: string; init: RequestInit }[],
    free: null as number | null,
    time: Date.parse('2026-01-01T00:00:00Z'),
    epoch: 0,
    blocked: false,
    respond: undefined as undefined | ((seriesId: number) => Response | Promise<Response>),
    app: undefined as unknown as ReturnType<Module['createFollow']>,
    follow: () => w.follows.find((f) => f.seriesId === 5)!,
    /** The next sync; returns the volumes it started. */
    sync: async () => {
      w.enqueued = []
      await w.app.sync(7)
      return w.enqueued
    },
    change: (fn: (f: Follow) => Follow) => {
      w.follows = w.follows.map((f) => (f.seriesId === 5 ? fn(f) : f))
    },
    /** What the download store does. */
    finish: (id: number) => {
      w.jobs.delete(id)
      w.saved.add(id)
      w.change((f) => addKnown(f, [id]))
    },
    cancel: (id: number) => {
      w.jobs.delete(id)
      w.change((f) => addKnown(f, [id]))
    },
    fail: (id: number, quota = false) => {
      w.jobs.delete(id)
      w.change((f) => addProblem(f, id, new Date(w.time).toISOString(), quota, quota ? w.free : null))
    },
  }
  w.app = createFollow({
    fetch: async (url, init) => {
      w.asked.push({ url, init })
      const id = Number(url.match(/series\/(\d+)/)![1])
      return w.respond ? w.respond(id) : json({ series: { id, title: 'A Series' }, books: w.books })
    },
    now: () => w.time,
    follows: () => w.follows,
    change: async (seriesId, fn) => {
      const next = fn(w.follows.find((f) => f.seriesId === seriesId))
      w.follows = w.follows.filter((f) => f.seriesId !== seriesId).concat(next ? [next] : [])
    },
    refresh: async () => {},
    saved: () => [...w.saved],
    busy: (id) => w.jobs.has(id),
    enqueue: (books) => {
      for (const b of books) {
        w.enqueued.push(b.id)
        w.jobs.set(b.id, { bookId: b.id, seriesId: b.series_id, auto: true })
      }
    },
    stopAuto: async (match) => {
      for (const job of [...w.jobs.values()]) if (job.auto && match(job)) w.jobs.delete(job.bookId)
    },
    estimate: async () => (w.free === null ? null : { usage: 0, quota: w.free }),
    blocked: () => w.blocked,
    epoch: () => w.epoch,
  })
  await w.app.follow({ id: 5, title: 'A Series' }, 7, [1, 2], [])
  return w
}

test('a new unread volume is downloaded, past any cache, and the check is noted', async () => {
  const d = await device()
  assert.deepEqual(await d.sync(), [3])
  assert.equal(d.asked[0].url, '/api/v1/series/5')
  assert.equal(d.asked[0].init.cache, 'no-store')
  assert.equal(d.jobs.get(3)!.seriesId, 5)
  assert.equal(d.follow().checkedAt, '2026-01-01T00:00:00.000Z')
  // Queued already.
  assert.deepEqual(await d.sync(), [])
})

test('with wanted = [] only volumes added afterwards are downloaded', async () => {
  const d = await device([])
  assert.deepEqual(await d.sync(), [])
  d.books.push(book(3))
  assert.deepEqual(await d.sync(), [3])
})

test('following with wanted volumes downloads those and clears their failures', async () => {
  const d = await device()
  d.fail(3)
  await d.app.follow({ id: 5, title: 'A Series' }, 7, [1, 2, 3], [3])
  assert.deepEqual(d.follow().problems, {})
  assert.deepEqual(await d.sync(), [3])
})

test('a volume seen already read, or saved, stays out for good; unknown formats are ignored', async () => {
  const d = await device([3, 4, 5])
  d.books[2].progress = { percent: 1 }
  d.saved.add(4)
  d.books[4].format = 'docx'
  assert.deepEqual(await d.sync(), [])
  assert.deepEqual(d.follow().known.sort(), [1, 2, 3, 4])
  d.books[2].progress = { percent: 0 }
  d.saved.clear()
  assert.deepEqual(await d.sync(), [])
})

test('a volume removed after it was downloaded, or cancelled, is not downloaded again', async () => {
  const d = await device([3, 4])
  assert.deepEqual(await d.sync(), [3, 4])
  d.finish(3)
  d.cancel(4)
  d.saved.clear() // by hand or by "remove read books"
  assert.deepEqual(await d.sync(), [])
})

test('an unfinished download is started again at the next run', async () => {
  const d = await device()
  await d.sync()
  d.jobs.clear() // the app was closed
  assert.deepEqual(await d.sync(), [3])
})

test('a failed download is tried again a day later, three times in total', async () => {
  const d = await device()
  for (let attempt = 1; attempt <= 3; attempt++) {
    assert.deepEqual(await d.sync(), [3], `attempt ${attempt}`)
    d.fail(3)
    d.time += 23 * HOUR
    assert.deepEqual(await d.sync(), [])
    assert.deepEqual(d.follow().hold, { reason: 'failed', count: 1 })
    d.time += HOUR
  }
  d.time += 100 * HOUR
  assert.deepEqual(await d.sync(), [])
  assert.deepEqual(d.follow().hold, { reason: 'failed', count: 1 })
})

test('a network failure is not recorded and retried at once', async () => {
  const d = await device()
  await d.sync()
  d.jobs.delete(3) // the store records nothing for it
  assert.deepEqual(await d.sync(), [3])
})

test('only what fits into the free space is started', async () => {
  const d = await device([3, 4, 5])
  d.books[2].size_bytes = 40 * MB
  d.books[3].size_bytes = 40 * MB
  d.free = 70 * MB // 63 to use: 48 for one large book, then only the small one
  assert.deepEqual(await d.sync(), [3, 5])
  assert.deepEqual(d.follow().hold, { reason: 'room', count: 1 })
  d.finish(3)
  d.finish(5)
  d.free = 200 * MB
  assert.deepEqual(await d.sync(), [4])
  assert.equal(d.follow().hold, undefined)
})

test('after a full disk nothing else starts until a day later or until there is room for the book', async () => {
  const d = await device()
  d.free = 100 * MB
  await d.sync()
  d.fail(3, true)
  d.books.push(book(4))
  assert.deepEqual(await d.sync(), [])
  assert.deepEqual(d.follow().hold, { reason: 'room', count: 2 })
  d.free = 109 * MB
  assert.deepEqual(await d.sync(), [])
  d.free = 110 * MB // grown by the size of the book
  assert.deepEqual(await d.sync(), [3])
  d.fail(3, true)
  d.time += 24 * HOUR
  assert.deepEqual(await d.sync(), [3, 4])
})

test('mobile data: blocked on cellular, and with data saving where the type is missing, unless allowed', () => {
  for (const [connection, blocked] of [
    [undefined, false],
    [{}, false],
    [{ type: 'unknown' }, false],
    [{ type: 'wifi' }, false],
    [{ type: 'cellular' }, true],
    [{ type: 'wifi', saveData: true }, false],
    [{ type: 'unknown', saveData: true }, true],
  ] as const) {
    browser(connection)
    assert.equal(mobileBlocked(), blocked, JSON.stringify(connection))
    storage.set('tsundoku.offline.followMobile', '1')
    assert.equal(mobileBlocked(), false)
    storage.clear()
  }
})

test('without Wi-Fi new volumes wait, running ones stop and stay wanted', async () => {
  const d = await device()
  d.blocked = true
  assert.deepEqual(await d.sync(), [])
  assert.deepEqual(d.follow().hold, { reason: 'wifi', count: 1 })
  d.blocked = false
  d.enqueued = []
  await d.app.networkChanged()
  assert.deepEqual(d.enqueued, [3])
  d.blocked = true
  await d.app.networkChanged()
  assert.equal(d.jobs.size, 0)
  assert.deepEqual(d.follow().known, [1, 2])
  d.blocked = false
  d.enqueued = []
  await d.app.networkChanged()
  assert.deepEqual(d.enqueued, [3])
})

test('a series that is gone is not followed any more; other failures keep it', async () => {
  const keep: (() => Response | Promise<Response>)[] = [
    () => json({ error: 'x' }, 500),
    () => new Response('<!doctype html>', { status: 404 }),
    () => new Response('<!doctype html>'),
    () => Promise.reject(new TypeError('offline')),
  ]
  for (const respond of keep) {
    const d = await device()
    d.respond = respond
    assert.deepEqual(await d.sync(), [])
    assert.equal(d.follows.length, 1)
    assert.equal(d.follow().checkedAt, undefined)
  }
  const d = await device()
  d.saved.add(1)
  d.respond = () => json({ error: 'not found' }, 404)
  await d.sync()
  assert.deepEqual(d.follows, [])
  assert.deepEqual([...d.saved], [1])
})

test('a lost session stops the run', async () => {
  const d = await device()
  await d.app.follow({ id: 6, title: 'Another' }, 7, [], [])
  d.respond = () => json({}, 401)
  await d.sync()
  assert.equal(d.asked.length, 1)
  assert.equal(d.follows.length, 2)
})

test('signing out or unfollowing during the request starts nothing', async () => {
  for (const meanwhile of ['sign-out', 'unfollow']) {
    const d = await device()
    d.respond = async () => {
      if (meanwhile === 'sign-out') {
        d.epoch++
        d.follows = []
      } else await d.app.unfollow(5)
      return json({ series: { title: 'A Series' }, books: d.books })
    }
    assert.deepEqual(await d.sync(), [], meanwhile)
    assert.deepEqual(d.follows, [], meanwhile)
  }
})

test('unfollowing stops the automatic downloads of the series only', async () => {
  const d = await device()
  await d.sync()
  d.jobs.set(9, { bookId: 9, seriesId: 5 })
  await d.app.unfollow(5)
  assert.deepEqual([...d.jobs.keys()], [9])
})

test('the follow of another user is ignored', async () => {
  const d = await device()
  d.enqueued = []
  await d.app.sync(8)
  assert.equal(d.asked.length, 0)
  assert.deepEqual(d.enqueued, [])
})

test('an unfollow can be taken back with the same record, but not after a sign-out or for another user', async () => {
  const w = await device()
  await w.sync()
  w.finish(3)
  const record = w.follow()
  await w.app.unfollow(5)
  assert.equal(w.follows.length, 0)
  await w.app.restoreFollow(record)
  assert.equal(w.follow(), record)
  assert.deepEqual(await w.sync(), [])

  await w.app.unfollow(5)
  w.epoch++
  await w.app.restoreFollow(record)
  assert.equal(w.follows.length, 0)

  const other = await device()
  const theirs = other.follow()
  await other.app.unfollow(5)
  await other.app.sync(8)
  await other.app.restoreFollow(theirs)
  assert.equal(other.follows.length, 0)
})
