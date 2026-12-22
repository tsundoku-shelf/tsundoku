import assert from 'node:assert/strict'
import { test } from 'node:test'
import { markDate, marksBetween, marksByPage, pageOf, pageStart, withRemoved } from './match.ts'
import type { Mark } from './mark.ts'

const mark = (id: string, locator: string, percent = 0, more: Partial<Mark> = {}): Mark => ({
  id, kind: 'bookmark', locator, percent, label: '', quote: '', text: '', created_at: '2026-05-01 08:00:00', updated_at: '2026-05-01 08:00:00', ...more,
})

test('only whole page numbers are pages', () => {
  assert.equal(pageOf({ locator: '12' }), 12)
  assert.equal(pageOf({ locator: 'epubcfi(/6/4!/4/2)' }), 0)
  assert.equal(pageOf({ locator: '' }), 0)
})

test('a spread has the bookmarks of both of its pages', () => {
  const all = [mark('a', '3'), mark('b', '4'), mark('c', '5'), mark('d', 'x')]
  assert.deepEqual(marksBetween(all, 4, 5).map((m) => m.id), ['b', 'c'])
  assert.deepEqual(marksBetween(all, 1, 2), [])
})

test('marks are grouped by page', () => {
  const by = marksByPage([mark('a', '3'), mark('b', '3')], [mark('n', '3'), mark('o', '7'), mark('p', '7')])
  assert.deepEqual(by.get(3), { bookmarked: true, notes: ['n'] })
  assert.deepEqual(by.get(7), { bookmarked: false, notes: ['o', 'p'] })
  assert.equal(by.size, 2)
})

test('the progress of a page is the one at its start', () => {
  assert.equal(pageStart(1, 12), 0)
  assert.equal(pageStart(7, 12), 0.5)
  assert.equal(pageStart(1, 0), 0)
})

test('times of the server are UTC', () => {
  assert.equal(markDate('2026-05-01 08:15:00')?.toISOString(), '2026-05-01T08:15:00.000Z')
  assert.equal(markDate('nonsense'), null)
})

test('removed marks stay at their place until they are forgotten', () => {
  const [a, b, c] = [mark('a', '1', 0), mark('b', '5', 0.4), mark('c', '9', 0.8)]
  assert.deepEqual(withRemoved([a, c], [b]).map((r) => [r.mark.id, r.removed]), [['a', false], ['b', true], ['c', false]])
  // Undone: listed once.
  assert.deepEqual(withRemoved([a, b, c], [b]).map((r) => r.removed), [false, false, false])
})
