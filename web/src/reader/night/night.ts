// The reader's night light: darker than the screen's lowest brightness and warmer, by painting over the
// picture. This file holds the model (pure) and the store; NightLight.tsx draws it. Per device.
import { useSyncExternalStore } from 'react'

export type NightPrefs = {
  on: boolean
  /** When it was last switched by hand (ms); the schedule takes over again at its next boundary. */
  at: number
  /** 0..90 */
  dim: number
  /** 0..100 */
  warm: number
  auto: boolean
  /** 'HH:MM', local time */
  from: string
  to: string
}

export const MAX_DIM = 90
const KEY = 'tsundoku.reader.night'
const DEFAULTS: NightPrefs = { on: false, at: 0, dim: 50, warm: 30, auto: false, from: '22:00', to: '06:30' }

const TIME = /^([01]\d|2[0-3]):[0-5]\d$/
const clamp = (v: unknown, max: number, fallback: number) => (typeof v === 'number' && Number.isFinite(v) ? Math.min(max, Math.max(0, Math.round(v))) : fallback)
const time = (v: unknown, fallback: string) => (typeof v === 'string' && TIME.test(v) ? v : fallback)

export function parsePrefs(raw: string | null): NightPrefs {
  let v: Partial<Record<keyof NightPrefs, unknown>> = {}
  try {
    const parsed: unknown = JSON.parse(raw ?? '{}')
    if (parsed && typeof parsed === 'object') v = parsed
  } catch {
    // not JSON: the defaults
  }
  return {
    on: v.on === true,
    at: typeof v.at === 'number' && Number.isFinite(v.at) && v.at > 0 ? v.at : 0,
    dim: clamp(v.dim, MAX_DIM, DEFAULTS.dim),
    warm: clamp(v.warm, 100, DEFAULTS.warm),
    auto: v.auto === true,
    from: time(v.from, DEFAULTS.from),
    to: time(v.to, DEFAULTS.to),
  }
}

// ---- schedule ----

const scheduled = (p: NightPrefs) => p.auto && p.from !== p.to

/** The start and end times of yesterday, today and tomorrow, in local time. */
function boundaries(p: NightPrefs, now: Date) {
  return [-1, 0, 1].flatMap((day) =>
    [p.from, p.to].map((hhmm, i) => {
      const [h, m] = hhmm.split(':').map(Number)
      const d = new Date(now)
      d.setDate(d.getDate() + day)
      d.setHours(h, m, 0, 0)
      return { time: d.getTime(), start: i === 0 }
    }),
  )
}

/** The latest boundary that is not in the future, or null without a schedule. */
export function lastBoundary(p: NightPrefs, now: Date) {
  if (!scheduled(p)) return null
  return boundaries(p, now)
    .filter((b) => b.time <= now.getTime())
    .reduce((a, b) => (b.time > a.time ? b : a))
}

/** When the schedule switches next (ms), or null without a schedule. */
export function nextBoundary(p: NightPrefs, now: Date) {
  if (!scheduled(p)) return null
  return Math.min(...boundaries(p, now).filter((b) => b.time > now.getTime()).map((b) => b.time))
}

/** Whether the light is on: by hand, or by the schedule unless switched by hand since its last boundary. */
export function isOn(p: NightPrefs, now: Date) {
  const last = lastBoundary(p, now)
  if (!last || p.at > last.time) return p.on
  return last.start
}

// ---- layers ----

/**
 * `k` is the light left of the page, `ui` that of menus and dialogs (never below a readable floor),
 * and `page` what the shade on the page itself has to add, so that page * ui = k.
 */
export function levels(dim: number, warm: number, on: boolean, darkMode: boolean) {
  const k = on ? 1 - dim / 100 : 1
  const ui = Math.max(darkMode ? 0.6 : 0.35, k)
  return { k, ui, page: k / ui, warm: on ? warm / 100 : 0 }
}

/** The colour multiplied over everything: `ui` bright, with less green and much less blue when warm. */
export function tint(ui: number, warm: number) {
  const c = (f: number) => Math.round(255 * ui * f)
  return `rgb(${c(1)}, ${c(1 - 0.22 * warm)}, ${c(1 - 0.55 * warm)})`
}

