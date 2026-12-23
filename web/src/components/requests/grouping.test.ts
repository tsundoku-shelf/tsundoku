import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Hit } from '../../api/requests.ts'
import { authorKey, authorsOf, firstLast, fold, openVolumes, seriesOf } from './grouping.ts'

const hit = (key: string, over: Partial<Hit> = {}): Hit => ({
  key,
  media_type: 'book',
  provider: 'test',
  provider_id: key,
  title: key,
  author: '',
  authors: [],
  year: 0,
  volume: null,
  series: '',
  isbn: '',
  summary: '',
  cover: '',
  cover_url: '',
  cover_sig: '',
  editions: [],
  sources: [],
  in_library: false,
  requested: false,
  kind: 'book',
  volumes: 0,
  status: '',
  collection: false,
  series_id: null,
  refs: [],
  ...over,
})

const by = (key: string, ...authors: string[]) => hit(key, { authors })
const vol = (key: string, series: string, volume: number | null = null) => hit(key, { series, volume })
const keys = (hits: Hit[]) => hits.map((h) => h.key)

test('fold drops diacritics, case and surrounding space', () => {
  assert.equal(fold('  Émile ZÖLÁ '), 'emile zola')
  assert.equal(fold('Cafe\u0301'), fold('Café'))
  // Letters without a decomposition stay as they are.
  assert.equal(fold('Søren Łódź ß'), 'søren łodz ß')
  assert.equal(fold(''), '')
})

test('firstLast turns "Last, First" around', () => {
  assert.equal(firstLast('Rowling, J. K.'), 'J. K. Rowling')
  assert.equal(firstLast('Rowling,J. K.'), 'J. K. Rowling')
  assert.equal(firstLast('  J. K. Rowling '), 'J. K. Rowling')
  assert.equal(firstLast('Rowling,'), 'Rowling')
  assert.equal(firstLast(', Rowling'), ', Rowling')
  // Only the first comma counts, also before a suffix.
  assert.equal(firstLast('King, Martin Luther, Jr.'), 'Martin Luther, Jr. King')
  assert.equal(firstLast('Martin Luther King, Jr.'), 'Jr. Martin Luther King')
  assert.equal(firstLast(''), '')
})

test('authorKey is the surname plus the first initial', () => {
  for (const name of ['J.K. Rowling', 'J. K. Rowling', 'Rowling, J. K.', 'Joanne K. Rowling', 'JOANNE ROWLING']) {
    assert.equal(authorKey(name), 'rowling|j', name)
  }
  assert.equal(authorKey('Zoë Brontë'), authorKey('Bronte, Zoe'))
  assert.equal(authorKey('Ursula K. Le Guin'), 'guin|u')
  assert.equal(authorKey('Le Guin, Ursula K.'), 'guin|u')
})

test('authorKey of single, empty and unusual names', () => {
  assert.equal(authorKey('Homer'), 'homer')
  assert.equal(authorKey('尾田栄一郎'), '尾田栄一郎')
  assert.equal(authorKey(''), '')
  assert.equal(authorKey(' .,- '), '')
  // Punctuation separates words.
  assert.equal(authorKey("O'Brien"), 'brien|o')
  // Different people with the same surname and initial meet, and a suffix counts as the surname.
  assert.equal(authorKey('Jane Smith'), authorKey('John Smith'))
  assert.equal(authorKey('Kurt Vonnegut Jr.'), 'jr|k')
})

test('authorsOf needs two hits or a match of the query', () => {
  const hits = [by('a', 'Frank Herbert'), by('b', 'Herbert, Frank'), by('c', 'Émile Zola')]
  assert.deepEqual(
    authorsOf(hits, 'dune').map((a) => [a.key, a.name, keys(a.hits)]),
    [['herbert|f', 'Frank Herbert', ['a', 'b']]],
  )
  assert.deepEqual(
    authorsOf(hits, 'EMILE').map((a) => a.name),
    ['Frank Herbert', 'Émile Zola'],
  )
  // The query is compared with the shown name as a whole, so "Last, First" does not match.
  assert.deepEqual(
    authorsOf(hits, 'Zola, Emile').map((a) => a.name),
    ['Frank Herbert'],
  )
  // An empty query matches nobody.
  assert.deepEqual(
    authorsOf(hits, '  ').map((a) => a.name),
    ['Frank Herbert'],
  )
})

