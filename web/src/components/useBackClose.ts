import { useEffect, useRef } from 'react'

/**
 * Lets the system "back" gesture (Android back button, iOS swipe, browser back) close the topmost popup
 * instead of leaving the page.
 *
 * Every open popup pushes one history entry that copies the current history state (so react-router keeps
 * seeing the same key/idx and the URL does not change) and adds a marker. A capturing popstate listener,
 * registered before the router mounts, closes the popups whose entry was left and hides that popstate
 * from the router. Closing a popup any other way takes its entry back again. Entries left behind when
 * the user navigated away from inside a popup ("stale" entries) are skipped when they are walked over.
 */

interface Entry {
  id: number
  depth: number
  close: () => void
  href: string
  active: boolean
}

interface Snapshot {
  idx: number | null
  depth: number
}

const stack: Entry[] = []
/** Entries closed without a popstate whose history entry is still to be taken back: id -> depth. */
const pending = new Map<number, number>()
let nextId = 1
let expecting = 0
let expectTimer: ReturnType<typeof setTimeout> | undefined
let flushTimer: ReturnType<typeof setTimeout> | undefined

function snapshot(state: unknown): Snapshot {
  const s = (state ?? {}) as { idx?: unknown; tsundokuPopup?: unknown }
  return { idx: typeof s.idx === 'number' ? s.idx : null, depth: typeof s.tsundokuPopup === 'number' ? s.tsundokuPopup : 0 }
}

/** The last history position we know of, kept up to date through pushState/replaceState/popstate. */
let last = snapshot(typeof history === 'undefined' ? null : history.state)

/** The next popstate comes from our own programmatic navigation and is hidden from everybody else. */
function expectPop() {
  expecting++
  clearTimeout(expectTimer)
  // Safety net: never stay in "expecting" mode if the browser did not fire the event.
  expectTimer = setTimeout(() => {
    expecting = 0
    runDeferred()
  }, 1000)
}

function runDeferred() {
  if (expecting > 0) return
  for (const entry of deferred.splice(0)) activate(entry)
}

function onPop(e: PopStateEvent) {
  const prev = last
  const state = history.state as { tsundokuPopup?: unknown; tsundokuPopupId?: unknown } | null
  last = snapshot(state)
  if (expecting > 0) {
    expecting--
    e.stopImmediatePropagation()
    if (expecting === 0) setTimeout(runDeferred, 0)
    return
  }
  const id = state?.tsundokuPopupId
  const at = typeof id === 'number' ? stack.findIndex((x) => x.id === id) : -1
  const stale = at < 0 && typeof state?.tsundokuPopup === 'number'

  let closed = false
  let sameUrl = true
  if (stack.length > at + 1) {
    const closing = stack.splice(at + 1)
    closed = true
    sameUrl = closing[0].href === location.href
    if (sameUrl) e.stopImmediatePropagation()
    for (let k = closing.length - 1; k >= 0; k--) closing[k].close()
  }

  if (!stale) return

  if (closed) {
    // Walked back onto a leftover entry while closing a popup: it looks exactly like the page, so
    // silently step over it (the router never saw any of this).
    if (sameUrl) {
      expectPop()
      history.back()
    }
    return
  }

  const cur = last
  let dir: 'back' | 'forward' | null = null
  if (cur.idx !== null && prev.idx !== null) {
    if (cur.idx < prev.idx) dir = 'back'
    else if (cur.idx > prev.idx) dir = 'forward'
  }
  if (dir === null && cur.idx !== null && cur.idx === prev.idx) {
    if (cur.depth < prev.depth) dir = 'back'
    else if (cur.depth > prev.depth) dir = 'forward'
  }
  // Hide the leftover entry from the router and move on; the next event is the real target.
  if (dir === 'back') {
    e.stopImmediatePropagation()
    history.back()
  } else if (dir === 'forward') {
    e.stopImmediatePropagation()
    history.forward()
  }
}

function flush() {
  flushTimer = undefined
  const state = history.state as { tsundokuPopup?: unknown; tsundokuPopupId?: unknown } | null
  const id = state?.tsundokuPopupId
  const mine = typeof id === 'number' && pending.has(id)
  pending.clear()
  const depth = state?.tsundokuPopup
  if (!mine || typeof depth !== 'number') return
  const steps = depth - stack.length
  if (steps > 0) {
    expectPop()
    history.go(-steps)
  }
}

/** Registrations that arrived while our own history.go() was still in flight: pushing now would race it. */
const deferred: Entry[] = []

function activate(entry: Entry) {
  const depth = stack.length + 1
  const state = history.state as { tsundokuPopupId?: unknown } | null
  let id = 0
  // Closed and reopened within the same tick (StrictMode, a sheet swapped for another): reuse the entry.
  for (const [pid, pdepth] of pending) {
    if (pdepth === depth && state?.tsundokuPopupId === pid) {
      id = pid
      pending.delete(pid)
      break
    }
  }
  if (id === 0) {
    id = nextId++
    history.pushState({ ...(history.state ?? {}), tsundokuPopup: depth, tsundokuPopupId: id }, '')
  }
  entry.id = id
  entry.depth = depth
  entry.href = location.href
  entry.active = true
  stack.push(entry)
}

function register(close: () => void): Entry {
  const entry: Entry = { id: 0, depth: 0, close, href: '', active: false }
  if (expecting > 0) deferred.push(entry)
  else activate(entry)
  return entry
}

function release(entry: Entry) {
  if (!entry.active) {
    const d = deferred.indexOf(entry)
    if (d >= 0) deferred.splice(d, 1)
    return
  }
  const at = stack.indexOf(entry)
  if (at < 0) return // already closed by the back gesture
  stack.splice(at, 1)
  pending.set(entry.id, entry.depth)
  clearTimeout(flushTimer)
  flushTimer = setTimeout(flush, 0)
}

if (typeof window !== 'undefined') {
  const push = history.pushState
  const replace = history.replaceState
  history.pushState = function (...args: Parameters<History['pushState']>) {
    push.apply(this, args)
    last = snapshot(history.state)
  }
  history.replaceState = function (...args: Parameters<History['replaceState']>) {
    replace.apply(this, args)
    last = snapshot(history.state)
  }
  window.addEventListener('popstate', onPop, true)
  import.meta.hot?.dispose(() => {
    window.removeEventListener('popstate', onPop, true)
    history.pushState = push
    history.replaceState = replace
  })
}

/**
 * While `open`, the back gesture calls `onClose` (topmost popup first) instead of leaving the page.
 * Closing the popup in any other way takes the history entry back again.
 */
export function useBackClose(open: boolean, onClose: () => void) {
  const close = useRef(onClose)
  useEffect(() => {
    close.current = onClose
  })
  useEffect(() => {
    if (!open) return
    const entry = register(() => close.current())
    return () => release(entry)
  }, [open])
}