// ---- edge swipe ----

const DEAD_ZONE = 16

/** The darkening after a swipe of `dy` px (down = darker) that began at `start`, on a screen `height` px high. */
export function swipeDim(start: number, dy: number, height: number) {
  const span = Math.min(300, Math.max(260, height * 0.35))
  const moved = Math.sign(dy) * Math.max(0, Math.abs(dy) - DEAD_ZONE)
  return Math.min(MAX_DIM, Math.max(0, Math.round(start + (moved / span) * MAX_DIM)))
}

// ---- store ----

/** Fade lengths in ms. */
export const FADE = 250
export const SCHEDULE_FADE = 30_000
const SAVE_DELAY = 400
/** A boundary noticed later than this has passed unseen: no slow fade for it. */
const LATE = 90_000

let prefs: NightPrefs | null = null
let panel = false
let fade = 0
let lastOn = false
let saveTimer: ReturnType<typeof setTimeout> | undefined
const listeners = new Set<() => void>()
const emit = () => listeners.forEach((fn) => fn())
const subscribe = (fn: () => void) => {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}

export function getPrefs(): NightPrefs {
  if (!prefs) {
    let raw: string | null = null
    try {
      raw = localStorage.getItem(KEY)
    } catch {
      // storage unavailable
    }
    prefs = parsePrefs(raw)
  }
  return prefs
}

export const getOn = () => isOn(getPrefs(), new Date())
const getFade = () => fade
const getPanel = () => panel

/** Writes what is still waiting to be saved. */
export function flushNight() {
  if (saveTimer === undefined) return
  clearTimeout(saveTimer)
  saveTimer = undefined
  try {
    localStorage.setItem(KEY, JSON.stringify(prefs))
  } catch {
    // storage unavailable
  }
}

/** `ms`: how the change fades in. Without a fade (slider, swipe) it is saved a moment later, not on every step. */
function change(patch: Partial<NightPrefs>, ms: number) {
  prefs = { ...getPrefs(), ...patch }
  fade = ms
  lastOn = getOn()
  clearTimeout(saveTimer)
  saveTimer = setTimeout(flushNight, SAVE_DELAY)
  if (ms) flushNight()
  emit()
}

export const setNightOn = (on: boolean) => change({ on, at: Date.now() }, FADE)

/** A slider: switches the light on if it is off. */
function slide(patch: Partial<NightPrefs>) {
  change(getOn() ? patch : { ...patch, on: true, at: Date.now() }, 0)
}
export const setNightDim = (dim: number) => slide({ dim })
export const setNightWarm = (warm: number) => slide({ warm })

/** One step of the edge swipe. 0 switches off and keeps `keep`, the darkening from before the swipe. */
export const swipeNight = (value: number, keep: number) => change({ on: value > 0, dim: value || keep, at: Date.now() }, 0)

export function setNightSchedule(patch: Partial<Pick<NightPrefs, 'auto' | 'from' | 'to'>>) {
  // Switching the schedule off keeps the light as it is now; otherwise the new schedule applies at once.
  change(patch.auto === false ? { ...patch, on: getOn(), at: Date.now() } : { ...patch, at: 0 }, FADE)
}

/** For a reader that opens: whatever is on shows at once. */
export function openNight() {
  fade = 0
  lastOn = getOn()
  emit()
}

/** Looks at the clock again: the schedule may have switched. */
export function refreshNight() {
  const now = new Date()
  const on = isOn(getPrefs(), now)
  if (on === lastOn) return
  lastOn = on
  const last = lastBoundary(getPrefs(), now)
  fade = last && now.getTime() - last.time < LATE ? SCHEDULE_FADE : FADE
  emit()
}

export function setNightPanel(open: boolean) {
  if (panel === open) return
  panel = open
  emit()
}

export const useNightPrefs = () => useSyncExternalStore(subscribe, getPrefs)
export const useNightOn = () => useSyncExternalStore(subscribe, getOn)
export const useNightFade = () => useSyncExternalStore(subscribe, getFade)
export const useNightPanel = () => useSyncExternalStore(subscribe, getPanel)
