// Theme registry. To add a theme: drop a <id>.css next to this file (see papier.css for the full
// token list) and add one entry below. The layout never changes, only the tokens do.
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

/** Switches the whole app to a theme. Unknown ids fall back to the default. */
export function applyTheme(id: string): ThemeId {
  const theme = isTheme(id) ? id : DEFAULT_THEME
  const root = document.documentElement
  root.dataset.theme = theme
  const color = getComputedStyle(root).getPropertyValue('--header-bg').trim()
  if (color) {
    let meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
    if (!meta) {
      meta = document.createElement('meta')
      meta.name = 'theme-color'
      document.head.appendChild(meta)
    }
    meta.content = color
  }
  try {
    localStorage.setItem(STORAGE_KEY, theme)
  } catch {
    // storage unavailable
  }
  return theme
}
