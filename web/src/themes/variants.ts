// Theme ids as stored on the account. A colour variant is a theme id of its own ("tusche-dots"), drawn as
// data-theme of its base theme plus data-palette. public/theme-init.js repeats this mapping before first paint.

export const themes = [
  { id: 'papier', labelKey: 'themes.papier' },
  { id: 'tusche', labelKey: 'themes.tusche' },
] as const

export type BaseTheme = (typeof themes)[number]['id']

/** The selectable colour variants. The first one of a base theme is the base theme itself. */
export const variants = [
  { id: 'tusche', theme: 'tusche', palette: undefined, labelKey: 'themes.blackWhite' },
  { id: 'tusche-dots', theme: 'tusche', palette: 'dots', labelKey: 'themes.dots' },
  { id: 'tusche-woodcut', theme: 'tusche', palette: 'woodcut', labelKey: 'themes.woodcut' },
] as const

export type ThemeId = BaseTheme | (typeof variants)[number]['id']
export const DEFAULT_THEME: ThemeId = 'papier'

export function isTheme(id: unknown): id is ThemeId {
  return themes.some((t) => t.id === id) || variants.some((v) => v.id === id)
}

/** Unknown ids fall back to the default. */
export function normalizeTheme(id: unknown): ThemeId {
  return isTheme(id) ? id : DEFAULT_THEME
}

/** The values of data-theme and data-palette for a theme id. */
export function dataAttrs(id: unknown): { theme: BaseTheme; palette?: 'dots' | 'woodcut' } {
  const known = normalizeTheme(id)
  const v = variants.find((x) => x.id === known)
  if (!v) return { theme: known as BaseTheme }
  return v.palette ? { theme: v.theme, palette: v.palette } : { theme: v.theme }
}

export const baseTheme = (id: unknown): BaseTheme => dataAttrs(id).theme

/** The colour variants offered for a theme id; empty if its base theme has none. */
export function variantsOf(id: unknown) {
  const base = baseTheme(id)
  return variants.filter((v) => v.theme === base)
}
