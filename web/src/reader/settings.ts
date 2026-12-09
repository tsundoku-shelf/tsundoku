// Reader settings model. Settings are stored on the server as opaque JSON objects per scope
// (type:<books|manga|comics>, series:<id>, book:<id>) and merged on the client:
// built-in defaults < type < series < book. A stored scope only holds the keys the user changed.
import type { Book, Library } from '../api'

export type ReaderType = 'books' | 'manga' | 'comics'

export type PageTurn = 'auto' | 'curl' | 'slide' | 'off'

export const PAPERS = ['light', 'cream', 'sepia', 'sage', 'rose', 'sky', 'lavender', 'custom'] as const
export type Paper = (typeof PAPERS)[number]
/** Dark paper presets of earlier versions and the light preset they became (with dark mode on). */
const LEGACY_PAPERS: Record<string, Paper> = { dark: 'light', night: 'sky', forest: 'sage', black: 'light' }
/** Dark mode of the pages: follows the app's colour mode until it is switched on or off. */
export type DarkPref = 'auto' | 'on' | 'off'
/** Text colour: follows the paper, one of seven fixed colours, or a custom one. */
export const INKS = ['auto', 'black', 'graphite', 'brown', 'navy', 'forest', 'wine', 'chalk', 'custom'] as const
export type Ink = (typeof INKS)[number]

/** Background around the pages (the desk): follows the theme, one of eight presets, or a custom colour. */
export const DESKS = ['auto', 'linen', 'warmgrey', 'sand', 'sage', 'rose', 'sky', 'lavender', 'wood', 'custom'] as const
export type Desk = (typeof DESKS)[number]

export const FONTS = [
  'newsreader', 'literata', 'garamond', 'crimson', 'baskerville', 'source-serif', 'lora',
  'merriweather', 'spectral', 'atkinson', 'lexend', 'inter', 'publisher',
] as const
export type Font = (typeof FONTS)[number]

/** Fields for reflowable books and other text readers (EPUB engine follows in a later stage). */
export type BookSettings = {
  paper: Paper
  customPaper: string
  dark: DarkPref
  ink: Ink
  customInk: string
  desk: Desk
  customDesk: string
  font: Font
  /** Index 0..5 into the size steps of the text engine. */
  fontSize: number
  lineSpacing: 'tight' | 'normal' | 'wide'
  margins: 'narrow' | 'normal' | 'wide'
  view: 'pages' | 'scroll'
  columns: 'auto' | 'one' | 'two'
  pageTurn: PageTurn
  statusLine: 'page' | 'percent' | 'time' | 'off'
  justify: boolean
  hyphenation: boolean
  gutter: boolean
  /** Word hints: a short explanation above rare words (needs the offline dictionary of the book's language). */
  hints: boolean
  /** How many words get one, 1 (very rare ones only) to 5. */
  hintLevel: number
  /** What a hint says: the word explained in the book's language, or translated into the interface language. */
  hintMode: 'explain' | 'translate'
}

/** Fields for page-image readers: manga, comics, and fixed-layout files (PDF). */
export type ComicSettings = {
  direction: 'rtl' | 'ltr' | 'vertical'
  pages: 'single' | 'double' | 'auto'
  coverAlone: boolean
  fit: 'height' | 'width'
  background: 'black' | 'grey' | 'paper'
  pageTurn: PageTurn
  gutter: boolean
  /** Phone portrait: a two-page artwork shown whole, or split into its two halves. */
  twoPage: 'together' | 'separate'
  /** Own page number under each page (off by default for PDFs, which often print their own). */
  pageNumbers: boolean
}

/**
 * Fixed-layout fields (PDF): the page-image fields, stored under the same scopes as the reader type
 * of the book's library (so a PDF in a book library shares `type:books` with the EPUB settings; the
 * key sets only overlap in `pageTurn` and `gutter`, which mean the same in both).
 */
export type FixedSettings = ComicSettings

export type SettingsMap = { books: BookSettings; manga: ComicSettings; comics: ComicSettings }
export type AnySettings = SettingsMap[ReaderType]

export const BOOK_DEFAULTS: BookSettings = {
  paper: 'light',
  customPaper: '#f6f0e1',
  dark: 'auto',
  ink: 'auto',
  customInk: '#2d4a8a',
  desk: 'auto',
  customDesk: '#6b4f3a',
  font: 'newsreader',
  fontSize: 2,
  lineSpacing: 'normal',
  margins: 'normal',
  view: 'pages',
  columns: 'auto',
  pageTurn: 'auto',
  statusLine: 'page',
  justify: true,
  hyphenation: true,
  gutter: true,
  hints: false,
  hintLevel: 2,
  hintMode: 'explain',
}

const COMIC_DEFAULTS: ComicSettings = {
  direction: 'ltr',
  pages: 'auto',
  coverAlone: true,
  fit: 'height',
  background: 'black',
  pageTurn: 'auto',
  gutter: true,
  twoPage: 'together',
  pageNumbers: true,
}

export const DEFAULTS: SettingsMap = {
  books: BOOK_DEFAULTS,
  // Manga reads right to left, comics left to right.
  manga: { ...COMIC_DEFAULTS, direction: 'rtl' },
  comics: COMIC_DEFAULTS,
}

