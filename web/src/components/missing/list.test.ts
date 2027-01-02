// Run with: node --test src/components/missing/list.test.ts
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { MAX_CELLS, skippedNumbers, sortSeries, stripCells, volumeRanges } from './list.ts'

const cases: [number[], string][] = [
  // [numbers, expected]
  [[], ''],
  [[3], '3'],
  [[3, 5, 6, 7, 12], '3, 5–7, 12'],
  [[1, 2], '1–2'],
  [[7, 5, 6], '5–7'],
  // Only consecutive whole numbers join.
  [[1, 1.5, 2], '1, 1.5, 2'],
  [[1.5, 2.5], '1.5, 2.5'],
  [[10.5, 11, 12], '10.5, 11–12'],
]

for (const [numbers, expected] of cases) {
  test(`ranges of ${JSON.stringify(numbers)}`, () => {
    assert.equal(volumeRanges(numbers), expected)
  })
}

test('sorting by the number of missing volumes breaks ties by title', () => {
  const s = (title: string, n: number) => ({ title, missing: Array.from({ length: n }, (_, i) => i + 1) })
  const items = [s('Ärger', 2), s('Zebra', 1), s('Anton', 2)]
  const titles = (sort: 'title' | 'most' | 'almost') => sortSeries(items, sort, 'de').map((x) => x.title)
  assert.deepEqual(titles('title'), ['Ärger', 'Zebra', 'Anton'])
  assert.deepEqual(titles('most'), ['Anton', 'Ärger', 'Zebra'])
  assert.deepEqual(titles('almost'), ['Zebra', 'Anton', 'Ärger'])
})

test('series with nothing missing (only requested volumes) come last in almost complete', () => {
  const s = (title: string, n: number) => ({ title, missing: Array.from({ length: n }, (_, i) => i + 1) })
  const items = [s('Berta', 0), s('Cäsar', 3), s('Anton', 0), s('Dora', 1)]
  assert.deepEqual(sortSeries(items, 'almost', 'de').map((x) => x.title), ['Dora', 'Cäsar', 'Anton', 'Berta'])
  assert.deepEqual(sortSeries(items, 'most', 'de').map((x) => x.title), ['Cäsar', 'Dora', 'Anton', 'Berta'])
})

const range = (a: number, b: number) => Array.from({ length: b - a + 1 }, (_, i) => a + i)

const skips: [string, number[], number[], number[]][] = [
  // [name, shelf, requested, expected]
  ['no gap', [1, 2, 3], [], []],
  ['one gap', [1, 2, 3, 5, 6], [], [4]],
  ['a requested volume is no gap', [1, 2, 5], [3], [4]],
  ['nothing before the first owned one', [7, 8, 10], [], [9]],
  ['five are still shown', [...range(1, 6), 12], [], [7, 8, 9, 10, 11]],
  ['six are too many', [...range(1, 7), 14], [], []],
  ['not fewer than the owned ones', [1, 4], [], []],
  ['chapter numbers', [100, 200, 300], [], []],
  ['one volume', [5], [], []],
  ['empty shelf', [], [2], []],
]

for (const [name, shelf, requested, expected] of skips) {
  test(`skipped numbers: ${name}`, () => {
    assert.deepEqual(skippedNumbers(shelf, requested), expected)
  })
}

test('the strip has one cell per whole number, in order', () => {
  assert.deepEqual(stripCells({ shelf: [1, 2], missing: [4, 2.5], requested: [3] }), ['shelf', 'shelf', 'requested', 'missing'])
  assert.deepEqual(stripCells({ shelf: [1, 3], skipped: [2] }), ['shelf', 'skipped', 'shelf'])
  assert.deepEqual(stripCells({ shelf: [] }), [])
})

test('a long strip is merged and the most important state wins', () => {
  assert.equal(stripCells({ shelf: range(1, MAX_CELLS) }).length, MAX_CELLS)
  const cells = stripCells({ shelf: range(1, 236), missing: [237, 2], requested: [238, 239, 1], skipped: [240] })
  assert.equal(cells.length, MAX_CELLS)
  assert.equal(cells[0], 'missing') // 1 requested, 2 missing
  assert.equal(cells[1], 'shelf')
  assert.deepEqual(cells.slice(-2), ['missing', 'requested']) // 237+238, 239+240
})
