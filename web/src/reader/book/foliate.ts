// Loads foliate-js (vendored under src/vendor/foliate-js) and describes the parts of it we use.
// Everything is imported dynamically so that the code only ends up in the book engine's chunks.

import type { SecondCover } from './secondCover'

export type Section = {
  id: string
  linear?: string
  size: number
  cfi?: string
  load: () => Promise<string>
  unload?: () => void
  createDocument: () => Promise<Document>
  resolveHref?: (href: string) => string
}

export type TocItem = { id?: number; label: string; href: string; subitems?: TocItem[] }

export type Book = {
  sections: Section[]
  toc?: TocItem[]
  pageList?: TocItem[]
  dir?: 'rtl' | 'ltr'
  metadata?: { title?: string | Record<string, string>; language?: string | string[] }
  landmarks?: { type: string[]; href: string }[]
  transformTarget?: EventTarget
  splitTOCHref: (href: string) => Promise<[string, unknown]> | [string, unknown]
  getTOCFragment: (doc: Document, id: unknown) => Element | null
  resolveHref: (href: string) => { index: number; anchor: (doc: Document) => unknown }
  resolveCFI?: (cfi: string) => { index: number; anchor: (doc: Document) => unknown }
  isExternal?: (uri: string) => boolean
  rendition?: { layout?: string }
  /** EPUB only: the cover image of the book. */
  getCover?: () => Promise<Blob | null>
  /** EPUB only: reads a file of the archive by its path. */
  loadBlob?: (path: string) => Promise<Blob | null> | Blob | null
  /** EPUB only: manifest data; `cover` is the manifest item of the cover image. */
  resources?: { cover?: { href?: string } }
  /** Index of the section that is the cover page (set by open.ts), if the book has one. */
  coverIndex?: number
  /** EPUB only: the picture page shown as page 2, which may be a second cover (set by open.ts). */
  secondCover?: SecondCover
}

export type Anchor = number | ((doc: Document) => unknown)
export type Target = { index: number; anchor?: Anchor; select?: boolean }

export type RelocateDetail = {
  reason: string
  range: Range | null
  index: number
  /** Position in the section (start of the page), 0..1. */
  fraction?: number
  /** Share of the section one page covers (paged mode only). */
  size?: number
}

export type Overlayer = {
  add: (key: string, range: Range, draw: (rects: DOMRectList, options?: object) => Element, options?: object) => void
  remove: (key: string) => void
}

export interface Paginator extends HTMLElement {
  bookDir?: string
  sections: Section[]
  heads: HTMLElement[] | null
  feet: HTMLElement[] | null
  open: (book: Book) => void
  render: () => void
  goTo: (target: Target) => Promise<void>
  scrollToAnchor: (anchor: unknown, select?: boolean) => Promise<void>
  next: (distance?: number) => Promise<void>
  prev: (distance?: number) => Promise<void>
  setStyles: (styles: string | string[]) => void
  getContents: () => { index: number; doc: Document; overlayer?: Overlayer }[]
  destroy: () => void
  readonly page: number
  readonly pages: number
  readonly start: number
  readonly size: number
  readonly end: number
  readonly viewSize: number
}

export type SectionProgressApi = {
  sectionFractions: number[]
  sizes: number[]
  sizeTotal: number
  getProgress: (index: number, fractionInSection: number, pageFraction?: number) => { fraction: number }
  getSection: (fraction: number) => [number, number]
}

export type TocProgressApi = {
  init: (o: { toc: TocItem[]; ids: string[]; splitHref: (href: string) => unknown; getFragment: (doc: Document, id: unknown) => unknown }) => Promise<void>
  getProgress: (index: number, range?: Range | null) => TocItem | null | undefined
}

export type CfiApi = {
  fromRange: (range: Range) => string
  joinIndir: (a: string, b: string) => string
  fake: { fromIndex: (i: number) => string; toIndex: (s: unknown) => number }
  isCFI: RegExp
  parse: (cfi: string) => { parent?: unknown[] } & unknown[]
  toRange: (doc: Document, parts: unknown) => Range
}

export type Foliate = {
  SectionProgress: new (sections: Section[], sizePerLoc: number, sizePerTimeUnit: number) => SectionProgressApi
  TOCProgress: new () => TocProgressApi
  CFI: CfiApi
  Overlayer: { new (): Overlayer & { element: SVGElement }; outline: (rects: DOMRectList, options?: object) => Element; highlight: (rects: DOMRectList, options?: object) => Element }
  searchMatcher: (walker: unknown, opts: Record<string, unknown>) => (doc: Document, query: string) => Iterable<{ range: Range; excerpt: { pre: string; match: string; post: string } }>
  textWalker: unknown
  openBook: (file: File) => Promise<Book>
}

let loading: Promise<Foliate> | null = null

/** Loads the paginator custom element and the helpers; resolves once. */
export function loadFoliate(): Promise<Foliate> {
  loading ??= (async () => {
    const [, progress, cfi, overlayer, search, walker, open] = await Promise.all([
      import('../../vendor/foliate-js/paginator.js'),
      import('../../vendor/foliate-js/progress.js'),
      import('../../vendor/foliate-js/epubcfi.js'),
      import('../../vendor/foliate-js/overlayer.js'),
      import('../../vendor/foliate-js/search.js'),
      import('../../vendor/foliate-js/text-walker.js'),
      import('./open'),
    ])
    return {
      SectionProgress: progress.SectionProgress,
      TOCProgress: progress.TOCProgress,
      CFI: cfi as unknown as CfiApi,
      Overlayer: overlayer.Overlayer,
      searchMatcher: search.searchMatcher,
      textWalker: walker.textWalker,
      openBook: open.openBook,
    } as unknown as Foliate
  })()
  loading.catch(() => (loading = null))
  return loading
}
