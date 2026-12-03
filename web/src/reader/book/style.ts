// Paper colours and the CSS injected into the book's documents.
import type { BookSettings, Ink, Paper } from '../settings'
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
  dark: { bg: '#22211f', fg: '#dcd6ca', dark: true },
  night: { bg: '#161e2b', fg: '#d3d9e4', dark: true },
  forest: { bg: '#18211b', fg: '#d1dccf', dark: true },
  black: { bg: '#000000', fg: '#c4beb2', dark: true },
}

/** Text colours that can be chosen instead of the one that comes with the paper. */
export const INK_DEFS: Record<Exclude<Ink, 'auto' | 'custom'>, string> = {
  black: '#111111',
  graphite: '#43413c',
  brown: '#4a3320',
  navy: '#1d2f5a',
  forest: '#1f4030',
  wine: '#5a1f2b',
  chalk: '#f1ede3',
}

/** The paper with the text colour of the settings applied ("auto" keeps the paper's own). */
export function withInk(paper: PaperDef, s: Pick<BookSettings, 'ink' | 'customInk'>): PaperDef {
  if (s.ink === 'auto') return paper
  return { ...paper, fg: s.ink === 'custom' ? s.customInk : INK_DEFS[s.ink] }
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

/** The paper of the settings; `ink` is the Ink theme (white and black instead of the soft tones). */
export function paperOf(s: Pick<BookSettings, 'paper' | 'customPaper'>, ink: boolean): PaperDef {
  if (s.paper === 'custom') {
    const dark = luminance(s.customPaper) < 0.2
    return { bg: s.customPaper, fg: dark ? mix(s.customPaper, '#ffffff', 0.85) : mix(s.customPaper, '#000000', 0.82), dark }
  }
  if (s.paper === 'light' && ink) return { bg: '#ffffff', fg: '#111111', dark: false }
  return PAPER_DEFS[s.paper]
}

export const FONT_SIZES = [15, 17, 19, 21, 24, 27]
export const LINE_HEIGHTS = { tight: 1.4, normal: 1.6, wide: 1.85 }
/** Horizontal page margins in px at a page width of 640 px (smaller pages scale down). */
export const MARGINS = { narrow: 72, normal: 120, wide: 180 }
/** Width of the text column when scrolling. */
export const MEASURE = { narrow: 760, normal: 680, wide: 600 }

/** CSS for the book documents: [before the book's own styles, after them]. */
export function bookCss(s: BookSettings, paper: PaperDef, fontFace: string): [string, string] {
  const fam = FONT_DEFS[s.font].family
  const own = fam !== ''
  const link = paper.dark ? mix(paper.fg, '#8fb0ff', 0.6) : '#2d4a8a'
  const lh = LINE_HEIGHTS[s.lineSpacing]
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
