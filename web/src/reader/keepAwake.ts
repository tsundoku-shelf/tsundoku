// Keeps the screen on while a reader is open: the Screen Wake Lock API, plus a message to the Android app.
// After a long time without input the lock is given up, so that a device left alone can still go to sleep.
import { useEffect } from 'react'

/** Without input for this long, the screen may turn off as usual. */
export const IDLE_MS = 15 * 60 * 1000

/** Input that only shows someone is there; it can fire many times a second. */
const MOVES = ['pointermove', 'wheel', 'touchmove', 'scroll']
/** Input that is also a reason to ask again for a lock that was refused or taken away. */
const PRESSES = ['pointerdown', 'keydown', 'touchstart']

type Sentinel = {
  readonly released: boolean
  release(): Promise<void>
  addEventListener(type: 'release', fn: () => void): void
}

export type KeepAwakeEnv = {
  /** Missing over plain http and in old browsers. */
  wakeLock?: { request(type: 'screen'): Promise<Sentinel> }
  doc: EventTarget & { readonly visibilityState: string }
  win: EventTarget
  /** Sends a message to the Android app, if the page runs in it. */
  post: (message: string) => void
  now: () => number
  setTimeout: (fn: () => void, ms: number) => unknown
  clearTimeout: (timer: unknown) => void
}

type Input = (press: boolean) => void

/** The running locks, so that input inside a book's iframes reaches them too. */
const running = new Set<Input>()

/** Calls `fn` for every input on `target`; returns what takes the listeners away again. */
function listen(target: EventTarget, fn: Input) {
  const move = () => fn(false)
  const press = () => fn(true)
  const options = { capture: true, passive: true }
  MOVES.forEach((type) => target.addEventListener(type, move, options))
  PRESSES.forEach((type) => target.addEventListener(type, press, options))
  return () => {
    MOVES.forEach((type) => target.removeEventListener(type, move, options))
    PRESSES.forEach((type) => target.removeEventListener(type, press, options))
  }
}

/** For the documents of iframes: their events do not reach the window. The listeners go with the document. */
export function watchInput(doc: EventTarget) {
  listen(doc, (press) => running.forEach((input) => input(press)))
}

/** Counts as input: something the reader does by itself that shows it is in use (reading aloud). */
export function countInput() {
  running.forEach((input) => input(false))
}

/** Holds the screen on until the returned function is called. */
export function startKeepAwake(env: KeepAwakeEnv) {
  let stopped = false
  let idle = false
  let lock: Sentinel | null = null
  let pending = false
  let last = env.now()
  let timer: unknown

  const wanted = () => !stopped && !idle

  const tell = (on: boolean) => {
    try {
      env.post(JSON.stringify({ type: 'awake', on }))
    } catch {
      // the app is not listening
    }
  }

  const drop = (sentinel: Sentinel) => {
    void sentinel.release().catch(() => {})
  }

  const release = () => {
    const held = lock
    lock = null
    if (held) drop(held)
  }

  const acquire = async () => {
    if (lock?.released) lock = null
    if (!env.wakeLock || !wanted() || lock || pending || env.doc.visibilityState !== 'visible') return
    pending = true
    try {
      const sentinel = await env.wakeLock.request('screen')
      // The reader can be closed, or given up as unused, while the browser was still answering.
      if (!wanted()) drop(sentinel)
      else if (!sentinel.released) {
        lock = sentinel
        sentinel.addEventListener('release', () => {
          if (lock === sentinel) lock = null
        })
      }
    } catch {
      // refused (battery saver, page hidden): the next press tries again
    } finally {
      pending = false
    }
  }

  const check = () => {
    const rest = last + IDLE_MS - env.now()
    if (rest > 0) {
      timer = env.setTimeout(check, rest)
      return
    }
    idle = true
    release()
    tell(false)
  }

  const resume = () => {
    idle = false
    tell(true)
    timer = env.setTimeout(check, IDLE_MS)
    void acquire()
  }

  // Only stores the time: the one timer above reads it and waits for the rest.
  const input: Input = (press) => {
    last = env.now()
    if (idle) resume()
    else if (press) void acquire()
  }

  // The browser releases the lock when the page is hidden. Coming back counts as input.
  const onVisibility = () => {
    if (env.doc.visibilityState !== 'visible') return
    last = env.now()
    env.clearTimeout(timer)
    resume()
  }

  const off = listen(env.win, input)
  env.doc.addEventListener('visibilitychange', onVisibility)
  running.add(input)
  resume()

  return () => {
    stopped = true
    off()
    env.doc.removeEventListener('visibilitychange', onVisibility)
    running.delete(input)
    env.clearTimeout(timer)
    release()
    tell(false)
  }
}

type AppWindow = Window & { TsundokuApp?: { postMessage(message: string): void } }

/** The screen stays on while the reader is open. */
export function useKeepAwake() {
  useEffect(
    () =>
      startKeepAwake({
        wakeLock: navigator.wakeLock,
        doc: document,
        win: window,
        post: (message) => (window as AppWindow).TsundokuApp?.postMessage(message),
        now: () => Date.now(),
        setTimeout: (fn, ms) => window.setTimeout(fn, ms),
        clearTimeout: (timer) => window.clearTimeout(timer as number),
      }),
    [],
  )
}
