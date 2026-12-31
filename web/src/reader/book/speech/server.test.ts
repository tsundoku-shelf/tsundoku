import assert from 'node:assert/strict'
import { test } from 'node:test'
import { combine, type SpeakOptions, type SpeechBackend } from './backend.ts'
import { SERVER_START_TIMEOUT, serverSpeech, type AudioLike, type ServerVoices } from './server.ts'

const tick = () => new Promise((r) => setTimeout(r, 0))

function setup(list: () => Promise<ServerVoices> = async () => ({ configured: true, available: true, voices: [{ id: 'juergen', name: 'Jürgen', langs: ['de'] }] })) {
  const asked: { text: string; voice: string; lang: string; signal: AbortSignal; answer: (b?: Blob) => void; fail: (e: unknown) => void }[] = []
  const urls: string[] = []
  const revoked: string[] = []
  const el = {
    src: '',
    currentTime: 0,
    duration: 10,
    ended: false,
    playbackRate: 1,
    defaultPlaybackRate: 1,
    preservesPitch: false,
    paused: true,
    play() {
      this.paused = false
      return Promise.resolve()
    },
    pause() {
      this.paused = true
    },
    onplaying: null as null | (() => void),
    ontimeupdate: null as null | (() => void),
    onended: null as null | (() => void),
    onerror: null as null | (() => void),
    onpause: null as null | (() => void),
  }
  let elements = 0
  const server = serverSpeech({
    list,
    speech: (text, voice, lang, signal) =>
      new Promise((resolve, reject) => {
        asked.push({ text, voice, lang, signal, answer: (b = new Blob([text])) => resolve(b), fail: reject })
        signal.addEventListener('abort', () => reject(signal.reason))
      }),
    audio: () => (elements++, el as unknown as AudioLike),
    url: {
      createObjectURL: () => (urls.push(`blob:${urls.length}`), urls.at(-1)!),
      revokeObjectURL: (u) => void revoked.push(u),
    },
    wait: async () => {},
  })
  const events: string[] = []
  const options = (o: Partial<SpeakOptions> = {}): SpeakOptions => ({
    lang: 'de-DE',
    voice: 'server:juergen',
    rate: 1.5,
    onStart: () => events.push('start'),
    onBoundary: (c) => events.push(`word ${c}`),
    onEnd: () => events.push('end'),
    onError: (c) => events.push(`error ${c}`),
    onPause: () => events.push('pause'),
    ...o,
  })
  return { server, asked, el, urls, revoked, events, options, elements: () => elements }
}

test('server voices have their own ids, and a service that is off or down offers none', async () => {
  const t = setup()
  assert.equal(t.server.loaded, false)
  await t.server.refresh()
  assert.deepEqual(t.server.voices().map((v) => [v.id, v.server]), [['server:juergen', ['de']]])
  assert.ok(t.server.available() && !t.server.down)
  assert.equal(t.server.startTimeout!(), SERVER_START_TIMEOUT)
  const down = setup(async () => ({ configured: true, available: false, voices: [] }))
  await down.server.refresh()
  assert.ok(down.server.loaded && down.server.down && !down.server.voices().length)
  const unreachable = setup(() => Promise.reject(new Error('offline')))
  await unreachable.server.refresh()
  assert.ok(unreachable.server.loaded && !unreachable.server.down)
})

test('plays on one element, with the speed, and estimates the words from the time', async () => {
  const t = setup()
  t.server.unlock()
  const stop = t.server.speak('one two three four', t.options())
  assert.deepEqual([t.asked[0].voice, t.asked[0].lang], ['juergen', 'de'])
  t.asked[0].answer()
  await tick()
  assert.equal(t.el.src, t.urls.at(-1))
  assert.equal(t.el.playbackRate, 1.5)
  assert.ok(t.el.preservesPitch)
  assert.equal(t.elements(), 1)
  t.el.onplaying!()
  for (const at of [0, 1, 2.5, 5, 5.2, 9.9]) {
    t.el.currentTime = at
    t.el.ontimeupdate!()
  }
  t.el.onended!()
  assert.deepEqual(t.events, ['start', 'word 4', 'word 8', 'word 14', 'end'])
  assert.deepEqual(t.revoked, t.urls) // no blob URL is left
  stop()
})

