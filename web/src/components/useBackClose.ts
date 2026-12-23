/// <reference types="vite/client" />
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
 *
 * Navigating with `replace` from inside a popup and closing it in the same tick overwrites the popup's
 * entry (and its marker) before the popup is released. We remember that ("replaced"), and once the popup
 * is released go back over the popup entries anyway and re-apply the replaced state on the entry we land on.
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

interface Replaced {
  depth: number
  state: unknown
  url: string | URL | null | undefined
}
/** A popup entry that was overwritten by replaceState with an unmarked state (see top comment). */
let replaced: Replaced | null = null
/** The replaced state to re-apply once our own history.go() has landed. */
let reapply: Replaced | null = null
let origReplace: History['replaceState'] | undefined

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
  // One at a time: activating may have to wait for another history.go().
  while (expecting === 0 && deferred.length > 0) activate(deferred.shift()!)
}

function onPop(e: PopStateEvent) {
  const prev = last
  const state = history.state as { tsundokuPopup?: unknown; tsundokuPopupId?: unknown } | null
  last = snapshot(state)
  if (expecting > 0) {
    expecting--
    e.stopImmediatePropagation()
    if (reapply && origReplace) {
      const r = reapply
      reapply = null
      replaced = null
      const cur = history.state as { tsundokuPopup?: unknown; tsundokuPopupId?: unknown } | null
      let next = r.state
      if (stack.length > 0 && typeof cur?.tsundokuPopup === 'number') {
        // A nested popup is still open: its entry must keep its marker.
        next = { ...((r.state ?? {}) as object), tsundokuPopup: cur.tsundokuPopup, tsundokuPopupId: cur.tsundokuPopupId }
      }
      origReplace.call(history, next, '', r.url)
      last = snapshot(history.state)
    }
    if (expecting === 0) setTimeout(runDeferred, 0)
    return
  }
  replaced = null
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
  const released = pending.size > 0
  pending.clear()
  const depth = state?.tsundokuPopup
  if (!mine || typeof depth !== 'number') {
    // The popup's entry was overwritten by a replaceState: walk back over the popup entries anyway.
    if (released && replaced && replaced.depth > stack.length) {
      reapply = replaced
      expectPop()
      history.go(-(replaced.depth - stack.length))
    }
    return
  }
  replaced = null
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
  const cur = state?.tsundokuPopupId
  // Several popups closed in this very tick and we are still on the topmost one's entry: pushing here would
  // leave the others' entries underneath, and Back from the new popup would land on one and close everything.
  // Take them back first and register afterwards.
  if (typeof cur === 'number' && (pending.get(cur) ?? 0) > depth) {
    deferred.unshift(entry)
    clearTimeout(flushTimer)
    flush()
    return
  }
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

/** @internal exported for tests */
export function register(close: () => void): Entry {
  const entry: Entry = { id: 0, depth: 0, close, href: '', active: false }
  if (expecting > 0) deferred.push(entry)
  else activate(entry)
  return entry
}

/** @internal exported for tests */
export function release(entry: Entry) {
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
  origReplace = replace
  history.pushState = function (...args: Parameters<History['pushState']>) {
    push.apply(this, args)
    replaced = null
    last = snapshot(history.state)
  }
  history.replaceState = function (...args: Parameters<History['replaceState']>) {
    const before = snapshot(history.state).depth
    replace.apply(this, args)
    if (before > 0 && snapshot(history.state).depth === 0) replaced = { depth: before, state: args[0], url: args[2] }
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
