import assert from 'node:assert/strict'
import { beforeEach, test } from 'node:test'
import { reloadOnceForStaleChunk } from './lazyWithReload.ts'

const store = new Map<string, string>()
;(globalThis as any).sessionStorage = {
  getItem: (k: string) => store.get(k) ?? null,
  setItem: (k: string, v: string) => void store.set(k, v),
}

beforeEach(() => store.clear())

test('reloads when there was no recent attempt', () => {
  let n = 0
  assert.equal(reloadOnceForStaleChunk(1_000_000, () => n++), true)
  assert.equal(n, 1)
})

test('does not reload again within the guard window', () => {
  let n = 0
  reloadOnceForStaleChunk(1_000_000, () => n++)
  assert.equal(reloadOnceForStaleChunk(1_005_000, () => n++), false)
  assert.equal(n, 1)
})

test('reloads again after the guard window', () => {
  let n = 0
  reloadOnceForStaleChunk(1_000_000, () => n++)
  assert.equal(reloadOnceForStaleChunk(1_100_000, () => n++), true)
  assert.equal(n, 2)
})
