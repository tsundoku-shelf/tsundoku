// Run with: node --test src/components/shelf/hideRead.test.ts
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { filterRead, isRead, readCounts } from './hideRead.ts'

const volume = (percent?: number) => ({ progress: percent === undefined ? null : { percent } })
const book = (percent?: number) => ({ type: 'book' as const, book: volume(percent) })
const series = (book_count: number, volume_progress?: number[]) => ({ type: 'series' as const, series: { book_count, volume_progress } })
const oneShot = (percent?: number) => ({ type: 'series' as const, series: { book_count: 1, one_shot: volume(percent) } })

test('standalone books', () => {
  assert.equal(isRead(book()), false)
  assert.equal(isRead(book(0.5)), false)
  assert.equal(isRead(book(0.999)), true)
  assert.equal(isRead(book(1)), true)
})

test('one-shots follow their volume', () => {
  assert.equal(isRead(oneShot()), false)
  assert.equal(isRead(oneShot(0.4)), false)
  assert.equal(isRead(oneShot(1)), true)
})

test('series are read when every volume at hand is', () => {
  assert.equal(isRead(series(3)), false)
  assert.equal(isRead(series(3, [1, 1, 0.5])), false)
  assert.equal(isRead(series(3, [1, 0, 1])), false)
  assert.equal(isRead(series(3, [1, 1, 1])), true)
  assert.deepEqual(readCounts({ book_count: 3, volume_progress: [1, 0.5, 0] }), { done: 1, total: 3 })
  assert.deepEqual(readCounts({ book_count: 3 }), { done: 0, total: 3 })
})

test('a series without volumes stays', () => {
  assert.equal(isRead(series(0)), false)
  assert.equal(isRead(series(0, [])), false)
})

test('the filter counts what it hides and does nothing when off', () => {
  const items = [book(1), book(), series(2, [1, 1]), series(2, [1, 0])]
  assert.deepEqual(filterRead(items, true), { shown: [items[1], items[3]], hidden: 2 })
  assert.deepEqual(filterRead(items, false), { shown: items, hidden: 0 })
  assert.deepEqual(filterRead(undefined, true), { shown: undefined, hidden: 0 })
})
