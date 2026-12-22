import assert from 'node:assert/strict'
import { test } from 'node:test'
import { applyOps, clip, newMarkId, sameMarks } from './merge.ts'
import type { Mark, QueuedMark } from './mark.ts'

const mark = (id: string, percent: number, extra: Partial<Mark> = {}): Mark => ({
  id, kind: 'note', locator: '1', percent, label: '', quote: '', text: id,
  created_at: '2026-01-01 10:00:00', updated_at: '2026-01-01 10:00:00', ...extra,
})
const put = (m: Mark): QueuedMark => ({ id: m.id, bookId: 1, op: 'put', mark: m, at: '' })
const del = (id: string): QueuedMark => ({ id, bookId: 1, op: 'delete', at: '' })

test('puts and deletes are applied in order and the result is sorted', () => {
  const server = [mark('a', 0.5), mark('b', 0.7)]
  const got = applyOps(server, [put(mark('c', 0.1)), del('b'), put(mark('d', 0.5, { created_at: '2025-01-01 00:00:00' }))])
  assert.deepEqual(got.map((m) => m.id), ['c', 'd', 'a'])
  assert.equal(server.length, 2)
})

test('a later change of the same mark wins', () => {
  assert.deepEqual(applyOps([], [put(mark('a', 0)), del('a')]), [])
  assert.equal(applyOps([], [del('a'), put(mark('a', 0))]).length, 1)
})

test('a changed mark keeps its creation time', () => {
  const [got] = applyOps([mark('a', 0)], [put(mark('a', 0, { text: 'new', created_at: '2027-01-01 00:00:00' }))])
  assert.equal(got.text, 'new')
  assert.equal(got.created_at, '2026-01-01 10:00:00')
})

test('keepNewer leaves out a put that is older than the listed mark', () => {
  const server = [mark('a', 0, { updated_at: '2026-02-01 00:00:00' })]
  const stale = put(mark('a', 0, { text: 'stale' }))
  assert.equal(applyOps(server, [stale], true)[0].text, 'a')
  assert.equal(applyOps(server, [stale])[0].text, 'stale')
})

test('sameMarks compares the contents', () => {
  assert.ok(sameMarks([mark('a', 0)], [mark('a', 0)]))
  assert.ok(!sameMarks([mark('a', 0)], [mark('a', 0, { text: 'x' })]))
  assert.ok(!sameMarks([], [mark('a', 0)]))
})

test('clip cuts by UTF-8 bytes between characters', () => {
  assert.equal(clip('abc', 3), 'abc')
  assert.equal(clip('ää', 3), 'ä')
  assert.equal(clip('a😀', 4), 'a')
})

test('newMarkId works without crypto.randomUUID', () => {
  const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
  assert.match(newMarkId(), uuid)
  // As on a plain http origin: an own property hides the inherited method.
  Object.defineProperty(crypto, 'randomUUID', { value: undefined, configurable: true })
  try {
    assert.match(newMarkId(), uuid)
  } finally {
    delete (crypto as { randomUUID?: unknown }).randomUUID
  }
})
