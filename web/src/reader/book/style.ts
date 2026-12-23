// Paper colours and the CSS injected into the book's documents.
import type { BookSettings, Desk, Ink, Paper } from '../settings'
import { FONT_DEFS } from './fonts'

export type PaperDef = { bg: string; fg: string; dark: boolean }

/** Paper colours of the design (the Ink theme uses pure white and black for "Light"). */
export const PAPER_DEFS: Record<Exclude<Paper, 'custom'>, PaperDef> = {
  light: { bg: '#fbfaf7', fg: '#2a2925', dark: false },
  cream: { bg: '#f6f0e1', fg: '#33291d', dark: false },
  sepia: { bg: '#f0e3c8', fg: '#3b2f22', dark: false },
  sage: { bg: '#e3eadb', fg: '#26301f', dark: false },
  rose: { bg: '#f3e3de', fg: '#3d2a26', dark: false },
  sky: { bg: '#e0e8f0', fg: '#1f2a36', dark: false },
  lavender: { bg: '#e8e3f0', fg: '#2c2638', dark: false },
}

/** The dark counterpart of each light paper. */
export const PAPER_DARK: Record<Exclude<Paper, 'custom'>, PaperDef> = {
  light: { bg: '#1c1c1e', fg: '#dcd8d0', dark: true },
  cream: { bg: '#26211b', fg: '#dfd6c5', dark: true },
  sepia: { bg: '#2b2218', fg: '#dccfb6', dark: true },
  sage: { bg: '#1b241d', fg: '#d1dccf', dark: true },
  rose: { bg: '#2a1f24', fg: '#e0cfd4', dark: true },
  sky: { bg: '#181f2b', fg: '#d3d9e4', dark: true },
  lavender: { bg: '#221e2c', fg: '#dcd6e8', dark: true },
}

/** Text colours that can be chosen instead of the one that comes with the paper (on light paper). */
export const INK_DEFS: Record<Exclude<Ink, 'auto' | 'custom'>, string> = {
  black: '#111111',
  graphite: '#43413c',
  brown: '#4a3320',
  navy: '#1d2f5a',
  forest: '#1f4030',
  wine: '#5a1f2b',
  chalk: '#2f2c26',
}
/** The same inks on dark paper: same hue, light enough to read. */
export const INK_DARK: Record<Exclude<Ink, 'auto' | 'custom'>, string> = {
  black: '#f4f1ea',
  graphite: '#c4c0b6',
  brown: '#e2c6a2',
  navy: '#aec2f0',
  forest: '#a8d6ba',
  wine: '#eab0ba',
  chalk: '#f1ede3',
}

/** Background colours around the pages that can be chosen instead of the theme's own (light, and the dark counterparts). */
export const DESK_DEFS: Record<Exclude<Desk, 'auto' | 'custom'>, string> = {
  linen: '#e9e3d6',
  warmgrey: '#b9b3a9',
  sand: '#d9c9a8',
  sage: '#c5d3bd',
  rose: '#dcc3bc',
  sky: '#bccbdb',
  lavender: '#cdc4de',
  wood: '#b58f66',
}
export const DESK_DARK: Record<Exclude<Desk, 'auto' | 'custom'>, string> = {
  linen: '#1d1b17',
  warmgrey: '#2b2926',
  sand: '#2a2418',
  sage: '#16201a',
  rose: '#241a1d',
  sky: '#141b27',
  lavender: '#1c1826',
  wood: '#2a1f16',
}

/** The chosen desk colour, or null to keep the theme's. */
export function deskOf(s: Pick<BookSettings, 'desk' | 'customDesk'>, dark = false): string | null {
  if (s.desk === 'auto') return null
  if (s.desk === 'custom') return dark ? darken(s.customDesk, 0.12, 0.5) : s.customDesk
  return (dark ? DESK_DARK : DESK_DEFS)[s.desk]
}

/** Whether the pages are dark: the choice of the settings, or the app's colour mode while it is unset. */
export function isDark(s: Pick<BookSettings, 'dark'>): boolean {
  return s.dark === 'auto' ? document.documentElement.dataset.mode === 'dark' : s.dark === 'on'
}

// ---- OKLCH, for the dark counterpart of a custom colour ----
const lin = (c: number) => (c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4))
const gam = (c: number) => (c <= 0.0031308 ? c * 12.92 : 1.055 * Math.pow(c, 1 / 2.4) - 0.055)
function toOklch(hex: string): [number, number, number] {
  const [r, g, b] = rgb(hex).map((v) => lin(v / 255))
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
  const L = 0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s
  const a = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s
  const bb = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s
  return [L, Math.hypot(a, bb), Math.atan2(bb, a)]
}
function fromOklch(L: number, C: number, h: number): string {
  const a = C * Math.cos(h)
  const b = C * Math.sin(h)
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3
  const c = [4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s, -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s, -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s]
  return `#${c.map((v) => Math.round(Math.min(1, Math.max(0, gam(v))) * 255).toString(16).padStart(2, '0')).join('')}`
}
/** A light colour as a dark one: same hue, the given OKLCH lightness, chroma scaled down. A colour that is dark already stays. */
export function darken(hex: string, lightness: number, chroma: number): string {
  const [L, C, h] = toOklch(hex)
  return L <= 0.45 ? hex : fromOklch(lightness, Math.min(C * chroma, 0.05), h)
}

/** The text colour an ink has on light or dark paper (null for "auto"). A custom colour that is too dark/light for the paper gets a counterpart of the same hue. */
export function inkOf(s: Pick<BookSettings, 'ink' | 'customInk'>, dark: boolean): string | null {
  if (s.ink === 'auto') return null
  if (s.ink !== 'custom') return (dark ? INK_DARK : INK_DEFS)[s.ink]
  const [L, C, h] = toOklch(s.customInk)
  if (dark) return L >= 0.7 ? s.customInk : fromOklch(0.82, Math.min(C, 0.12), h)
  return L <= 0.55 ? s.customInk : fromOklch(0.35, Math.min(C, 0.1), h)
}

