// Theme registry. To add a theme: drop a <id>.css next to this file (see papier.css for the full
// token list) and add one entry below. The layout never changes, only the tokens do.
// Colour variants of a theme are listed in variants.ts.
// Dark mode: the same file also holds the dark tokens under [data-theme='<id>'][data-mode='dark'].
import './papier.css'
import './tusche.css'
import './tusche-variants.css'
import { isAndroidApp } from '../pwa/install'
import { isAndroidViewApp, isLegacyAndroidApp } from '../pwa/userAgent'
import { barIntentUrl, barKey, barVariants, toHex6 } from './appBar'
import { dataAttrs, DEFAULT_THEME, isTheme, normalizeTheme, themes, type ThemeId } from './variants'

export { DEFAULT_THEME, isTheme, themes, type ThemeId }

const STORAGE_KEY = 'tsundoku.theme'

/** The last theme used on this device, so the login page and the first paint match. */
export function cachedTheme(): ThemeId {
  try {
    const id = localStorage.getItem(STORAGE_KEY)
    if (isTheme(id)) return id
  } catch {
    // storage unavailable
  }
  return DEFAULT_THEME
}

export const colorModes = [
  { id: 'light', labelKey: 'colorMode.light' },
  { id: 'dark', labelKey: 'colorMode.dark' },
  { id: 'system', labelKey: 'colorMode.system' },
] as const

export type ColorMode = (typeof colorModes)[number]['id']
export const DEFAULT_COLOR_MODE: ColorMode = 'system'

const MODE_KEY = 'tsundoku.mode'
const darkQuery = typeof window !== 'undefined' && window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null
let currentMode: ColorMode = DEFAULT_COLOR_MODE

export function isColorMode(id: unknown): id is ColorMode {
  return colorModes.some((m) => m.id === id)
}

/** The last colour mode used on this device, so the first paint matches. */
export function cachedColorMode(): ColorMode {
  try {
    const id = localStorage.getItem(MODE_KEY)
    if (isColorMode(id)) return id
  } catch {
    // storage unavailable
  }
  return DEFAULT_COLOR_MODE
}

/** Keeps the browser bar colour (in the Android app: the system bars) in step with the header of the
 * current theme and mode. Written as `#rrggbb` where possible: the built CSS may shorten a colour to
 * `#rgb`, which not every reader of the meta tag understands. */
function syncThemeColor() {
  const color = getComputedStyle(document.documentElement).getPropertyValue('--header-bg').trim()
  if (!color) return
  let meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
  if (!meta) {
    meta = document.createElement('meta')
    meta.name = 'theme-color'
    document.head.appendChild(meta)
  }
  const hex = toHex6(color)
  meta.content = hex ? `#${barShade < 1 ? shaded(hex, barShade) : hex}` : color
}

/** How much of its light the bar colour keeps: below 1 while the reader's night light is on. */
let barShade = 1

const shaded = (hex: string, k: number) => [0, 2, 4].map((i) => Math.round(parseInt(hex.slice(i, i + 2), 16) * k).toString(16).padStart(2, '0')).join('')

/** Dims the browser and system bar colour. Only the meta tag: the Android app 1.x keeps its bar colours. */
export function setBarShade(k: number) {
  if (k === barShade) return
  barShade = k
  syncThemeColor()
}

const BAR_KEY = 'tsundoku.appBar'
let barQueued = false
let barSent = '' // legacy app only: the last pair sent by this page

function headerColor(): string | null {
  return toHex6(getComputedStyle(document.documentElement).getPropertyValue('--header-bg'))
}

/** The header colour of the current theme in the light and the dark variant, read by toggling data-mode briefly. */
function readVariant(variant: 'light' | 'dark'): string | null {
  const root = document.documentElement
  const had = root.dataset.mode
  if (variant === 'dark') root.dataset.mode = 'dark'
  else delete root.dataset.mode
  const hex = headerColor()
  if (had === undefined) delete root.dataset.mode
  else root.dataset.mode = had
  return hex
}

function sendAppBar() {
  const [lv, dv] = barVariants(currentMode)
  const light = readVariant(lv)
  const dark = readVariant(dv)
  if (!light || !dark) return
  const key = barKey(light, dark)
  // The legacy app keeps the page open and applies the colours live, so nothing can loop: send once per page
  // load and on every change, which also restores the bars after a restart of the app.
  if (isLegacyAndroidApp(navigator.userAgent)) {
    if (barSent === key) return
    barSent = key
  } else {
    try {
      if (localStorage.getItem(BAR_KEY) === key) return
      // The browser closes its tab on this intent and the app reopens the page, so resending on every load
      // would loop. Each colour pair is therefore stored first and sent only once.
      localStorage.setItem(BAR_KEY, key)
    } catch {
      return // without storage a changed value could not be remembered, which would loop
    }
  }
  window.location.href = barIntentUrl(light, dark, window.location.href)
}

/** Inside the Android app 1.x or the legacy app: tells it the bar colours when they differ from the last ones sent. Coalesced within the
 * same task, so theme and mode applied together count once without a delay. Not called for the live
 * system dark-mode change. */
function syncAppBar() {
  if (typeof window === 'undefined' || !isAndroidApp() || isAndroidViewApp(navigator.userAgent)) return
  if (barQueued) return
  barQueued = true
  queueMicrotask(() => {
    barQueued = false
    sendAppBar()
  })
}

function renderMode() {
  const dark = currentMode === 'dark' || (currentMode === 'system' && !!darkQuery?.matches)
  const root = document.documentElement
  if (dark) root.dataset.mode = 'dark'
  else delete root.dataset.mode
  syncThemeColor()
}

// "system" follows the device live, without a reload.
darkQuery?.addEventListener('change', () => {
  if (currentMode === 'system') renderMode()
})

/** Switches between light, dark and the device setting. Unknown values fall back to "system". */
export function applyColorMode(mode: string): ColorMode {
  currentMode = isColorMode(mode) ? mode : DEFAULT_COLOR_MODE
  renderMode()
  syncAppBar()
  try {
    localStorage.setItem(MODE_KEY, currentMode)
  } catch {
    // storage unavailable
  }
  return currentMode
}

/** Switches the whole app to a theme or colour variant. Unknown ids fall back to the default. */
export function applyTheme(id: string): ThemeId {
  const theme = normalizeTheme(id)
  const root = document.documentElement
  const { theme: base, palette } = dataAttrs(theme)
  root.dataset.theme = base
  if (palette) root.dataset.palette = palette
  else delete root.dataset.palette
  syncThemeColor()
  syncAppBar()
  try {
    localStorage.setItem(STORAGE_KEY, theme)
  } catch {
    // storage unavailable
  }
  return theme
}
