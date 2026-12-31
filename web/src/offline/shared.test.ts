import assert from 'node:assert/strict'
import { test } from 'node:test'
import { belongsToBook, isOutdated, marker, narrationAudioUrl, narrationIndexUrl, offlineKind } from './shared.ts'

test('a copy is outdated only when the size of the file changed', () => {
  assert.equal(isOutdated(marker({ size_bytes: 10 }), { size_bytes: 10 }), false)
  assert.equal(isOutdated(marker({ size_bytes: 10 }), { size_bytes: 11 }), true)
})

test('markers stored as "size:pages" still match by size', () => {
  assert.equal(isOutdated('10:0', { size_bytes: 10 }), false)
  assert.equal(isOutdated('10:320', { size_bytes: 10 }), false)
  assert.equal(isOutdated('10:320', { size_bytes: 12 }), true)
  assert.equal(isOutdated('10:320', {}), false)
})

test('the narration is not answered by the service worker but belongs to the book', () => {
  for (const pathname of [`${narrationIndexUrl(3)}`, narrationAudioUrl(3), '/api/v1/books/3/narration']) assert.equal(offlineKind({ pathname, search: '' }), null)
  assert.equal(belongsToBook({ pathname: narrationAudioUrl(3), search: '?part=1' }, 3), true)
})
