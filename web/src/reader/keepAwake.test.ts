import assert from 'node:assert/strict'
import { test } from 'node:test'
import { countInput, IDLE_MS, startKeepAwake, watchInput } from './keepAwake.ts'

class Sentinel extends EventTarget {
  released = false
  release() {
    if (!this.released) {
      this.released = true
      this.dispatchEvent(new Event('release'))
    }
    return Promise.resolve()
  }
}

const tick = () => new Promise((resolve) => setImmediate(resolve))

function setup() {
  let time = 0
  let timers: { at: number; fn: () => void }[] = []
  const locks: Sentinel[] = []
  const messages: boolean[] = []
  const win = new EventTarget()
  const doc = Object.assign(new EventTarget(), { visibilityState: 'visible' })
  const mode = { refuse: false, hang: false, requests: 0, answer: () => {} }
  const env = {
    wakeLock: {
      request: () => {
        mode.requests++
        if (mode.refuse) return Promise.reject(new Error('NotAllowedError'))
        const sentinel = new Sentinel()
        locks.push(sentinel)
        if (!mode.hang) return Promise.resolve(sentinel)
        return new Promise<Sentinel>((resolve) => (mode.answer = () => resolve(sentinel)))
      },
    },
    doc,
    win,
    post: (message: string) => messages.push(JSON.parse(message).on),
    now: () => time,
    setTimeout: (fn: () => void, ms: number) => {
      const timer = { at: time + ms, fn }
      timers.push(timer)
      return timer
    },
    clearTimeout: (timer: unknown) => {
      timers = timers.filter((t) => t !== timer)
    },
  }
  return {
    env,
    mode,
    locks,
    messages,
    timers: () => timers.length,
    held: () => locks.filter((l) => !l.released).length,
    input: (type = 'pointerdown', target: EventTarget = win) => target.dispatchEvent(new Event(type)),
    show(state: 'visible' | 'hidden') {
      doc.visibilityState = state
      // As in browsers: the lock goes before the event.
      if (state === 'hidden') locks.forEach((l) => void l.release())
      doc.dispatchEvent(new Event('visibilitychange'))
    },
    advance(ms: number) {
      const end = time + ms
      for (;;) {
        const next = timers.filter((t) => t.at <= end).sort((a, b) => a.at - b.at)[0]
        if (!next) break
        timers = timers.filter((t) => t !== next)
        time = next.at
        next.fn()
      }
      time = end
    },
  }
}

test('takes one lock and gives it back on stop', async () => {
  const s = setup()
  const stop = startKeepAwake(s.env)
  s.input()
  s.input('keydown')
  await tick()
  s.input()
  await tick()
  assert.equal(s.mode.requests, 1)
  assert.equal(s.held(), 1)
  stop()
  assert.equal(s.held(), 0)
  assert.equal(s.timers(), 0)
  s.input()
  s.show('visible')
  await tick()
  assert.equal(s.mode.requests, 1)
  assert.deepEqual(s.messages, [true, false])
})

test('takes the lock again after the page was hidden', async () => {
  const s = setup()
  const stop = startKeepAwake(s.env)
  await tick()
  s.show('hidden')
  assert.equal(s.held(), 0)
  s.show('visible')
  await tick()
  assert.equal(s.held(), 1)
  assert.deepEqual(s.messages, [true, true])
  stop()
})

test('asks again on the next press when the lock was taken away', async () => {
  const s = setup()
  const stop = startKeepAwake(s.env)
  await tick()
  await s.locks[0].release()
  s.input('pointermove')
  await tick()
  assert.equal(s.mode.requests, 1)
  s.input()
  await tick()
  assert.equal(s.held(), 1)
  stop()
})

test('retries a refused request on a press, not on movement', async () => {
  const s = setup()
  s.mode.refuse = true
  const stop = startKeepAwake(s.env)
  await tick()
  s.input('pointermove')
  s.input('scroll')
  await tick()
  assert.equal(s.mode.requests, 1)
  s.mode.refuse = false
  s.input('keydown')
  await tick()
  assert.equal(s.held(), 1)
  stop()
})

test('gives the lock up without input and takes it again with the next one', async () => {
  const s = setup()
  const stop = startKeepAwake(s.env)
  await tick()
  s.advance(IDLE_MS - 1)
  s.input('pointermove')
  s.advance(IDLE_MS - 1)
  assert.equal(s.held(), 1)
  assert.equal(s.timers(), 1)
  s.advance(1)
  assert.equal(s.held(), 0)
  assert.deepEqual(s.messages, [true, false])
  s.input('wheel')
  await tick()
  assert.equal(s.held(), 1)
  assert.deepEqual(s.messages, [true, false, true])
  s.advance(IDLE_MS)
  assert.equal(s.held(), 0)
  stop()
})

test('counts input inside an iframe document', async () => {
  const s = setup()
  const frame = new EventTarget()
  watchInput(frame)
  const stop = startKeepAwake(s.env)
  await tick()
  s.advance(IDLE_MS - 1)
  s.input('touchmove', frame)
  s.advance(IDLE_MS - 1)
  assert.equal(s.held(), 1)
  s.advance(1)
  s.input('pointerdown', frame)
  await tick()
  assert.equal(s.held(), 1)
  stop()
})

test('releases a lock that arrives after stop or after the idle time', async () => {
  for (const end of ['stop', 'idle']) {
    const s = setup()
    s.mode.hang = true
    const stop = startKeepAwake(s.env)
    if (end === 'stop') stop()
    else s.advance(IDLE_MS)
    s.mode.answer()
    await tick()
    assert.equal(s.held(), 0, end)
    if (end === 'idle') stop()
  }
})

test('ends up with one lock when mounted twice in a row', async () => {
  const s = setup()
  startKeepAwake(s.env)()
  const stop = startKeepAwake(s.env)
  await tick()
  assert.equal(s.held(), 1)
  stop()
})

test('tells the app without the Wake Lock API, and survives a failing bridge', () => {
  const s = setup()
  startKeepAwake({ ...s.env, wakeLock: undefined })()
  assert.deepEqual(s.messages, [true, false])
  startKeepAwake({
    ...s.env,
    wakeLock: undefined,
    post: () => {
      throw new Error('gone')
    },
  })()
})

test('reading aloud counts as input', async () => {
  const s = setup()
  const stop = startKeepAwake(s.env)
  await tick()
  s.advance(IDLE_MS - 1)
  countInput()
  s.advance(IDLE_MS - 1)
  assert.equal(s.held(), 1)
  s.advance(1)
  assert.equal(s.held(), 0)
  countInput()
  await tick()
  assert.equal(s.held(), 1)
  stop()
})
