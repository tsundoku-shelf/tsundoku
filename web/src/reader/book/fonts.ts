// Reading fonts. The font files come from @fontsource packages and are served from our own origin
// (CSP font-src 'self'). Nothing is loaded until a font is selected: the @font-face rules of one
// font are imported as CSS text (a separate chunk each) and injected into the book's iframes,
// whose documents are not styled by the app. The browser then fetches only the subsets it needs.
import type { Font } from '../settings'

type CssModule = { default: string }
type Loader = () => Promise<CssModule>

type FontDef = {
  /** CSS font-family stack. Empty for the publisher's own fonts. */
  family: string
  /** Kind of font, shown next to the name. */
  kind: 'serif' | 'classic' | 'sans' | 'readable' | 'publisher'
  /** Loaders for the @font-face CSS (regular, italic). */
  css: Loader[]
}

const L = (loader: () => Promise<unknown>) => loader as Loader

export const FONT_DEFS: Record<Font, FontDef> = {
  newsreader: {
    family: "'Newsreader Variable', Georgia, serif",
    kind: 'serif',
    css: [L(() => import('@fontsource-variable/newsreader/wght.css?inline')), L(() => import('@fontsource-variable/newsreader/wght-italic.css?inline'))],
  },
  literata: {
    family: "'Literata Variable', Georgia, serif",
    kind: 'serif',
    css: [L(() => import('@fontsource-variable/literata/wght.css?inline')), L(() => import('@fontsource-variable/literata/wght-italic.css?inline'))],
  },
  garamond: {
    family: "'EB Garamond Variable', Garamond, serif",
    kind: 'classic',
    css: [L(() => import('@fontsource-variable/eb-garamond/wght.css?inline')), L(() => import('@fontsource-variable/eb-garamond/wght-italic.css?inline'))],
  },
  crimson: {
    family: "'Crimson Pro Variable', Georgia, serif",
    kind: 'classic',
    css: [L(() => import('@fontsource-variable/crimson-pro/wght.css?inline')), L(() => import('@fontsource-variable/crimson-pro/wght-italic.css?inline'))],
  },
  baskerville: {
    family: "'Libre Baskerville Variable', Baskerville, serif",
    kind: 'classic',
    css: [L(() => import('@fontsource-variable/libre-baskerville/wght.css?inline')), L(() => import('@fontsource-variable/libre-baskerville/wght-italic.css?inline'))],
  },
  'source-serif': {
    family: "'Source Serif 4 Variable', Georgia, serif",
    kind: 'serif',
    css: [L(() => import('@fontsource-variable/source-serif-4/wght.css?inline')), L(() => import('@fontsource-variable/source-serif-4/wght-italic.css?inline'))],
  },
  lora: {
    family: "'Lora Variable', Georgia, serif",
    kind: 'serif',
    css: [L(() => import('@fontsource-variable/lora/wght.css?inline')), L(() => import('@fontsource-variable/lora/wght-italic.css?inline'))],
  },
  merriweather: {
    family: "'Merriweather Variable', Georgia, serif",
    kind: 'serif',
    css: [L(() => import('@fontsource-variable/merriweather/wght.css?inline')), L(() => import('@fontsource-variable/merriweather/wght-italic.css?inline'))],
  },
  spectral: {
    family: "'Spectral', Georgia, serif",
    kind: 'classic',
    css: [
      L(() => import('@fontsource/spectral/400.css?inline')),
      L(() => import('@fontsource/spectral/400-italic.css?inline')),
      L(() => import('@fontsource/spectral/700.css?inline')),
      L(() => import('@fontsource/spectral/700-italic.css?inline')),
    ],
  },
  atkinson: {
    family: "'Atkinson Hyperlegible', system-ui, sans-serif",
    kind: 'readable',
    css: [
      L(() => import('@fontsource/atkinson-hyperlegible/400.css?inline')),
      L(() => import('@fontsource/atkinson-hyperlegible/400-italic.css?inline')),
      L(() => import('@fontsource/atkinson-hyperlegible/700.css?inline')),
      L(() => import('@fontsource/atkinson-hyperlegible/700-italic.css?inline')),
    ],
  },
  lexend: {
    family: "'Lexend Variable', system-ui, sans-serif",
    kind: 'readable',
    css: [L(() => import('@fontsource-variable/lexend/wght.css?inline'))],
  },
  inter: {
    family: "'Inter Variable', system-ui, sans-serif",
    kind: 'sans',
    css: [L(() => import('@fontsource-variable/inter/wght.css?inline')), L(() => import('@fontsource-variable/inter/wght-italic.css?inline'))],
  },
  publisher: { family: '', kind: 'publisher', css: [] },
}

const cache = new Map<Font, Promise<string>>()

/**
 * @font-face rules of a font, ready to be put in a <style> of another document. Asset URLs are made
 * absolute: the book documents live at blob: URLs, where root-relative URLs do not resolve.
 */
export function fontFaceCss(font: Font): Promise<string> {
  let p = cache.get(font)
  if (!p) {
    p = Promise.all(FONT_DEFS[font].css.map((load) => load().then((m) => m.default))).then((parts) =>
      parts.join('\n').replace(/url\((['"]?)(\/[^)'"]+)\1\)/g, (_, q: string, path: string) => `url(${q}${location.origin}${path}${q})`),
    )
    // A failed chunk must not stick.
    p.catch(() => cache.delete(font))
    cache.set(font, p)
  }
  return p
}