/** Defaults of fixed-layout files: a PDF is a document, so on paper and left to right unless the library is manga. */
export const FIXED_DEFAULTS: { [K in ReaderType]: FixedSettings } = {
  books: { ...COMIC_DEFAULTS, background: 'paper', pageNumbers: false },
  manga: { ...COMIC_DEFAULTS, direction: 'rtl', pageNumbers: false },
  comics: { ...COMIC_DEFAULTS, pageNumbers: false },
}

/** Allowed values per key; used to drop anything unexpected the server hands back. */
const oneOf = <T extends string>(...v: T[]) => (x: unknown): x is T => typeof x === 'string' && (v as string[]).includes(x)
const bool = (x: unknown): x is boolean => typeof x === 'boolean'
const turn = oneOf<PageTurn>('auto', 'curl', 'slide', 'off')

type Validators<T> = { [K in keyof T]: (x: unknown) => x is T[K] }

const BOOK_VALID: Validators<BookSettings> = {
  paper: oneOf(...PAPERS),
  dark: oneOf<DarkPref>('auto', 'on', 'off'),
  customPaper: (x): x is string => typeof x === 'string' && /^#[0-9a-f]{6}$/i.test(x),
  ink: oneOf(...INKS),
  customInk: (x): x is string => typeof x === 'string' && /^#[0-9a-f]{6}$/i.test(x),
  desk: oneOf(...DESKS),
  customDesk: (x): x is string => typeof x === 'string' && /^#[0-9a-f]{6}$/i.test(x),
  font: oneOf(...FONTS),
  fontSize: (x): x is number => typeof x === 'number' && Number.isInteger(x) && x >= 0 && x <= 5,
  lineSpacing: oneOf('tight', 'normal', 'wide'),
  margins: oneOf('narrow', 'normal', 'wide'),
  view: oneOf('pages', 'scroll'),
  columns: oneOf('auto', 'one', 'two'),
  pageTurn: turn,
  statusLine: oneOf('page', 'percent', 'time', 'off'),
  justify: bool,
  hyphenation: bool,
  gutter: bool,
  hints: bool,
  hintLevel: (x): x is number => typeof x === 'number' && Number.isInteger(x) && x >= 1 && x <= 5,
  hintMode: oneOf('explain', 'translate'),
}

const COMIC_VALID: Validators<ComicSettings> = {
  direction: oneOf('rtl', 'ltr', 'vertical'),
  pages: oneOf('single', 'double', 'auto'),
  coverAlone: bool,
  fit: oneOf('height', 'width'),
  background: oneOf('black', 'grey', 'paper'),
  pageTurn: turn,
  gutter: bool,
  twoPage: oneOf('together', 'separate'),
  pageNumbers: bool,
}

const VALID: { [K in ReaderType]: Validators<SettingsMap[K]> } = { books: BOOK_VALID, manga: COMIC_VALID, comics: COMIC_VALID }

/**
 * Keeps only known keys with valid values. With `fixed` (PDF) the keys of both groups survive, so
 * saving a PDF's settings never drops the text settings stored in the same scope, and the other way round.
 */
export function sanitize<K extends ReaderType>(type: K, raw: unknown, fixed = false): Partial<SettingsMap[K]> {
  const out: Record<string, unknown> = {}
  if (raw && typeof raw === 'object') {
    const valid = (fixed ? { ...VALID[type], ...COMIC_VALID } : VALID[type]) as Record<string, (x: unknown) => boolean>
    for (const [k, v] of Object.entries(raw)) if (valid[k]?.(v)) out[k] = v
    // A dark paper preset that no longer exists: its light counterpart with dark mode on.
    const old = (raw as Record<string, unknown>).paper
    if (typeof old === 'string' && old in LEGACY_PAPERS) {
      out.paper = LEGACY_PAPERS[old]
      if (!('dark' in out)) out.dark = 'on'
    }
  }
  return out as Partial<SettingsMap[K]>
}

export type Scope = 'type' | 'series' | 'book'
export type Overrides<K extends ReaderType> = Record<Scope, Partial<SettingsMap[K]>>

/** built-in < type < series < book */
export function merge<K extends ReaderType>(type: K, o: Overrides<K>, fixed = false): SettingsMap[K] {
  return { ...(fixed ? FIXED_DEFAULTS[type] : DEFAULTS[type]), ...o.type, ...o.series, ...o.book } as SettingsMap[K]
}

/** Server scope string for a scope of a book. */
export function scopeKey(type: ReaderType, scope: Scope, book: Pick<Book, 'id' | 'series_id'>): string | null {
  if (scope === 'type') return `type:${type}`
  if (scope === 'series') return book.series_id == null ? null : `series:${book.series_id}`
  return `book:${book.id}`
}

export function readerType(kind: Library['kind']): ReaderType {
  return kind === 'manga' ? 'manga' : kind === 'comic' ? 'comics' : 'books'
}

/** Which engine opens a file format. */
export type EngineKind = 'comic' | 'epub' | 'pdf' | 'unsupported'
export function engineFor(format: string): EngineKind {
  switch (format.toLowerCase()) {
    case 'cbz':
    case 'cbr':
    case 'cb7':
      return 'comic'
    case 'epub':
    case 'mobi':
    case 'azw3':
      return 'epub'
    case 'pdf':
      return 'pdf'
    default:
      return 'unsupported'
  }
}

/** Server answer of GET /reader/settings?book=id. */
export type SettingsResponse = {
  type: ReaderType
  series_id: number | null
  type_settings: unknown
  series_settings: unknown
  book_settings: unknown
}
