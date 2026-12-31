import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fetchIndex, partOf, planParts, saveNarration, type NarrationIndex } from '../../../offline/narration.ts'
import { narrationAudioUrl, narrationIndexUrl } from '../../../offline/shared.ts'
import { combine, voicesFor, type SpeakOptions, type SpeechBackend, type Voice } from './backend.ts'
import { openStored, sentenceKey, storedSpeech, withNarration, type Stored } from './stored.ts'

test('the key of a sentence is the same as on the server', async () => {
  assert.equal(await sentenceKey('de-AT', 'Grüße aus Wien.'), '5445b161dd35cf21841e651770d3fdd5')
  assert.equal(await sentenceKey('DE', ' Grüße aus Wien. '), '5445b161dd35cf21841e651770d3fdd5')
})

test('parts are cut between sentences', () => {
  const sentences: NarrationIndex['sentences'] = [['a', 0, 4], ['b', 4, 4], ['c', 8, 4], ['d', 12, 20], ['e', 32, 2]]
  assert.deepEqual(planParts(sentences, 10), [0, 8, 12, 32])
  assert.deepEqual(planParts([], 10), [0])
  assert.deepEqual([0, 7, 8, 11, 12, 31, 32, 99].map((at) => partOf([0, 8, 12, 32], at)), [0, 0, 1, 1, 2, 2, 3, 3])
})

const memory = () => {
  const map = new Map<string, Response>()
  return {
    map,
    put: async (url: RequestInfo | URL, res: Response) => void map.set(String(url), res),
    match: async (url: RequestInfo | URL) => map.get(String(url))?.clone(),
  }
}

/** A server with the audio "aaaabbbbcccc". */
async function server(change: { status?: number; etag?: string } = {}) {
  const audio = new TextEncoder().encode('aaaabbbbcccc')
  const index: NarrationIndex = {
    version: 'v1',
    voice: 'anna',
    voice_name: 'Anna',
    langs: ['de', 'en'],
    bytes: audio.length,
    sentences: [
      [await sentenceKey('de', 'Eins.'), 0, 4],
      [await sentenceKey('de', 'Zwei.'), 4, 4],
      [await sentenceKey('en', 'Three.'), 8, 4],
    ],
  }
  const ranges: string[] = []
  const get = async (url: string, init: RequestInit) => {
    if (url === narrationIndexUrl(7)) return Response.json(index)
    assert.equal(url, narrationAudioUrl(7))
    const headers = init.headers as Record<string, string>
    ranges.push(headers.Range)
    assert.equal(headers['If-Range'], '"v1"')
    const [, a, b] = /bytes=(\d+)-(\d+)/.exec(headers.Range)!
    return new Response(audio.slice(Number(a), Number(b) + 1), { status: change.status ?? 206, headers: { ETag: change.etag ?? '"v1"' } })
  }
  return { index, get, ranges }
}

test('a saved narration is looked up sentence by sentence', async () => {
  const cache = memory()
  const { get, ranges } = await server()
  const signal = new AbortController().signal
  const index = (await fetchIndex(7, get, signal))!
  const saved: number[] = []
  await saveNarration(7, index, { fetch: get, cache }, signal, (n) => saved.push(n))
  assert.deepEqual(ranges, ['bytes=0-11'])
  assert.deepEqual(saved, [12])
  const stored = (await openStored(7, cache))!
  assert.equal(await (await stored.get('Zwei.', 'de-DE'))!.text(), 'bbbb')
  assert.equal((await stored.get('Zwei.', 'de'))!.type, 'audio/mpeg')
  assert.equal(await stored.get('Vier.', 'de'), null)
  assert.equal(await openStored(8, cache), null)
})

test('lookup works on both sides of a part border', async () => {
  const cache = memory()
  const { index } = await server()
  await cache.put(narrationIndexUrl(7), Response.json({ ...index, parts: [0, 8] }))
  for (const [n, text] of ['aaaabbbb', 'cccc'].entries())
    await cache.put(`${narrationAudioUrl(7)}?part=${n}`, new Response(text, { headers: { 'X-Narration-Version': 'v1' } }))
  const stored = (await openStored(7, cache))!
  assert.equal(await (await stored.get('Zwei.', 'de'))!.text(), 'bbbb')
  assert.equal(await (await stored.get('Three.', 'en'))!.text(), 'cccc')
  // A part of another version is not used.
  await cache.put(`${narrationAudioUrl(7)}?part=1`, new Response('xxxx', { headers: { 'X-Narration-Version': 'v2' } }))
  assert.equal(await stored.get('Three.', 'en'), null)
})

