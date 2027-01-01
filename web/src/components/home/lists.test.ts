// Run with: node --test src/components/home/lists.test.ts
import { QueryClient, QueryObserver } from '@tanstack/react-query'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { applyHomeLists, cancelHomeLists, mapHomeData, refetchRead } from './lists.ts'

const book = (id: number, percent?: number, series_id: number | null = null) => ({
  id,
  series_id,
  ...(percent === undefined ? {} : { progress: { percent, updated_at: 'then' } }),
})
type Book = ReturnType<typeof book>
const to = (percent: number) => () => ({ percent, updated_at: 'now' })
const is = (id: number) => (b: { id: number }) => b.id === id
const percents = (qc: QueryClient, key: unknown[]) => qc.getQueryData<Book[]>(key)?.map((b) => b.progress?.percent)

function client() {
  const qc = new QueryClient()
  qc.setQueryData(['books', 'continue'], [book(1, 0.4), book(2, 0.5)])
  qc.setQueryData(['books', 'recent'], [book(3), book(1, 0.4)])
  qc.setQueryData(['books', 'by-author'], { author: { id: 9 }, items: [book(1, 0.4)] })
  qc.setQueryData(['books', 'next'], null)
  qc.setQueryData(['spotlight', 7], { book: book(1, 0.4), series: null })
  return qc
}

test('mapHomeData keeps the data if no book changes', () => {
  for (const data of [[book(1)], { items: [book(1)] }, { book: book(1) }, null, undefined]) {
    assert.equal(mapHomeData(data, (b) => b), data)
  }
})

test('a toggle flips the book in every home list, in place, and the undo puts the old percentage back', () => {
  const qc = client()
  const others = qc.getQueryData<Book[]>(['books', 'continue'])![1]
  const undo = applyHomeLists(qc, is(1), to(1))
  assert.deepEqual(percents(qc, ['books', 'continue']), [1, 0.5])
  assert.deepEqual(percents(qc, ['books', 'recent']), [undefined, 1])
  assert.equal(qc.getQueryData<{ items: Book[] }>(['books', 'by-author'])!.items[0].progress?.percent, 1)
  assert.equal(qc.getQueryData<{ book: Book }>(['spotlight', 7])!.book.progress?.percent, 1)
  assert.equal(qc.getQueryData<Book[]>(['books', 'continue'])![1], others)
  undo()
  assert.deepEqual(percents(qc, ['books', 'continue']), [0.4, 0.5])
  assert.equal(qc.getQueryData<{ book: Book }>(['spotlight', 7])!.book.progress?.percent, 0.4)
})

test('the undo of a failed toggle leaves other and later toggles alone', () => {
  const qc = client()
  const first = applyHomeLists(qc, is(1), to(1))
  applyHomeLists(qc, is(2), to(1))
  first()
  assert.deepEqual(percents(qc, ['books', 'continue']), [0.4, 1])
  const again = applyHomeLists(qc, is(1), to(1))
  applyHomeLists(qc, is(1), to(0))
  again()
  assert.deepEqual(percents(qc, ['books', 'continue']), [0, 1])
})

test('a series matches by series_id', () => {
  const qc = new QueryClient()
  qc.setQueryData(['books', 'recent'], [book(1, 0, 5), book(2, 0, 6)])
  applyHomeLists(qc, (b) => b.series_id === 5, to(1))
  assert.deepEqual(percents(qc, ['books', 'recent']), [1, 0])
})

test('running refetches are cancelled, first loads go on', async () => {
  const qc = client()
  let answer: (books: Book[]) => void = () => {}
  const slow = () => new Promise<Book[]>((resolve) => (answer = resolve))
  const refetch = qc.fetchQuery({ queryKey: ['books', 'continue'], queryFn: slow }).catch(() => undefined)
  const answerRefetch = answer
  const first = qc.fetchQuery({ queryKey: ['books', 'new-volumes'], queryFn: slow })
  await cancelHomeLists(qc)
  applyHomeLists(qc, is(1), to(1))
  answerRefetch([book(1, 0.4)])
  answer([book(4)])
  await Promise.all([refetch, first])
  assert.deepEqual(percents(qc, ['books', 'continue']), [1, 0.5])
  assert.deepEqual(qc.getQueryData(['books', 'new-volumes']), [book(4)])
})

test('a held refetchRead leaves the shown home lists and marks them stale; the rest is refetched', async () => {
  const qc = new QueryClient()
  const fetched: string[] = []
  const stop = [['books', 'recent'], ['spotlight', 7], ['series', 1]].map((queryKey) => {
    qc.setQueryData(queryKey, [])
    const queryFn = async () => (fetched.push(String(queryKey[0])), [])
    return new QueryObserver(qc, { queryKey, queryFn, staleTime: Infinity }).subscribe(() => {})
  })
  refetchRead(qc, true)
  await new Promise((resolve) => setTimeout(resolve))
  assert.deepEqual(fetched, ['series'])
  assert.equal(qc.getQueryState(['books', 'recent'])?.isInvalidated, true)
  assert.equal(qc.getQueryState(['spotlight', 7])?.isInvalidated, true)
  refetchRead(qc)
  await new Promise((resolve) => setTimeout(resolve))
  assert.deepEqual(fetched.sort(), ['books', 'series', 'series', 'spotlight'])
  stop.forEach((fn) => fn())
  qc.clear()
})