test('authorsOf shows the longest spelling, the first one on a tie', () => {
  assert.equal(authorsOf([by('a', 'J. Rowling'), by('b', 'Rowling, Joanne'), by('c', 'J.K. Rowling')], '')[0].name, 'Joanne Rowling')
  assert.equal(authorsOf([by('a', 'Jane Smith'), by('b', 'John Smith')], '')[0].name, 'Jane Smith')
})

test('authorsOf counts several authors, each once per hit', () => {
  const hits = [by('a', 'Terry Pratchett', 'Neil Gaiman'), by('b', 'Neil Gaiman', 'Gaiman, Neil', ''), by('c', 'Neil Gaiman', 'Terry Pratchett')]
  assert.deepEqual(
    authorsOf(hits, '').map((a) => [a.name, keys(a.hits)]),
    [
      ['Neil Gaiman', ['a', 'b', 'c']],
      ['Terry Pratchett', ['a', 'c']],
    ],
  )
})

test('authorsOf gives at most six, the most frequent first', () => {
  const names = ['Ann A', 'Bob B', 'Cem C', 'Dee D', 'Eve E', 'Fay F', 'Gus G']
  const hits = [...names, ...names].map((n, i) => by(String(i), n))
  hits.push(by('extra', 'Gus G'))
  assert.deepEqual(
    authorsOf(hits, '').map((a) => a.name),
    ['Gus G', 'Ann A', 'Bob B', 'Cem C', 'Dee D', 'Eve E'],
  )
})

test('authorsOf without hits or authors', () => {
  assert.deepEqual(authorsOf([], 'x'), [])
  assert.deepEqual(authorsOf([by('a'), hit('b', { authors: undefined }), hit('c', { author: 'Only Text' }), hit('d', { author: 'Only Text' })], 'only'), [])
})

test('seriesOf groups two or more volumes and orders them by number', () => {
  const books = [vol('d2', 'Dune', 2), vol('x', ''), vol('d1', 'DUNE', 1), vol('solo', 'Foundation', 1), vol('d3', 'Düne', 3)]
  const { series, rest } = seriesOf(books, new Set())
  assert.deepEqual(
    series.map((e) => [e.key, e.name, keys(e.hits)]),
    [['dune', 'Dune', ['d1', 'd2', 'd3']]],
  )
  assert.deepEqual(keys(rest), ['x', 'solo'])
  // The input keeps its order.
  assert.deepEqual(keys(books), ['d2', 'x', 'd1', 'solo', 'd3'])
})

test('seriesOf puts volumes without a number first, like volume 0', () => {
  const books = [vol('two', 'S', 2), vol('none', 'S'), vol('zero', 'S', 0), vol('half', 'S', 0.5), vol('none2', 'S'), vol('prequel', 'S', -1)]
  assert.deepEqual(keys(seriesOf(books, new Set()).series[0].hits), ['prequel', 'none', 'zero', 'none2', 'half', 'two'])
})

test('seriesOf keeps series in the order they first appear', () => {
  const books = [vol('b1', 'B'), vol('a1', 'A'), vol('a2', 'A'), vol('a3', 'A'), vol('b2', 'B')]
  assert.deepEqual(
    seriesOf(books, new Set()).series.map((e) => e.name),
    ['B', 'A'],
  )
})

test('seriesOf leaves covered series in the rest', () => {
  // The covered names have to be folded already.
  const books = [vol('a', 'Émile', 1), vol('b', 'Émile', 2)]
  assert.deepEqual(seriesOf(books, new Set(['emile'])), { series: [], rest: books })
  assert.equal(seriesOf(books, new Set(['Émile'])).series.length, 1)
})

test('seriesOf of nothing', () => {
  assert.deepEqual(seriesOf([], new Set()), { series: [], rest: [] })
})

test('openVolumes takes the first hit of each number', () => {
  const hits = [vol('none', 'S'), vol('zero', 'S', 0), vol('a', 'S', 1), vol('b', 'S', 1), vol('c', 'S', 2)]
  assert.deepEqual(keys(openVolumes(hits)), ['zero', 'a', 'c'])
})

test('openVolumes skips a volume of which any hit is taken', () => {
  const hits = [vol('a', 'S', 1), hit('b', { volume: 1, in_library: true }), vol('c', 'S', 2), hit('d', { volume: 2, requested: true }), vol('e', 'S', 3)]
  assert.deepEqual(keys(openVolumes(hits)), ['e'])
  assert.deepEqual(openVolumes([hit('x', { volume: 1, requested: true })]), [])
})
