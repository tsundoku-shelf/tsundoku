// Run with: node --test src/components/missing/list.test.ts
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { sortSeries, volumeRanges } from './list.ts'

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
