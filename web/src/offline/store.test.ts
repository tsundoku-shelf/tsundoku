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
type Job = Info & { bookId: number; state: 'queued' | 'running' | 'failed' }
type Store = {
  enqueueDownloads(books: { id: number; title: string; series_title: string | null; number: number | null }[], userId: number): void
  retryDownload(job: Job): void
  offlineJobs(): Record<number, Job>
}
// Not a literal: tsc would otherwise check the app code with the stricter resolution of the tests.
const path: string = './store.ts'
const { enqueueDownloads, retryDownload, offlineJobs } = (await import(path)) as Store

// Every download fails; IndexedDB does not exist here, which the store tolerates.
globalThis.fetch = () => Promise.reject(new TypeError('offline'))
Object.defineProperty(globalThis, 'caches', { value: { open: async () => ({ keys: async () => [], match: async () => undefined, put: async () => {}, delete: async () => true }) } })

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