/** The paper with the text colour of the settings applied ("auto" keeps the paper's own). */
export function withInk(paper: PaperDef, s: Pick<BookSettings, 'ink' | 'customInk'>): PaperDef {
  const fg = inkOf(s, paper.dark)
  if (fg === null) return paper
  // A text colour that would vanish on this paper is ignored.
  const [hi, lo] = [luminance(fg), luminance(paper.bg)].sort((x, y) => y - x)
  return (hi + 0.05) / (lo + 0.05) < 3 ? paper : { ...paper, fg }
}

const rgb = (hex: string): [number, number, number] => {
  const n = Number.parseInt(hex.slice(1), 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}

/** Relative luminance 0..1 of a #rrggbb colour. */
export function luminance(hex: string) {
  const [r, g, b] = rgb(hex).map((v) => {
    const c = v / 255
    return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4)
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

/** `a` moved towards `b` by `t` (0..1). */
export function mix(a: string, b: string, t: number) {
  const x = rgb(a)
  const y = rgb(b)
  const c = x.map((v, i) => Math.round(v + (y[i] - v) * t))
  return `#${c.map((v) => v.toString(16).padStart(2, '0')).join('')}`
}

/** The paper of the settings; `ink` is the Ink theme (white and black instead of the soft tones), `dark` the dark counterpart. */
export function paperOf(s: Pick<BookSettings, 'paper' | 'customPaper'>, ink: boolean, dark = false): PaperDef {
  if (s.paper === 'custom') {
    const bg = dark ? darken(s.customPaper, 0.15, 0.6) : s.customPaper
    const isDark = luminance(bg) < 0.2
    return { bg, fg: isDark ? mix(bg, '#ffffff', 0.85) : mix(bg, '#000000', 0.82), dark: isDark }
  }
  if (s.paper === 'light' && ink) return dark ? { bg: '#0b0b0b', fg: '#f4f1ea', dark: true } : { bg: '#ffffff', fg: '#111111', dark: false }
  return (dark ? PAPER_DARK : PAPER_DEFS)[s.paper]
}

export const FONT_SIZES = [15, 17, 19, 21, 24, 27]
export const LINE_HEIGHTS = { tight: 1.4, normal: 1.6, wide: 1.85 }
/** Added to the line height while word hints are on. */
export const HINT_EXTRA_LEADING = 0.6

/** Space above the text of a page while hints are on, so that the hint above its first line is not clipped (px). */
export function hintInset(fontSizeStep: number) {
  return Math.ceil(FONT_SIZES[fontSizeStep] * 0.65)
}

/** Colour of the hint text: the ink of the paper, softened towards the paper. */
export function hintColor(paper: PaperDef) {
  return mix(paper.fg, paper.bg, 0.25)
}
/** Horizontal page margins in px at a page width of 640 px (smaller pages scale down). */
export const MARGINS = { narrow: 38, normal: 120, wide: 180 }
/** Horizontal page margins on the phone in px (not scaled; the book edge adds a little on top). */
export const PHONE_MARGINS = { narrow: 14, normal: 26, wide: 42 }
/** Width of the text column when scrolling. */
export const MEASURE = { narrow: 760, normal: 680, wide: 600 }

/** CSS for the book documents: [before the book's own styles, after them]. */
export function bookCss(s: BookSettings, paper: PaperDef, fontFace: string, hints = false): [string, string] {
  const fam = FONT_DEFS[s.font].family
  const own = fam !== ''
  const link = paper.dark ? mix(paper.fg, '#8fb0ff', 0.6) : '#2d4a8a'
  // Word hints sit above the words, in the space between the lines: with them the lines are a little further apart.
  const lh = LINE_HEIGHTS[s.lineSpacing] + (hints ? HINT_EXTRA_LEADING : 0)
  const before = `${fontFace}
html { -webkit-text-size-adjust: 100%; text-size-adjust: 100%; }
`
  const after = `
html, body { background: transparent !important; color: ${paper.fg} !important; }
html { font-size: ${FONT_SIZES[s.fontSize]}px !important; }
body { font-size: 1em !important; ${own ? `font-family: ${fam} !important;` : ''} line-height: ${lh} !important; }
${own ? `body *:not(pre):not(code):not(kbd):not(samp):not(tt) { font-family: inherit !important; }` : ''}
body *:not(a) { color: inherit !important; }
p, li, blockquote, dd, dt, td, th, div, span { line-height: ${lh} !important; }
p, li, blockquote, dd { text-align: ${s.justify ? 'justify' : 'start'} !important; hyphens: ${s.hyphenation ? 'auto' : 'manual'} !important; -webkit-hyphens: ${s.hyphenation ? 'auto' : 'manual'} !important; }
a:link, a:visited { color: ${link} !important; }
a, img, svg { -webkit-touch-callout: none; }
img, svg, video { max-width: 100% !important; }
pre { white-space: pre-wrap !important; }
table { max-width: 100% !important; }
::selection { background: ${paper.dark ? 'rgb(255 255 255 / 0.25)' : 'rgb(45 74 138 / 0.25)'}; }
`
  return [before, after]
}

const TOP_GAP = 56
const HALF_HEIGHT = 440

/** Visible height of a phone bottom sheet at each snap, for a viewport of `viewH` px. */
export const sheetHeights = (viewH: number) => {
  const full = Math.max(300, viewH - TOP_GAP)
  return { closed: 0, half: Math.min(HALF_HEIGHT, full), full }
}
