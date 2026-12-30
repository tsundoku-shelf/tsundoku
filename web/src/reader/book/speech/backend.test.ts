import assert from 'node:assert/strict'
import { test } from 'node:test'
import { voicesFor, webSpeech, type Voice } from './backend.ts'

const voice = (id: string, lang: string, local = false, isDefault = false): Voice => ({ id, name: id, lang, local, isDefault })

test('only voices of the language: on the device first, then the browser region, then default', () => {
  const list = [voice('en', 'en-US', true), voice('net', 'de-DE'), voice('def', 'de-DE', false, true), voice('local', 'de-CH', true), voice('at', 'de_AT')]
  assert.deepEqual(voicesFor(list, 'de', 'de-AT').map((v) => v.id), ['local', 'at', 'def', 'net'])
  assert.deepEqual(voicesFor(list, 'fr-FR', 'de-AT'), [])
})

test('without speech synthesis there is nothing to offer', () => {
  assert.equal(webSpeech({}).available(), false)
})
