// Run with: node --test src/components/boards/logic.test.ts
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { bookTarget, filterKind, isOneShot, moveEntry, patchShelfItems, refKey, refOf, volumeCaption } from './logic.ts'

const volume = (id: number, series_id: number | null, number: number | null = null) => ({ id, series_id, series_title: series_id === null ? null : 'Harbour Cats', title: 'Own title', number, library_id: 1, read: false })

test('a volume of a series is captioned with series and number and leads to the series page', () => {
  assert.equal(volumeCaption(volume(7, 2, 3)), 'Harbour Cats 3')
  assert.equal(volumeCaption(volume(7, 2, 3.5)), 'Harbour Cats 3.5')
  assert.equal(volumeCaption(volume(7, 2)), 'Own title')
  assert.equal(volumeCaption(volume(7, null, 3)), 'Own title')
  assert.equal(bookTarget(volume(7, 2, 3)), '/series/2?band=7')
  assert.equal(bookTarget(volume(7, null)), '/book/7')
})

test('the kind filter goes by the library of the item', () => {
  const libraries = [{ id: 1, kind: 'book' }, { id: 2, kind: 'manga' }]
  const items = [{ type: 'series' as const, series: { id: 1, library_id: 2 } }, { type: 'book' as const, book: { id: 1, library_id: 1 } }]
  assert.deepEqual(filterKind(items, 'all', libraries), items)
  assert.deepEqual(filterKind(items, 'manga', libraries), [items[0]])
  assert.deepEqual(filterKind(items, 'book', libraries), [items[1]])
  assert.deepEqual(filterKind(items, 'comic', libraries), [])
  assert.deepEqual(items.map((it) => refKey(refOf(it))), ['series:1', 'book:1'])
})

test('moving an entry up or down, not beyond the ends', () => {
  const list = [1, 2, 3]
  assert.deepEqual(moveEntry(list, 0, 1), [2, 1, 3])
  assert.deepEqual(moveEntry(list, 2, 0), [3, 1, 2])
  assert.equal(moveEntry(list, 0, -1), list)
  assert.equal(moveEntry(list, 2, 3), list)
  assert.equal(moveEntry(list, -1, 0), list)
  assert.deepEqual(list, [1, 2, 3])
})

test('one-shots', () => {
  const s = (status: string | null, total_volumes: number | null = null) => ({ title: 'The Salt!', status, total_volumes })
  const one = [{ title: 'the salt' }]
  assert.equal(isOneShot(s(null), one), true)
  assert.equal(isOneShot(s(null), [{ title: 'Volume 1' }]), false)
  assert.equal(isOneShot(s('ongoing', 1), one), false)
  assert.equal(isOneShot(s('ended'), [{ title: 'Volume 1' }]), true)
  assert.equal(isOneShot(s(null, 5), one), false)
  assert.equal(isOneShot(s('ended'), [...one, ...one]), false)
})

test('new reading state reaches single volumes on a board', () => {
  type Item = { type: 'book'; book: ReturnType<typeof volume> } | { type: 'series'; series: { id: number; read: boolean } }
  const items: Item[] = [
    { type: 'book', book: volume(1, 5, 1) },
    { type: 'book', book: volume(2, null) },
    { type: 'series', series: { id: 5, read: false } },
  ]
  const mark = <T,>(v: T): T => ({ ...v, read: true })
  const keep = (s: { id: number; read: boolean }) => s
  const flags = (list: Item[]) => list.map((it) => (it.type === 'book' ? it.book.read : it.series.read))
  // One book by id.
  assert.deepEqual(flags(patchShelfItems(items, new Set([2]), null, mark, keep)), [false, true, false])
  // The whole series: its bundle and its single volumes.
  assert.deepEqual(flags(patchShelfItems(items, null, 5, mark, (s: { id: number; read: boolean }) => (s.id === 5 ? mark(s) : s))), [true, false, true])
  assert.equal(patchShelfItems(items, new Set([99]), null, mark, keep), items)
})
