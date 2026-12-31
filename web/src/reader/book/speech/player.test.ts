import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { SpeakOptions, SpeechBackend } from './backend.ts'
import { Player, START_TIMEOUT, type TextSource } from './player.ts'

const flush = () => new Promise((r) => setTimeout(r, 0))

function setup(book: string[][], lazy = false, extra: Partial<SpeechBackend> = {}) {
  const spoken: { text: string; o: SpeakOptions; cancelled: boolean }[] = []
  const seen: string[] = []
  let timers: { ms: number; fn: () => void }[] = []
  let rate = 1
  const backend: SpeechBackend = {
    available: () => true,
    voices: () => [],
    onVoicesChanged: () => () => {},
    ...extra,
    speak(text, o) {
      const u = { text, o, cancelled: false }
      spoken.push(u)
      return () => void (u.cancelled = true)
    },
  }
  const list = (s: number) => book[s].map((text) => ({ text, lang: 'de' }))
  const source: TextSource = {
    sentences: (s) => (lazy ? Promise.resolve(list(s)) : list(s)),
    adjacent: (s, dir) => (book[s + dir] ? s + dir : null),
  }
  const player = new Player(backend, source, {
    rate: () => rate,
    voice: () => 'v',
    onSentence: (p) => seen.push(`${p.section}.${p.sentence}`),
    onWord: (p, char) => seen.push(`word ${p.section}.${p.sentence} ${char}`),
    onChange: () => {},
    setTimeout: (fn, ms) => {
      const t = { ms, fn }
      timers.push(t)
      return t
    },
    clearTimeout: (t) => (timers = timers.filter((x) => x !== t)),
  })
  return {
    player,
    spoken,
    seen,
    last: () => spoken[spoken.length - 1],
    timers: () => timers,
    setRate: (r: number) => (rate = r),
  }
}

test('speaks at once, runs on through the sections, skips empty ones and stops at the end', () => {
  const t = setup([['a', 'b'], [], ['c']])
  t.player.start({ section: 0, sentence: 0 })
  assert.equal(t.last().text, 'a')
  t.last().o.onEnd()
  t.last().o.onBoundary(3)
  t.last().o.onEnd()
  t.last().o.onEnd()
  assert.deepEqual(t.spoken.map((s) => s.text), ['a', 'b', 'c'])
  assert.deepEqual(t.seen, ['0.0', '0.1', 'word 0.1 3', '2.0'])
  assert.equal(t.player.state, 'idle')
})

test('pause cancels, resume speaks the sentence again, and stale events do nothing', () => {
  const t = setup([['a', 'b', 'c']])
  t.player.start({ section: 0, sentence: 1 })
  const old = t.last()
  t.player.pause()
  assert.ok(old.cancelled)
  old.o.onEnd()
  old.o.onError('interrupted')
  old.o.onBoundary(0)
  assert.equal(t.player.state, 'paused')
  assert.equal(t.spoken.length, 1)
  t.player.resume()
  assert.equal(t.last().text, 'b')
  old.o.onEnd()
  assert.equal(t.spoken.length, 2)
})

test('a new speed restarts the sentence', () => {
  const t = setup([['a']])
  t.player.start({ section: 0, sentence: 0 })
  t.setRate(1.5)
  t.player.restart()
  assert.equal(t.spoken.length, 2)
  assert.ok(t.spoken[0].cancelled)
  assert.equal(t.last().o.rate, 1.5)
})

test('skips over section borders; while paused it only shows the place', () => {
  const t = setup([['a', 'b'], [], ['c']])
  t.player.start({ section: 0, sentence: 0 })
  t.player.skip(-1)
  assert.equal(t.last().text, 'a')
  t.player.skip(1)
  t.player.skip(1)
  assert.equal(t.last().text, 'c')
  t.player.skip(-1)
  assert.equal(t.last().text, 'b')
  t.player.pause()
  const count = t.spoken.length
  t.player.skip(1)
  assert.equal(t.spoken.length, count)
  assert.deepEqual(t.player.pos, { section: 2, sentence: 0 })
  assert.equal(t.seen.at(-1), '2.0')
})

test('a voice that never starts is an error, one that started is not', () => {
  const t = setup([['a']])
  t.player.start({ section: 0, sentence: 0 })
  assert.equal(t.timers()[0].ms, START_TIMEOUT)
  t.last().o.onStart()
  assert.equal(t.timers().length, 0)
  t.player.restart()
  t.timers()[0].fn()
  assert.equal(t.player.state, 'error')
  assert.equal(t.player.error, 'stopped')
  assert.ok(t.last().cancelled)
  t.player.resume()
  assert.equal(t.player.state, 'playing')
  t.last().o.onError('language-unavailable')
  assert.equal(t.player.error, 'noVoice')
})

test('a section that has to be loaded is not spoken after stop', async () => {
  const t = setup([['a']], true)
  t.player.start({ section: 0, sentence: 0 })
  t.player.stop()
  await Promise.resolve()
  assert.equal(t.spoken.length, 0)
  t.player.start({ section: 0, sentence: 0 })
  await Promise.resolve()
  assert.equal(t.last().text, 'a')
})

test('the next two passages are prepared, over section borders, and released on stop', async () => {
  for (const lazy of [false, true]) {
    const calls: (string[] | 'release')[] = []
    const t = setup([['a', 'b'], [], ['c', 'd', 'e']], lazy, {
      prepare: (texts) => void calls.push(texts),
      release: () => void calls.push('release'),
      startTimeout: () => 60000,
    })
    t.player.start({ section: 0, sentence: 0 })
    await flush()
    assert.deepEqual(calls, [['b', 'c']])
    assert.equal(t.timers()[0].ms, 60000)
    assert.ok(t.player.loading)
    t.last().o.onStart()
    assert.ok(!t.player.loading)
    t.last().o.onPause!()
    assert.equal(t.player.state, 'paused')
    assert.equal(calls.length, 1)
    t.player.stop()
    assert.equal(calls.at(-1), 'release')
  }
})

test('the passage goes with each sentence, and what follows is prepared as passages', () => {
  const passage = (index: number, ...parts: string[]) => ({ text: parts.join(' '), starts: parts.map((_, i) => i * 2), index })
  const list = [['a', 'b'], ['c', 'd'], ['e'], ['f']].flatMap((p) => p.map((text, i) => ({ text, lang: 'de', passage: passage(i, ...p) })))
  const calls: string[][] = []
  const spoken: SpeakOptions[] = []
  let loads = 0
  const player = new Player(
    { available: () => true, voices: () => [], onVoicesChanged: () => () => {}, speak: (_, o) => (spoken.push(o), () => {}), prepare: (texts) => void calls.push(texts) },
    // A section that has to be loaded every time it is asked for.
    { sentences: () => (loads++, Promise.resolve(list)), adjacent: () => null },
    { rate: () => 1, voice: () => 'v', onSentence: () => {}, onWord: () => {}, onChange: () => {} },
  )
  player.start({ section: 0, sentence: 0 })
  return flush().then(async () => {
    await flush()
    assert.deepEqual(calls.at(-1), ['c d', 'e'])
    assert.deepEqual(spoken[0].passage, list[0].passage)
    const before = loads
    spoken[0].onEnd()
    // The next sentence of the section is asked for within the call.
    assert.equal(spoken.length, 2)
    assert.deepEqual(spoken[1].passage, list[1].passage)
    await flush()
    assert.ok(loads <= before + 1)
    player.stop()
  })
})
