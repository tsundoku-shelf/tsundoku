// Theme registry. To add a theme: drop a <id>.css next to this file (see papier.css for the full
// token list) and add one entry below. The layout never changes, only the tokens do.
// Dark mode: the same file also holds the dark tokens under [data-theme='<id>'][data-mode='dark'].
import './papier.css'
import './tusche.css'
import { isAndroidApp } from '../pwa/install'
import { barIntentUrl, barKey, barVariants, toHex6 } from './appBar'

export const themes = [
  { id: 'papier', labelKey: 'themes.papier' },
  { id: 'tusche', labelKey: 'themes.tusche' },
] as const

export type ThemeId = (typeof themes)[number]['id']
export const DEFAULT_THEME: ThemeId = 'papier'

const STORAGE_KEY = 'tsundoku.theme'

export function isTheme(id: unknown): id is ThemeId {
  return themes.some((t) => t.id === id)
}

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

/** Keeps the browser bar colour in step with the header of the current theme and mode. */
function syncThemeColor() {
  const color = getComputedStyle(document.documentElement).getPropertyValue('--header-bg').trim()
  if (!color) return
  let meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
  if (!meta) {
    meta = document.createElement('meta')
    meta.name = 'theme-color'
    document.head.appendChild(meta)
  }
  meta.content = color
}

const BAR_KEY = 'tsundoku.appBar'
let barTimer: ReturnType<typeof setTimeout> | undefined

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
  try {
    if (localStorage.getItem(BAR_KEY) === key) return
    // Chrome may ignore an intent: navigation without a user gesture (e.g. on first start), so the
    // value only counts as delivered after one; otherwise it is tried again on the next load. The app
    // ignores unchanged colours, so a repeat cannot loop.
    const activation = (navigator as Navigator & { userActivation?: { isActive: boolean } }).userActivation
    if (!activation || activation.isActive) localStorage.setItem(BAR_KEY, key)
  } catch {
    return // without storage a changed value could not be remembered, which would loop
  }
  window.location.href = barIntentUrl(light, dark, window.location.href)
}

/** Inside the Android app: tells it the bar colours when they differ from the last ones sent. Debounced so
 * theme and mode applied together count once. Not called for the live system dark-mode change. */
function syncAppBar() {
  if (typeof window === 'undefined' || !isAndroidApp()) return
  clearTimeout(barTimer)
  barTimer = setTimeout(sendAppBar, 300)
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

/** Switches the whole app to a theme. Unknown ids fall back to the default. */
export function applyTheme(id: string): ThemeId {
  const theme = isTheme(id) ? id : DEFAULT_THEME
  document.documentElement.dataset.theme = theme
  syncThemeColor()
  syncAppBar()
  try {
    localStorage.setItem(STORAGE_KEY, theme)
  } catch {
    // storage unavailable
  }
  return theme
}