test('prepares one after the other and speaks prepared audio without asking again', async () => {
  const t = setup()
  t.server.speak('a', t.options())
  t.server.prepare!(['b', 'c', 'd'], { lang: 'de-DE', voice: 'server:juergen' })
  assert.deepEqual(t.asked.map((a) => a.text), ['a'])
  t.asked[0].answer()
  await tick()
  t.asked[1].answer()
  await tick()
  assert.deepEqual(t.asked.map((a) => a.text), ['a', 'b', 'c'])
  t.server.speak('b', t.options())
  t.server.prepare!(['c', 'd'], { lang: 'de-DE', voice: 'server:juergen' })
  await tick()
  assert.equal(t.asked.length, 3)
  assert.equal(t.asked[2].signal.aborted, false)
})

test('a jump, another voice and stop give up what is not needed', async () => {
  const t = setup()
  t.server.speak('a', t.options())
  t.server.prepare!(['b'], { lang: 'de-DE', voice: 'server:juergen' })
  t.asked[0].answer()
  await tick()
  const b = t.asked[1]
  const stop = t.server.speak('x', t.options()) // jump
  t.server.prepare!(['y'], { lang: 'de-DE', voice: 'server:juergen' })
  assert.ok(b.signal.aborted)
  stop()
  t.server.release!()
  assert.ok(t.asked.at(-1)!.signal.aborted)
  await tick()
  assert.deepEqual(t.events, [])
})

test('stop keeps silent, pause from outside is reported, a busy server is asked again, failure is an error', async () => {
  const t = setup()
  const stop = t.server.speak('a', t.options())
  stop()
  t.asked[0].answer()
  await tick()
  assert.equal(t.urls.length, 0)

  t.server.speak('b', t.options())
  t.asked[1].fail(Object.assign(new Error(), { status: 503, retryAfter: 1 }))
  await tick()
  assert.equal(t.asked[2].text, 'b')
  t.asked[2].answer()
  await tick()
  t.el.onpause!()
  t.server.speak('c', t.options())
  t.asked[3].fail(Object.assign(new Error(), { status: 502 }))
  await tick()
  assert.deepEqual(t.events, ['pause', 'error server'])
})

test('the voice id decides who speaks', () => {
  const said: string[] = []
  const fake = (name: string): SpeechBackend => ({
    available: () => true,
    voices: () => [{ id: name, name, lang: 'de', local: true, isDefault: false }],
    onVoicesChanged: () => () => {},
    speak: (text) => (said.push(`${name} ${text}`), () => {}),
    prepare: (texts) => void said.push(`${name} prepare ${texts}`),
    release: () => void said.push(`${name} release`),
    startTimeout: () => (name === 'server' ? 1 : undefined),
  })
  const both = combine(fake('device'), fake('server'))
  const o = { lang: 'de', rate: 1, onStart() {}, onBoundary() {}, onEnd() {}, onError() {} }
  both.speak('a', { ...o, voice: 'server:x' })
  both.speak('b', { ...o, voice: 'urn:device' })
  both.speak('c', o)
  both.prepare!(['d'], { lang: 'de', voice: 'server:x' })
  both.prepare!(['e'], { lang: 'de', voice: 'urn:device' })
  assert.deepEqual(said, ['server a', 'device b', 'device c', 'server prepare d', 'server release'])
  assert.deepEqual([both.startTimeout!('server:x'), both.startTimeout!('y')], [1, undefined])
  assert.deepEqual(both.voices().map((v) => v.id), ['server', 'device'])
})

test('a jump gives up the running request before it asks for the new sentence', async () => {
  const t = setup()
  t.server.speak('a', t.options())
  t.server.prepare!(['b'], { lang: 'de-DE', voice: 'server:juergen' })
  t.server.speak('far away', t.options())
  assert.deepEqual(t.asked.map((a) => [a.text, a.signal.aborted]), [['a', true], ['far away', false]])
})
