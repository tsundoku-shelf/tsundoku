import assert from 'node:assert/strict'
import { test } from 'node:test'
import { combine, type SpeakOptions, type SpeechBackend } from './backend.ts'
import { SERVER_START_TIMEOUT, serverSpeech, type AudioLike, type ServerDeps, type ServerVoices } from './server.ts'

const tick = () => new Promise((r) => setTimeout(r, 0))

function setup(list: () => Promise<ServerVoices> = async () => ({ configured: true, available: true, voices: [{ id: 'juergen', name: 'Jürgen', langs: ['de'] }] }), decode?: ServerDeps['decode']) {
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
    onloadedmetadata: null as null | (() => void),
    onplaying: null as null | (() => void),
    ontimeupdate: null as null | (() => void),
    onended: null as null | (() => void),
    onerror: null as null | (() => void),
    onpause: null as null | (() => void),
  }
  let elements = 0
  let timers: { fn: () => void; ms: number }[] = []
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
    decode,
    setTimeout: (fn, ms) => {
      const t = { fn, ms }
      timers.push(t)
      return t
    },
    clearTimeout: (t) => (timers = timers.filter((x) => x !== t)),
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
  return { server, asked, el, urls, revoked, events, options, elements: () => elements, timers: () => timers }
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

/** 'Eins. Zwei. Drei.', 17 characters over 10 s: without a decoder the sentences begin at 0, 3.53 and 7.06 s. */
const PASSAGE = 'Eins. Zwei. Drei.'
const SENTENCES = ['Eins.', 'Zwei.', 'Drei.']

/** Speaks a sentence of the passage and goes on like the player does: the next one within onEnd. */
function reader(t: ReturnType<typeof setup>, rate = 1) {
  let stop = () => {}
  const say = (index: number) => {
    stop = t.server.speak(SENTENCES[index], t.options({
      rate,
      passage: { text: PASSAGE, starts: [0, 6, 12], index },
      onStart: () => t.events.push(`start ${index}`),
      onBoundary: () => {},
      onEnd: () => {
        t.events.push(`end ${index}`)
        if (index < 2) say(index + 1)
      },
    }))
  }
  return { say, stop: () => stop() }
}

const at = (t: ReturnType<typeof setup>, seconds: number) => {
  t.el.currentTime = seconds
  t.el.ontimeupdate!()
}

test('one clip for a passage: the audio runs on from sentence to sentence', async () => {
  const t = setup()
  reader(t, 2).say(0)
  assert.equal(t.asked[0].text, PASSAGE)
  t.asked[0].answer()
  await tick()
  t.el.onplaying!()
  // A timer for the end of the sentence, at the speed of the audio.
  assert.deepEqual(t.timers().map((x) => Math.round(x.ms)), [1765])
  at(t, 3)
  t.el.currentTime = 3.6
  t.timers()[0].fn()
  assert.deepEqual(t.events, ['start 0', 'end 0', 'start 1'])
  assert.deepEqual([t.asked.length, t.urls.length, t.el.paused, t.el.currentTime], [1, 1, false, 3.6])
  at(t, 7.1)
  t.el.onended!()
  assert.deepEqual(t.events.slice(3), ['end 1', 'start 2', 'end 2'])
  assert.deepEqual([t.timers().length, t.revoked], [0, t.urls])
})

test('sentences that ended unnoticed are gone through without speaking them again', async () => {
  const t = setup()
  reader(t).say(0)
  t.asked[0].answer()
  await tick()
  t.el.ended = true
  t.el.onended!()
  assert.deepEqual(t.events, ['end 0', 'start 1', 'end 1', 'start 2', 'end 2'])
  assert.deepEqual([t.asked.length, t.urls.length], [1, 1])
})

test('within a passage reading starts at the sentence', async () => {
  const t = setup()
  const r = reader(t)
  r.say(1)
  t.asked[0].answer()
  await tick()
  t.el.onloadedmetadata!()
  assert.ok(Math.abs(t.el.currentTime - 60 / 17) < 0.001)
  r.stop()
  assert.ok(t.el.paused)
  // Another speed: the same audio again, from the sentence on.
  r.say(2)
  await tick()
  t.el.onloadedmetadata!()
  assert.ok(Math.abs(t.el.currentTime - 120 / 17) < 0.001)
  assert.equal(t.asked.length, 1)
})

test('the audio stops at the end of a sentence nothing follows', async () => {
  const t = setup()
  t.server.speak('Eins.', t.options({ passage: { text: PASSAGE, starts: [0, 6, 12], index: 0 } }))
  t.asked[0].answer()
  await tick()
  at(t, 4)
  assert.deepEqual(t.events, ['end'])
  assert.ok(t.el.paused)
  assert.deepEqual([t.revoked, t.timers().length], [t.urls, 0])
})

test('the pauses of the decoded audio place the sentences, decoded once per passage', async () => {
  let decoded = 0
  // 10 s with pauses that end at 2 s and 8 s.
  const decode = async () => {
    decoded++
    const samples = new Float32Array(10_000).fill(0.5)
    samples.fill(0, 1500, 2000)
    samples.fill(0, 7500, 8000)
    return { samples, rate: 1000 }
  }
  const t = setup(undefined, decode)
  const r = reader(t)
  r.say(1)
  t.asked[0].answer()
  await tick()
  await tick()
  t.el.onloadedmetadata!()
  assert.ok(Math.abs(t.el.currentTime - 1.95) < 0.02)
  at(t, 7.9)
  assert.deepEqual(t.events, [])
  at(t, 7.96)
  assert.deepEqual(t.events, ['end 1', 'start 2'])
  r.stop()
  r.say(0)
  await tick()
  assert.equal(decoded, 1)
})

test('audio that cannot be decoded is played with estimated places', async () => {
  const t = setup(undefined, () => Promise.reject(new Error('no mp3')))
  reader(t).say(1)
  t.asked[0].answer()
  await tick()
  await tick()
  t.el.onloadedmetadata!()
  assert.ok(Math.abs(t.el.currentTime - 60 / 17) < 0.001)
})

test('the silence that unlocks the element is not paused by the first order', () => {
  const t = setup()
  t.server.unlock()
  t.server.speak('a', t.options())
  assert.equal(t.el.paused, false)
  assert.deepEqual(t.revoked, [])
})

test('without the passage the sentence alone is played', async () => {
  const t = setup()
  reader(t).say(1)
  t.asked[0].fail(Object.assign(new Error(), { missing: true }))
  await tick()
  assert.equal(t.asked[1].text, 'Zwei.')
  t.asked[1].answer()
  await tick()
  t.el.onloadedmetadata!()
  assert.equal(t.el.currentTime, 0)
  // Its audio covers it only: the next sentence is fetched.
  t.el.onended!()
  assert.equal(t.asked[2].text, PASSAGE)
  t.asked[2].fail(Object.assign(new Error(), { missing: true }))
  await tick()
  assert.equal(t.asked[3].text, 'Drei.')
  assert.deepEqual(t.events, ['end 1'])
  // Neither is there: that is said.
  t.asked[3].fail(Object.assign(new Error(), { missing: true }))
  await tick()
  assert.deepEqual(t.events, ['end 1', 'error missing'])
})
