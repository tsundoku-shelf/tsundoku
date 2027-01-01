// Run with: node --test src/offline/groups.test.ts
import assert from 'node:assert/strict'
import { test } from 'node:test'

type Book = { bookId: number; title: string; series: string | null; number: number | null; seriesId?: number }
type Follow = { seriesId: number; title: string; hold?: { reason: 'wifi'; count: number } }
type Group = { seriesId: number | null; title: string; books: Book[]; follow?: Follow }
type Module = { groupBooks(books: Book[], follows: Follow[], locale: string): { series: Group[]; singles: Book[] } }

// Not a literal: tsc would otherwise check the app code with the stricter resolution of the tests.
const path: string = './groups.ts'
const { groupBooks } = (await import(path)) as Module

const book = (bookId: number, series: string | null, number: number | null, seriesId?: number): Book => ({ bookId, title: `Book ${bookId}`, series, number, seriesId })
const shape = (groups: Group[]) => groups.map((g) => [g.title, g.seriesId, g.books.map((b) => b.bookId)])

test('series alphabetically in the locale, volumes by number, books without series last', () => {
  const { series, singles } = groupBooks(
    [book(1, 'Zorro', 1, 3), book(2, 'Ärger', 10, 2), book(3, null, null), book(4, 'Ärger', 2, 2), book(5, 'Ärger', null, 2), book(6, 'Berg', 1, 1)],
    [],
    'de',
  )
  assert.deepEqual(shape(series), [
    ['Ärger', 2, [4, 2, 5]],
    ['Berg', 1, [6]],
    ['Zorro', 3, [1]],
  ])
  assert.deepEqual(singles.map((b) => b.bookId), [3])
})

test('two series of the same title stay apart', () => {
  const { series } = groupBooks([book(1, 'Twins', 1, 1), book(2, 'Twins', 1, 2)], [], 'en')
  assert.deepEqual(series.map((g) => g.seriesId), [1, 2])
})

test('older books without a series ID join the series or the follow of the same title, else group by title', () => {
  const { series } = groupBooks(
    [book(1, 'Saved', 1), book(2, 'Saved', 2, 1), book(3, 'Followed', 1), book(4, 'Alone', 2), book(5, 'Alone', 1)],
    [{ seriesId: 9, title: 'Followed' }],
    'en',
  )
  assert.deepEqual(shape(series), [
    ['Alone', null, [5, 4]],
    ['Followed', 9, [3]],
    ['Saved', 1, [1, 2]],
  ])
  assert.equal(series[1].follow?.seriesId, 9)
})

test('a renamed series keeps its older books, under the title of the follow', () => {
  const { series } = groupBooks([book(1, 'Old name', 1), book(2, 'Old name', 2, 1)], [{ seriesId: 1, title: 'New name' }], 'en')
  assert.deepEqual(shape(series), [['New name', 1, [1, 2]]])
})

test('a followed series without saved books appears only while it is held', () => {
  const { series } = groupBooks([], [{ seriesId: 1, title: 'Quiet' }, { seriesId: 2, title: 'Held', hold: { reason: 'wifi', count: 1 } }], 'en')
  assert.deepEqual(shape(series), [['Held', 2, []]])
})
