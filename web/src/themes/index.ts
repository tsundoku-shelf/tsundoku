// Theme registry. To add a theme: drop a <id>.css next to this file (see papier.css for the full
// token list) and add one entry below. The layout never changes, only the tokens do.
// Dark mode: the same file also holds the dark tokens under [data-theme='<id>'][data-mode='dark'].
import './papier.css'
import './tusche.css'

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
  try {
    localStorage.setItem(STORAGE_KEY, theme)
  } catch {
    // storage unavailable
  }
  return theme
}
