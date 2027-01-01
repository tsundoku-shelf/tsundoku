// Run with: node --test src/offline/removeRead.test.ts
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

type StoredPosition = { locator: string; percent: number; completed: boolean; updated_at: string }
type OfflineBook = { bookId: number; bytes: number; keepRead?: boolean }

type Deps = {
  online: () => boolean
  fetch: (url: string, init: RequestInit) => Promise<Response>
  books: () => Promise<OfflineBook[]>
  book: (id: number) => OfflineBook | undefined
  hasJob: (id: number) => boolean
  queuedPercent: (id: number) => Promise<number | undefined>
  hasQueuedMark: (id: number) => Promise<boolean>
  storedProgress: (id: number) => Promise<StoredPosition | null>
  storeProgress: (id: number, p: StoredPosition | null) => Promise<boolean>
  setKeepRead: (id: number, keep: boolean) => Promise<void>
  remove: (id: number) => Promise<void>
  refresh: () => Promise<void>
}
type Module = {
  createRemoveRead(deps: Deps): {
    tidy(): Promise<void>
    findRead(): Promise<OfflineBook[]>
    turnOn(read: OfflineBook[], keep: boolean): Promise<void>
    duringMark<T>(request: () => Promise<T>, changed: (result: T) => { read?: number[]; unread?: number[] }): Promise<T>
    answer(remove: boolean): Promise<void>
  }
  askedBooks(): number[]
  dropAsked(gone: (id: number) => boolean): void
  holdOpen(id: number): () => void
  removeReadOn(): boolean
  setRemoveRead(on: boolean): void
}

const storage = new Map<string, string>()
let settingReads = 0
Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: {
    getItem: (k: string) => (settingReads++, storage.get(k) ?? null),
    setItem: (k: string, v: string) => void storage.set(k, v),
    removeItem: (k: string) => void storage.delete(k),
  },
})
/** Replaces the browser's navigator; node has one with real Web Locks. */
const browser = (locks?: unknown) => Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { onLine: true, locks } })
browser()

// Not a literal: tsc would otherwise check the app code with the stricter resolution of the tests.
const path: string = './removeRead.ts'
const { createRemoveRead, holdOpen, askedBooks, dropAsked, removeReadOn, setRemoveRead } = (await import(path)) as Module

beforeEach(() => {
  browser()
  dropAsked(() => true)
  setRemoveRead(true)
})

const position = (percent: number): StoredPosition => ({ locator: 'x', percent, completed: percent >= 0.999, updated_at: '2026-01-01 00:00:00' })
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

