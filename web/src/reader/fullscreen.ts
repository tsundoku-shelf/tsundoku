// Fullscreen for the readers. The whole document goes fullscreen, not .reader, so that sheets, toasts and
// portals stay visible.
import { useEffect, useMemo, useSyncExternalStore } from 'react'

const KEY = 'tsundoku.reader.fullscreen'

// Older iPadOS Safari only has the prefixed API.
type PrefixedDocument = Document & { webkitFullscreenEnabled?: boolean; webkitFullscreenElement?: Element | null; webkitExitFullscreen?: () => void }
type PrefixedElement = HTMLElement & { webkitRequestFullscreen?: () => void }

const doc = () => document as PrefixedDocument
const isFullscreen = () => !!(doc().fullscreenElement ?? doc().webkitFullscreenElement)

/** False on iPhones: Safari only allows it for video there. */
export const canFullscreen = () => !!(doc().fullscreenEnabled || doc().webkitFullscreenEnabled)

/** Mounted readers: a request that resolves after the reader is gone is taken back. */
let readers = 0
/** Takes away the listeners that wait for a first tap or key. */
let disarm = () => {}

async function exit() {
  if (!isFullscreen()) return
  try {
    if (doc().exitFullscreen) await doc().exitFullscreen()
    else doc().webkitExitFullscreen?.()
  } catch {
    // already left
  }
}

async function enter() {
  const el = document.documentElement as PrefixedElement
  if (el.requestFullscreen) await el.requestFullscreen({ navigationUI: 'hide' })
  else el.webkitRequestFullscreen?.()
  if (!readers) await exit()
}

function wanted() {
  try {
    return localStorage.getItem(KEY) === 'true'
  } catch {
    return false
  }
}

/** The reader's own button or key; only this changes what the next book does (Esc and the system do not). */
export function toggleFullscreen() {
  if (!canFullscreen()) return
  const on = !isFullscreen()
  try {
    localStorage.setItem(KEY, String(on))
  } catch {
    // storage unavailable
  }
  disarm()
  void (on ? enter() : exit()).catch(() => {})
}

function subscribe(fn: () => void) {
  const types = ['fullscreenchange', 'webkitfullscreenchange']
  types.forEach((type) => document.addEventListener(type, fn))
  return () => types.forEach((type) => document.removeEventListener(type, fn))
}

export const useFullscreen = () => useSyncExternalStore(subscribe, isFullscreen)

/** What a camera cutout or a system area covers at each edge, in CSS px. */
export type SafeArea = { top: number; right: number; bottom: number; left: number }

/** Screens whose shorter side is below this are phones. */
const PHONE_SIDE = 600

let probe: HTMLElement | null = null
/** An element padded by the safe areas (reader.css), so that they can be read in px. */
function safeProbe() {
  if (!probe) {
    probe = document.createElement('div')
    probe.className = 'rd-safe-probe'
    document.body.append(probe)
  }
  return probe
}

/** "" unless a phone is in fullscreen. */
function readFullBleed() {
  if (!isFullscreen() || Math.min(window.innerWidth, window.innerHeight) >= PHONE_SIDE) return ''
  const s = getComputedStyle(safeProbe())
  return [s.paddingTop, s.paddingRight, s.paddingBottom, s.paddingLeft].map((v) => parseFloat(v) || 0).join()
}

function subscribeFullBleed(fn: () => void) {
  const off = subscribe(fn)
  window.addEventListener('resize', fn)
  // The safe areas can follow a moment after the screen: the probe's border box changes with them.
  const ro = new ResizeObserver(fn)
  ro.observe(safeProbe(), { box: 'border-box' })
  return () => {
    off()
    window.removeEventListener('resize', fn)
    ro.disconnect()
  }
}

/** Fullscreen on a phone: the reader uses the whole screen, cutout included, and keeps its text out of these areas. Else null. */
export function useFullBleed(): SafeArea | null {
  const key = useSyncExternalStore(subscribeFullBleed, readFullBleed)
  return useMemo(() => {
    if (!key) return null
    const [top, right, bottom, left] = key.split(',').map(Number)
    return { top, right, bottom, left }
  }, [key])
}

/** One more try with the first tap or key, for when the browser wants a fresh one. */
function arm() {
  const types = ['pointerup', 'keydown']
  const retry = (e: Event) => {
    // Escape does not count as a gesture.
    if ((e as KeyboardEvent).key === 'Escape') return
    disarm()
    void enter().catch(() => {})
  }
  disarm()
  types.forEach((type) => window.addEventListener(type, retry, true))
  disarm = () => types.forEach((type) => window.removeEventListener(type, retry, true))
}

/** Restores the remembered choice when the reader opens and leaves fullscreen when it closes. */
export function useReaderFullscreen() {
  useEffect(() => {
    readers++
    const meta = document.querySelector<HTMLMetaElement>('meta[name="viewport"]')
    const content = meta?.content ?? ''
    // In fullscreen the page also fills the area around a camera cutout; the reader keeps clear of it itself.
    const sync = () => {
      const on = isFullscreen()
      if (on) disarm()
      if (meta) meta.content = on ? `${content}, viewport-fit=cover` : content
    }
    const off = subscribe(sync)
    sync()
    // The click that opened the book usually still counts as the gesture the browser asks for.
    if (canFullscreen() && wanted() && !isFullscreen()) {
      void enter().catch(() => {
        if (readers) arm()
      })
    }
    return () => {
      readers--
      off()
      disarm()
      if (meta) meta.content = content
      // Not at once: StrictMode unmounts and mounts again right away.
      queueMicrotask(() => {
        if (!readers) void exit()
      })
    }
  }, [])
}
