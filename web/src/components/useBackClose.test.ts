// Run with: node --test src/components/useBackClose.test.ts
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { JSDOM } from 'jsdom'

const dom = new JSDOM('<!doctype html><body></body>', { url: 'http://localhost/' })
const g = globalThis as Record<string, unknown>
g.window = dom.window
g.history = dom.window.history
g.location = dom.window.location
// Must be imported after the globals exist: the module patches history at load time.
const { register, release } = await import('./useBackClose.ts')

const settle = () => new Promise((r) => setTimeout(r, 80))
const state = () => dom.window.history.state as { n?: string; tsundokuPopup?: unknown; tsundokuPopupId?: unknown } | null
const hasMarker = () => state()?.tsundokuPopup !== undefined || state()?.tsundokuPopupId !== undefined

/** A base entry followed by a "page" entry, like the router would have. */
function setup(name: string) {
  history.pushState({ n: `${name}-base` }, '', `/${name}`)
  history.pushState({ n: `${name}-page` }, '', `/${name}/page`)
}

test('replace inside a popup, then close: a single Back leaves the page', async () => {
  setup('a')
  const entry = register(() => {})
  assert.equal(state()?.tsundokuPopup, 1)
  history.replaceState({ n: 'a-merged' }, '', '/a/merged')
  release(entry)
  await settle()
  assert.equal(location.pathname, '/a/merged')
  assert.equal(state()?.n, 'a-merged')
  assert.equal(hasMarker(), false)
  history.back()
  await settle()
  assert.equal(state()?.n, 'a-base')
})

test('plain close without navigation takes the popup entry back', async () => {
  setup('b')
  const entry = register(() => {})
  release(entry)
  await settle()
  assert.equal(location.pathname, '/b/page')
  assert.equal(state()?.n, 'b-page')
  assert.equal(hasMarker(), false)
  history.back()
  await settle()
  assert.equal(state()?.n, 'b-base')
})

test('replace while the popup stays open does nothing extra', async () => {
  setup('c')
  const entry = register(() => {})
  history.replaceState({ n: 'c-search' }, '', '/c/page?q=1')
  await settle()
  assert.equal(location.search, '?q=1')
  assert.equal(state()?.n, 'c-search')
  // Still on the replaced popup entry; nothing went back.
  release(entry)
  await settle()
  // Cleanup path: popup released afterwards behaves like the merge case.
  assert.equal(location.search, '?q=1')
  assert.equal(hasMarker(), false)
  history.back()
  await settle()
  assert.equal(state()?.n, 'c-base')
})

test('nested popup still open keeps its marker on the landing entry', async () => {
  setup('d')
  const outer = register(() => {})
  const inner = register(() => {})
  assert.equal(state()?.tsundokuPopup, 2)
  history.replaceState({ n: 'd-merged' }, '', '/d/merged')
  release(inner)
  await settle()
  assert.equal(location.pathname, '/d/merged')
  assert.equal(state()?.n, 'd-merged')
  assert.equal(state()?.tsundokuPopup, 1)
  release(outer)
  await settle()
  // Known limitation: the merged entry doubled as the outer popup's entry and is taken back with it.
  assert.equal(hasMarker(), false)
  assert.equal(state()?.n, 'd-page')
})

test('a popup opened in the tick that closes two nested ones: Back closes only that popup', async () => {
  setup('e')
  const closed: string[] = []
  const sheet = register(() => closed.push('sheet'))
  const search = register(() => closed.push('search'))
  const compare = register(() => closed.push('compare'))
  release(compare)
  release(search)
  register(() => closed.push('progress'))
  await settle()
  assert.equal(state()?.tsundokuPopup, 2)
  history.back()
  await settle()
  assert.deepEqual(closed, ['progress'])
  assert.equal(state()?.tsundokuPopup, 1)
  history.back()
  await settle()
  assert.deepEqual(closed, ['progress', 'sheet'])
  assert.equal(state()?.n, 'e-page')
  release(sheet)
  history.back()
  await settle()
  assert.equal(state()?.n, 'e-base')
})
