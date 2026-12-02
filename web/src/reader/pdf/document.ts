// A PDF.js document plus what the reader needs from it: page sizes (measured lazily, pages may
// differ), text content of pages (cached for the text layer and the search) and destinations.
import type { TextContent } from 'pdfjs-dist/types/src/display/api'
import type { PageInfo } from '../types'
import type { PDFDocumentProxy } from './pdfjs'

type Size = { w: number; h: number }
/**
 * Documents up to this many pages (and, see PdfReader, up to a file size) are measured and have their
 * outline resolved completely in the background. Looking up a page of a big file means reading
 * objects spread over all of it, so for those everything happens on demand.
 */
const SCAN_ALL = 600
const TEXT_CACHE = 24

export type TextItem = { str: string; hasEOL?: boolean }
/** The text items of a page's content (marked content markers have no string). */
export const textItems = (c: TextContent): TextItem[] => c.items.filter((i): i is typeof i & TextItem => 'str' in i)

/** The text of a page as one string, with the range of every text item in it. */
export type PageText = { str: string; starts: number[]; ends: number[]; items: TextItem[] }

export class PdfDoc {
  readonly total: number
  private real = new Map<number, Size>()
  private measuring = new Map<number, Promise<void>>()
  private texts = new Map<number, Promise<TextContent>>()
  private dests = new Map<string, Promise<number | null>>()
  private stopped = false
  private snapshot: { known: number; list: PageInfo[] } | null = null

  readonly proxy: PDFDocumentProxy
  /** Everything may be read ahead: a small document. */
  readonly eager: boolean

  constructor(proxy: PDFDocumentProxy, small: boolean) {
    this.proxy = proxy
    this.total = proxy.numPages
    this.eager = small && this.total <= SCAN_ALL
  }

  /**
   * Size of every page in points (rotation applied); pages not measured yet take the size of page 1.
   * The same array comes back until another page has been measured.
   */
  pages(): PageInfo[] {
    if (this.snapshot?.known !== this.real.size) {
      const first = this.real.get(1) ?? { w: 595, h: 842 }
      const list = Array.from({ length: this.total }, (_, i) => {
        const s = this.real.get(i + 1) ?? first
        return { n: i + 1, width: s.w, height: s.h }
      })
      this.snapshot = { known: this.real.size, list }
    }
    return this.snapshot!.list
  }

  isKnown(n: number) {
    return this.real.has(n)
  }

  /** Measures page n; resolves when it is known. */
  measure(n: number): Promise<void> {
    if (this.real.has(n) || n < 1 || n > this.total) return Promise.resolve()
    let p = this.measuring.get(n)
    if (!p) {
      p = this.proxy
        .getPage(n)
        .then((page) => {
          const vp = page.getViewport({ scale: 1 })
          this.real.set(n, { w: vp.width, h: vp.height })
        })
        .catch(() => {
          this.real.set(n, this.real.get(1) ?? { w: 595, h: 842 })
        })
        .finally(() => this.measuring.delete(n))
      this.measuring.set(n, p)
    }
    return p
  }

  async measureRange(from: number, to: number) {
    const jobs: Promise<void>[] = []
    for (let n = Math.max(1, from); n <= Math.min(this.total, to); n++) jobs.push(this.measure(n))
    await Promise.all(jobs)
  }

  /**
   * Measures the pages in the background (small documents completely, big ones only around the
   * reader, see `nearby`); `onChange` is called now and then while sizes arrive.
   */
  scan(onChange: () => void): () => void {
    let dead = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const flush = () => {
      timer = undefined
      if (!dead) onChange()
    }
    const note = () => {
      timer ??= setTimeout(flush, 250)
    }
    void (async () => {
      if (!this.eager) return
      for (let n = 1; n <= this.total && !dead; n += 4) {
        const before = this.real.size
        await this.measureRange(n, n + 3)
        if (this.real.size !== before) note()
      }
    })()
    return () => {
      dead = true
      clearTimeout(timer)
    }
  }

  /** For big documents: measure the pages around `n`; resolves true when something new was learned. */
  async nearby(n: number): Promise<boolean> {
    if (this.eager) return false
    const before = this.real.size
    await this.measureRange(n - 4, n + 6)
    return this.real.size !== before
  }

  /** Text content of a page (the last few are kept). */
  content(n: number): Promise<TextContent> {
    let p = this.texts.get(n)
    if (p) {
      this.texts.delete(n)
      this.texts.set(n, p)
      return p
    }
    p = this.proxy.getPage(n).then((page) => page.getTextContent())
    p.catch(() => this.texts.delete(n))
    this.texts.set(n, p)
    if (this.texts.size > TEXT_CACHE) this.texts.delete(this.texts.keys().next().value!)
    return p
  }

  async text(n: number): Promise<PageText> {
    const c = await this.content(n)
    return buildText(textItems(c))
  }

  /** Page number (1-based) a destination (a name or an explicit destination array) points to. */
  destPage(dest: unknown): Promise<number | null> {
    const key = typeof dest === 'string' ? `n:${dest}` : JSON.stringify(dest)
    let p = this.dests.get(key)
    if (!p) {
      p = this.resolve(dest).catch(() => null)
      this.dests.set(key, p)
    }
    return p
  }

  private async resolve(dest: unknown): Promise<number | null> {
    const explicit = typeof dest === 'string' ? await this.proxy.getDestination(dest) : Array.isArray(dest) ? dest : null
    if (!explicit || explicit.length === 0) return null
    const target = explicit[0]
    if (Number.isInteger(target)) return Math.min(this.total, Math.max(1, (target as number) + 1))
    if (target && typeof target === 'object') return (await this.proxy.getPageIndex(target)) + 1
    return null
  }

  destroy() {
    this.stopped = true
    void this.proxy.loadingTask.destroy().catch(() => {})
  }

  get destroyed() {
    return this.stopped
  }
}

/** Joins the items of a page; a line end counts as a space, so phrases can be found across lines. */
export function buildText(items: TextItem[]): PageText {
  const starts: number[] = []
  const ends: number[] = []
  let str = ''
  for (const it of items) {
    starts.push(str.length)
    str += it.str
    ends.push(str.length)
    if (it.hasEOL) str += ' '
  }
  return { str, starts, ends, items }
}

/** Positions of `query` in `text` (case-insensitive). */
export function findAll(text: string, query: string): number[] {
  const out: number[] = []
  if (!query) return out
  const hay = text.toLowerCase()
  const needle = query.toLowerCase()
  // Case folding that changes the length would shift the positions; compare as is then.
  const [h, q] = hay.length === text.length ? [hay, needle] : [text, query]
  for (let at = h.indexOf(q); at >= 0; at = h.indexOf(q, at + Math.max(1, q.length))) out.push(at)
  return out
}
