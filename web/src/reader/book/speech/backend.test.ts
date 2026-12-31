import assert from 'node:assert/strict'
import { test } from 'node:test'
import { DEVICE_VOICE, voicesFor, webSpeech, withDeviceDefault, type Voice } from './backend.ts'

const voice = (id: string, lang: string, local = false, isDefault = false): Voice => ({ id, name: id, lang, local, isDefault })

test('only voices of the language: on the device first, then the browser region, then default', () => {
  const list = [voice('en', 'en-US', true), voice('net', 'de-DE'), voice('def', 'de-DE', false, true), voice('local', 'de-CH', true), voice('at', 'de_AT')]
  assert.deepEqual(voicesFor(list, 'de', 'de-AT').map((v) => v.id), ['local', 'at', 'def', 'net'])
  assert.deepEqual(voicesFor(list, 'fr-FR', 'de-AT'), [])
})

test('server voices come first, in their order, for the languages they speak', () => {
  const server = (id: string, ...langs: string[]): Voice => ({ ...voice(id, langs[0]), server: langs })
  const list = [voice('local', 'de-DE', true), server('server:b', 'de'), server('server:a', 'en', 'de'), server('server:c', 'fr')]
  assert.deepEqual(voicesFor(list, 'de-AT', 'de-DE').map((v) => v.id), ['server:b', 'server:a', 'local'])
  assert.deepEqual(voicesFor(list, 'en', 'de-DE').map((v) => v.id), ['server:a'])
})

test('without speech synthesis there is nothing to offer', () => {
  assert.equal(webSpeech({}).available(), false)
})

test('without a listed voice of the device its default is offered beside those of the server', () => {
  const server: Voice = { ...voice('server:a', 'de'), server: ['de'] }
  assert.deepEqual(withDeviceDefault([server], 'de').map((v) => v.id), ['server:a', DEVICE_VOICE])
  const both = [server, voice('d', 'de-DE', true)]
  assert.equal(withDeviceDefault(both, 'de'), both)
  assert.deepEqual(withDeviceDefault([], 'de'), [])
})

test('the default of the device speaks with the language only', () => {
  const said: { lang?: string; voice?: unknown }[] = []
  class Utterance {
    lang?: string
    voice?: unknown
  }
  const scope = { speechSynthesis: { getVoices: () => [], speak: (u: Utterance) => said.push(u), cancel() {} }, SpeechSynthesisUtterance: Utterance }
  webSpeech(scope as unknown as Parameters<typeof webSpeech>[0]).speak('Hallo.', { lang: 'de', voice: DEVICE_VOICE, rate: 1, onStart() {}, onBoundary() {}, onEnd() {}, onError() {} })
  assert.deepEqual([said[0].lang, said[0].voice], ['de', undefined])
})