/** A device with saved books and a server that has finished all of them unless told otherwise. */
function device(ids = [1], extra: Partial<OfflineBook> = {}) {
  const saved = new Map(ids.map((id) => [id, { bookId: id, bytes: 1, ...extra } as OfflineBook]))
  const w = {
    saved,
    server: new Map(ids.map((id) => [id, position(1)])),
    stored: new Map(ids.map((id) => [id, position(0.4)])),
    removed: [] as number[],
    asked: [] as { url: string; init: RequestInit }[],
    positions: new Map<number, number>(),
    marks: new Set<number>(),
    jobs: new Set<number>(),
    online: true,
    respond: undefined as undefined | ((id: number) => Response | Promise<Response>),
    deps: {} as Deps,
    tidy: () => Promise.resolve(),
    app: undefined as unknown as ReturnType<Module['createRemoveRead']>,
  }
  w.deps = {
    online: () => w.online,
    fetch: async (url, init) => {
      w.asked.push({ url, init })
      const id = Number(url.match(/books\/(\d+)\//)![1])
      return w.respond ? w.respond(id) : json(w.server.get(id) ?? null)
    },
    books: async () => [...w.saved.values()],
    book: (id) => w.saved.get(id),
    hasJob: (id) => w.jobs.has(id),
    queuedPercent: async (id) => w.positions.get(id),
    hasQueuedMark: async (id) => w.marks.has(id),
    storedProgress: async (id) => w.stored.get(id) ?? null,
    storeProgress: async (id, p) => (w.stored.set(id, p!), true),
    setKeepRead: async (id, keepRead) => void w.saved.set(id, { ...w.saved.get(id)!, keepRead }),
    remove: async (id) => {
      w.saved.delete(id)
      w.removed.push(id)
    },
    refresh: async () => {},
  }
  w.app = createRemoveRead(w.deps)
  w.tidy = w.app.tidy
  return w
}

test('a finished book is removed, also when the stored copy is behind', async () => {
  const d = device()
  await d.tidy()
  assert.deepEqual(d.removed, [1])
  // Past the service worker's copy.
  assert.equal(d.asked[0].url, '/api/v1/books/1/progress?fresh')
  assert.equal(d.asked[0].init.cache, 'no-store')
  assert.equal(d.stored.get(1)!.percent, 1)
})

test('an unfinished or unstarted book stays and gets the current progress', async () => {
  const d = device([1, 2])
  d.server.set(1, position(0.5))
  d.respond = (id) => json(id === 1 ? position(0.5) : null)
  await d.tidy()
  assert.deepEqual(d.removed, [])
  assert.equal(d.stored.get(1)!.percent, 0.5)
  assert.equal(d.stored.get(2), null)
})

test('without a clear answer the book stays', async () => {
  const answers: (() => Response | Promise<Response>)[] = [
    () => Promise.reject(new TypeError('offline')),
    () => json({ completed: true }, 500),
    () => json({ completed: true }, 404),
    () => new Response('<!doctype html>'),
    () => json({ error: 'nope' }),
  ]
  for (const respond of answers) {
    const d = device()
    d.respond = respond
    await d.tidy()
    assert.equal(d.asked.length, 1)
    assert.deepEqual(d.removed, [])
    assert.equal(d.stored.get(1)!.percent, 0.4)
  }
})

test('a lost session ends the sweep', async () => {
  const d = device([1, 2, 3, 4, 5, 6, 7, 8])
  d.respond = () => json({}, 401)
  await d.tidy()
  assert.equal(d.asked.length, 4)
  assert.deepEqual(d.removed, [])
})

test('a running job keeps the book until it is over', async () => {
  const d = device()
  d.jobs.add(1)
  await d.tidy()
  assert.deepEqual(d.removed, [])
  d.jobs.clear()
  await d.tidy()
  assert.deepEqual(d.removed, [1])
})

test('an unsent position or mark keeps the book until it was sent', async () => {
  for (const kind of ['position', 'mark']) {
    const d = device()
    if (kind === 'position') d.positions.set(1, 1)
    else d.marks.add(1)
    await d.tidy()
    assert.deepEqual(d.removed, [], kind)
    assert.equal(d.asked.length, 0, kind)
    d.positions.clear()
    d.marks.clear()
    await d.tidy()
    assert.deepEqual(d.removed, [1], kind)
  }
})

test('a position queued while the server was asked keeps the book', async () => {
  const d = device()
  d.respond = () => {
    d.positions.set(1, 0.1)
    return json(position(1))
  }
  await d.tidy()
  assert.equal(d.asked.length, 1)
  assert.deepEqual(d.removed, [])
  assert.equal(d.stored.get(1)!.percent, 0.4)
})

test('a book kept by choice stays until it was seen unfinished and is finished again', async () => {
  const d = device([1], { keepRead: true })
  await d.tidy()
  assert.deepEqual(d.removed, [])
  assert.equal(d.saved.get(1)!.keepRead, true)
  d.server.set(1, position(0.2))
  await d.tidy()
  assert.equal(d.saved.get(1)!.keepRead, false)
  assert.deepEqual(d.removed, [])
  d.server.set(1, position(1))
  await d.tidy()
  assert.deepEqual(d.removed, [1])
})

test('with the setting off or without a connection nothing is asked or done', async () => {
  const d = device()
  setRemoveRead(false)
  await d.tidy()
  setRemoveRead(true)
  d.online = false
  await d.tidy()
  assert.equal(d.asked.length, 0)
  assert.deepEqual(d.removed, [])
  d.online = true
  await d.tidy()
  assert.deepEqual(d.removed, [1])
})

test('turning the setting off while the server is asked keeps the book', async () => {
  const d = device()
  d.respond = () => {
    setRemoveRead(false)
    return json(position(1))
  }
  await d.tidy()
  assert.equal(d.asked.length, 1)
  assert.deepEqual(d.removed, [])
})

test('a request during a sweep causes one more, not a second one beside it', async () => {
  const d = device()
  let answer = () => {}
  d.respond = () => new Promise((resolve) => (answer = () => resolve(json(position(0.5)))))
  const first = d.tidy()
  await new Promise((r) => setTimeout(r, 10))
  void d.tidy()
  void d.tidy()
  assert.equal(d.asked.length, 1)
  d.respond = () => json(position(1))
  answer()
  await first
  assert.equal(d.asked.length, 2)
  assert.deepEqual(d.removed, [1])
})

test('without Web Locks an open book stays until every reader released it', async () => {
  const d = device()
  const a = holdOpen(1)
  const b = holdOpen(1)
  await d.tidy()
  a()
  a() // a second call must not release the other reader
  await d.tidy()
  assert.deepEqual(d.removed, [])
  b()
  await d.tidy()
  assert.deepEqual(d.removed, [1])
})

/** The part of the Web Locks API used here. */
function fakeLocks() {
  const held: { name: string; mode: string }[] = []
  const waiting: (() => void)[] = []
  const free = (name: string, mode: string) => held.every((h) => h.name !== name || (mode === 'shared' && h.mode === 'shared'))
  return {
    held,
    request(name: string, options: { mode?: string; ifAvailable?: boolean }, fn: (lock: object | null) => unknown) {
      const mode = options.mode ?? 'exclusive'
      return new Promise((resolve, reject) => {
        const grant = () => {
          const lock = { name, mode }
          held.push(lock)
          Promise.resolve(fn(lock))
            .finally(() => {
              held.splice(held.indexOf(lock), 1)
              waiting.splice(0).forEach((w) => w())
            })
            .then(resolve, reject)
        }
        const attempt = () => {
          if (free(name, mode)) grant()
          else if (options.ifAvailable) void Promise.resolve(fn(null)).then(resolve, reject)
          else waiting.push(attempt)
        }
        queueMicrotask(attempt)
      })
    },
  }
}
const settle = () => new Promise((r) => setTimeout(r, 10))

test('a reader in another tab keeps the book through its lock', async () => {
  const locks = fakeLocks()
  browser(locks)
  const d = device()
  let leave = () => {}
  void locks.request('tsundoku-reading-1', { mode: 'shared' }, () => new Promise<void>((r) => (leave = r)))
  await settle()
  await d.tidy()
  assert.equal(d.asked.length, 1)
  assert.deepEqual(d.removed, [])
  leave()
  await settle()
  await d.tidy()
  assert.deepEqual(d.removed, [1])
})

test('the reader takes a shared lock and gives it back, also when released before it was granted', async () => {
  const locks = fakeLocks()
  browser(locks)
  const release = holdOpen(1)
  await settle()
  assert.deepEqual(locks.held, [{ name: 'tsundoku-reading-1', mode: 'shared' }])
  release()
  await settle()
  assert.deepEqual(locks.held, [])

  holdOpen(1)()
  assert.deepEqual(locks.held, []) // not granted yet
  await settle()
  assert.deepEqual(locks.held, [])
  const d = device()
  await d.tidy()
  assert.deepEqual(d.removed, [1])
})

test('releasing a book or finishing a mark schedules a sweep', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const d = device()
  for (const end of [
    async () => holdOpen(1)(),
    () => d.app.duringMark(async () => {}, () => ({})),
    () => d.app.duringMark(() => Promise.reject(new Error('no')), () => ({})).catch(() => {}),
  ]) {
    await end()
    settingReads = 0
    t.mock.timers.tick(1499)
    assert.equal(settingReads, 0)
    t.mock.timers.tick(1)
    assert.ok(settingReads > 0)
    // Let that sweep finish: a request during it would only be noted.
    await new Promise((r) => setImmediate(r))
  }
})

test('turning on finds the read books: unsent position first, then the server, then the stored copy', async () => {
  const d = device([1, 2, 3, 4, 5])
  d.positions.set(1, 0.5) // read again here, though the server still says finished
  d.positions.set(2, 1)
  d.server.set(2, position(0.1))
  d.server.set(3, position(1))
  d.respond = (id) => (id >= 4 ? json({}, 500) : json(d.server.get(id)))
  d.stored.set(4, position(1))
  assert.deepEqual((await d.app.findRead()).map((b) => b.bookId), [2, 3, 4])

  d.online = false
  d.asked.length = 0
  d.stored.set(3, position(0.2))
  assert.deepEqual((await d.app.findRead()).map((b) => b.bookId), [2, 4])
  assert.equal(d.asked.length, 0)
})

test('"keep" marks the read books before the setting is on, and they stay', async () => {
  setRemoveRead(false)
  const d = device()
  const set = d.deps.setKeepRead
  d.deps.setKeepRead = async (id, keep) => {
    assert.equal(removeReadOn(), false)
    await set(id, keep)
  }
  await d.app.turnOn([d.saved.get(1)!], true)
  assert.equal(removeReadOn(), true)
  await d.tidy()
  assert.deepEqual(d.removed, [])
})

test('"remove" removes at once, also offline, but not an open book', async () => {
  setRemoveRead(false)
  const d = device([1, 2], { keepRead: true })
  d.online = false
  const release = holdOpen(2)
  await d.app.turnOn([...d.saved.values()], false)
  assert.equal(removeReadOn(), true)
  assert.deepEqual(d.removed, [1])
  assert.equal(d.saved.get(2)!.keepRead, false)
  release()
})

/** Marks books by hand the way the app does: the server has them once the request is answered. */
function mark(d: ReturnType<typeof device>, read: boolean, ids: number[]) {
  return d.app.duringMark(
    async () => ids.forEach((id) => d.server.set(id, position(read ? 1 : 0))),
    () => (read ? { read: ids } : { unread: ids }),
  )
}
/** Saved books that are not finished anywhere yet. */
function unread(ids = [1]) {
  const d = device(ids)
  ids.forEach((id) => d.server.set(id, position(0.5)))
  return d
}

test('marking a saved book as read asks, and it stays while unanswered', async () => {
  const d = unread([1, 2])
  await mark(d, true, [1, 99])
  assert.deepEqual(askedBooks(), [1]) // 99 is not saved here
  assert.equal(d.saved.get(1)!.keepRead, true)
  assert.equal(d.saved.has(99), false)
  await d.tidy()
  await d.tidy()
  assert.deepEqual(d.removed, [])
  assert.deepEqual(askedBooks(), [1])
})

test('with the setting off nothing is asked or kept', async () => {
  const d = unread()
  setRemoveRead(false)
  await mark(d, true, [1])
  assert.deepEqual(askedBooks(), [])
  assert.equal(d.saved.get(1)!.keepRead, undefined)
})

test('turning the setting off closes the question', async () => {
  const d = unread()
  await mark(d, true, [1])
  assert.deepEqual(askedBooks(), [1])
  setRemoveRead(false)
  assert.deepEqual(askedBooks(), [])
})

test('nothing is removed while the mark is on its way, though the server has it already', async () => {
  const d = device()
  let answer = () => {}
  const marked = d.app.duringMark(
    () => new Promise<void>((resolve) => (answer = resolve)),
    () => ({ read: [1] }),
  )
  await d.tidy()
  assert.deepEqual(d.removed, [])
  answer()
  await marked
  await d.tidy()
  assert.deepEqual(d.removed, [])
  assert.deepEqual(askedBooks(), [1])
})

test('a server answer from before the mark neither removes the book nor clears keepRead', async () => {
  for (const percent of [0.5, 1]) {
    const d = device([1], { keepRead: percent < 1 })
    let answer = () => {}
    d.respond = () => new Promise((resolve) => (answer = () => resolve(json(position(percent)))))
    const sweep = d.tidy()
    await settle()
    // Unfinished then marked as read, or finished then marked as unread.
    await mark(d, percent < 1, [1])
    d.respond = undefined
    const keepRead = d.saved.get(1)!.keepRead
    answer()
    await sweep
    assert.equal(d.saved.get(1)!.keepRead, keepRead)
    assert.deepEqual(d.removed, [])
    dropAsked(() => true)
  }
})

test('several marks make one question, without duplicates', async () => {
  const d = unread([1, 2, 3])
  await mark(d, true, [1, 2])
  await mark(d, true, [2, 3])
  assert.deepEqual(askedBooks(), [1, 2, 3])
})

test('"remove" removes the asked books, but not one that is open', async () => {
  const d = unread([1, 2, 3])
  await mark(d, true, [1, 2])
  const release = holdOpen(2)
  await d.app.answer(true)
  assert.deepEqual(d.removed, [1])
  assert.deepEqual(askedBooks(), [])
  assert.equal(d.saved.get(2)!.keepRead, false)
  release()
  await d.tidy()
  assert.deepEqual(d.removed, [1, 2])
})

test('"keep" closes the question and the book stays', async () => {
  const d = unread()
  await mark(d, true, [1])
  await d.app.answer(false)
  assert.deepEqual(askedBooks(), [])
  await d.tidy()
  assert.deepEqual(d.removed, [])
  assert.equal(d.saved.get(1)!.keepRead, true)
})

test('marking as unread drops the question; finishing by reading later removes the book', async () => {
  const d = unread([1, 2])
  await mark(d, true, [1, 2])
  await mark(d, false, [1])
  assert.deepEqual(askedBooks(), [2])
  await d.tidy()
  assert.equal(d.saved.get(1)!.keepRead, false)
  assert.deepEqual(d.removed, [])
  d.server.set(1, position(1))
  await d.tidy()
  assert.deepEqual(d.removed, [1])
})

test('a book that left the device leaves the question', async () => {
  const d = unread([1, 2])
  await mark(d, true, [1, 2])
  d.saved.delete(1)
  dropAsked((id) => !d.saved.has(id))
  assert.deepEqual(askedBooks(), [2])
})

test('a failed mark asks nothing and leaves keepRead alone', async () => {
  const d = unread([1, 2])
  d.saved.get(2)!.keepRead = true
  for (const id of [1, 2]) {
    await assert.rejects(d.app.duringMark(() => Promise.reject(new Error('refused')), () => ({ read: [id] })))
  }
  assert.deepEqual(askedBooks(), [])
  assert.equal(d.saved.get(1)!.keepRead, undefined)
  assert.equal(d.saved.get(2)!.keepRead, true)
  // The pause is over: a book finished by reading goes.
  d.server.set(1, position(1))
  await d.tidy()
  assert.deepEqual(d.removed, [1])
})