test('a part of another version or without a range fails the download', async () => {
  for (const change of [{ status: 200 }, { etag: '"v2"' }]) {
    const cache = memory()
    const { index, get } = await server(change)
    await assert.rejects(saveNarration(7, index, { fetch: get, cache }, new AbortController().signal, () => {}))
    assert.equal(cache.map.size, 0)
  }
})

const stored: Stored = { voice: 'anna', voiceName: 'Anna', langs: ['de', 'en'], get: async (text) => (text === 'da' ? new Blob(['audio']) : null) }

test('what the narration lacks is asked for, or said to be missing', async () => {
  let online = true
  const asked: string[] = []
  let answer: () => Promise<Blob> = async () => new Blob(['server'])
  const speech = storedSpeech({ stored: () => stored, online: () => online, reachable: () => online, speech: (text) => (asked.push(text), answer()) })
  const signal = new AbortController().signal
  const ask = async (text: string, voice = 'anna') => (await speech(text, voice, 'de', signal)).text()
  assert.equal(await ask('da'), 'audio')
  assert.equal(await ask('neu'), 'server')
  assert.equal(await ask('da', 'ben'), 'server')
  assert.deepEqual(asked, ['neu', 'da'])
  answer = async () => Promise.reject(new TypeError('network'))
  await assert.rejects(ask('neu'), { missing: true })
  answer = async () => Promise.reject(Object.assign(new Error('busy'), { status: 429 }))
  await assert.rejects(ask('neu'), { status: 429 })
  online = false
  await assert.rejects(ask('neu'), { missing: true })
  await assert.rejects(ask('da', 'ben'), { missing: true })
  assert.equal(await ask('da'), 'audio')
})

test('offline the voices are those of the device and of the narration', () => {
  const device: Voice[] = [{ id: 'd', name: 'D', lang: 'de-DE', local: true, isDefault: true }]
  assert.deepEqual(voicesFor(withNarration(device, stored), 'de', 'de-DE').map((v) => v.id), ['server:anna', 'd'])
  assert.deepEqual(voicesFor(withNarration(device, stored), 'en', 'de-DE').map((v) => v.id), ['server:anna'])
  // Online the voice is listed once, with the languages of the narration.
  const online: Voice[] = [{ id: 'server:anna', name: 'Anna', lang: 'de', local: false, isDefault: false, server: ['de'] }]
  assert.deepEqual(withNarration(online, stored).map((v) => v.server), [['de', 'en']])
})

test('a missing sentence is spoken by the device, or skipped without a voice for it', () => {
  const spoken: string[] = []
  const device: SpeechBackend = {
    available: () => true,
    voices: () => [{ id: 'd', name: 'D', lang: 'de-DE', local: true, isDefault: true }],
    onVoicesChanged: () => () => {},
    speak: (text, o) => (spoken.push(`${o.voice} ${text}`), () => spoken.push('cancelled')),
  }
  const lacking: SpeechBackend = { ...device, speak: (_, o) => (queueMicrotask(() => o.onError('missing')), () => {}) }
  const backend = combine(device, lacking, () => 'de-DE')
  const events: string[] = []
  const options = (lang: string): SpeakOptions => ({ lang, voice: 'server:anna', rate: 1, onStart: () => {}, onBoundary: () => {}, onEnd: () => events.push('end'), onError: (c) => events.push(c) })
  const stop = backend.speak('Hallo.', options('de'))
  backend.speak('Salut.', options('fr'))
  return Promise.resolve().then(() => {
    assert.deepEqual(spoken, ['d Hallo.'])
    assert.deepEqual(events, ['end'])
    stop()
    assert.deepEqual(spoken, ['d Hallo.', 'cancelled'])
  })
})

test('an older narration with single sentences serves them while the passage cannot be had', async () => {
  let reachable = true
  const speech = storedSpeech({ stored: () => stored, online: () => reachable, reachable: () => reachable, speech: async (text) => new Blob([`server ${text}`]) })
  const signal = new AbortController().signal
  assert.equal(await (await speech('da dort', 'anna', 'de', signal)).text(), 'server da dort')
  reachable = false
  await assert.rejects(speech('da dort', 'anna', 'de', signal), { missing: true })
  assert.equal(await (await speech('da', 'anna', 'de', signal)).text(), 'audio')
})
