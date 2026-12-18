// The book engine's brain: owns the foliate paginators, their positions and everything derived from
// them (progress, page numbers, chapters, search). React only renders what it reports.
//
// Why several paginators: foliate-js renders one section per iframe and scrolls it by pages. A page
// turn needs the neighbouring pages to be there already (slide) or to be drawn twice (curl), so the
// controller keeps a ring of three paginators ("slots") that show the previous, the current and the
// next spread, plus a spare for the back of a curling sheet. Turning a page only re-points the
// slot that fell out of the window (usually just a scroll inside an already loaded iframe).
// Slot s shows virtual spread index i when i % 3 === s; the page turner is given the same indices.
import { COVER_ID } from './open'
import { HintRun, type HintConfig } from './hints'
import type { Book, Foliate, Overlayer, Paginator, RelocateDetail, Section, SectionProgressApi, TocItem, TocProgressApi } from './foliate'

export type Loc = { index: number; page: number | 'last' }

export type Geometry = {
  mode: 'pages' | 'scroll'
  cols: 1 | 2
  pageW: number
  pageH: number
  /** Side margin of a page and the margin above and below the text. */
  padX: number
  padY: number
  /** Room kept free beside the text at the left and right edge of the spread (page-edge stacks, book edge). */
  inL: number
  inR: number
  /** Width of the text column when scrolling. */
  measure: number
}

export type FlatToc = { id: number; label: string; href: string; depth: number; index: number; fraction: number }

export type Info = {
  /** Ready for use: the first position is shown. */
  ready: boolean
  chapter: string | null
  chapterId: number | null
  /** Progress at the end of the visible page, 0..1. */
  fraction: number
  /** Estimated page numbers of the visible spread, and of the whole book. */
  page: number
  pageEnd: number
  totalPages: number
  minutesChapter: number | null
  minutesBook: number | null
}

const EMPTY_INFO: Info = { ready: false, chapter: null, chapterId: null, fraction: 0, page: 0, pageEnd: 0, totalPages: 0, minutesChapter: null, minutesBook: null }

/** A press that stays this long (ms) within this many pixels picks a word. */
export const LONG_PRESS_MS = 450
export const LONG_PRESS_SLOP = 8

const BPM_KEY = 'tsundoku.reader.bytesPerMinute'
const DEFAULT_BPM = 1600 // markup bytes per minute, foliate's own default for "one time unit"

/** Browsers that can move an element without reloading its iframes (Chromium). */
const CAN_MOVE = typeof Element !== 'undefined' && 'moveBefore' in Element.prototype

class Slot {
  wrap = document.createElement('div')
  el: Paginator
  /** Where it should be and where it is. */
  want: Loc | null = null
  loc: { index: number; page: number } | null = null
  ready = false
  detail: RelocateDetail | null = null
  overlay: { overlayer: Overlayer; doc: Document; index: number } | null = null
  chain: Promise<void> = Promise.resolve()
  /** Word hints of the section that is loaded. */
  hints: HintRun | null = null
  id: number
  constructor(id: number) {
    this.id = id
    this.el = document.createElement('foliate-paginator') as Paginator
    this.wrap.className = 'bk-wrap'
    this.wrap.append(this.el)
  }
  /** A fresh paginator in a fresh wrapper; a moved iframe would reload and leave foliate confused. */
  rebuild() {
    this.wrap = document.createElement('div')
    this.wrap.className = 'bk-wrap'
    this.el = document.createElement('foliate-paginator') as Paginator
    this.wrap.append(this.el)
    this.want = null
    this.loc = null
    this.ready = false
    this.detail = null
    this.overlay = null
    this.hints?.cancel()
    this.hints = null
    this.chain = Promise.resolve()
  }
}

/** A word picked in the text (double-click, long press) with what the dictionary needs and where to anchor the card. */
export type WordHit = {
  word: string
  sentence: string
  /** Position of the word in `sentence` in characters (code points), or -1 if it was cut off. */
  offset: number
  /** Language of the book (two letters when known). */
  lang: string
  /** On screen, in viewport coordinates. */
  rect: { left: number; top: number; right: number; bottom: number }
  /** Highlights the word in the page until `clear` is called. */
  mark: () => void
  clear: () => void
}

export type SearchHit = { cfi: string; excerpt: { pre: string; match: string; post: string } }
export type SearchGroup = { label: string; index: number; hits: SearchHit[] }

type Options = {
  foliate: Foliate
  book: Book
  onPosition: (cfi: string, fraction: number) => void
  onLink: (href: string, external: boolean) => void
  onKey: (e: KeyboardEvent) => void
  onTap: () => void
  /** A word was picked inside a scrolled section (paged spreads use `wordAt`). */
  onWord?: (hit: WordHit) => void
}

export class BookController {
  readonly book: Book
  readonly rtl: boolean
  readonly slots: Slot[] = [new Slot(0), new Slot(1), new Slot(2)]
  private spareSlot: Slot | null = null
  private park: HTMLElement | null = null
  private foliate: Foliate
  private opts: Options
  private sectionProgress: SectionProgressApi
  private tocProgress: TocProgressApi
  private geo: Geometry | null = null
  private styles: [string, string] | null = null
  private opened = false
  private virt = 3
  private started = false
  private destroyed = false
  private syncTimer = 0
  private listeners = new Set<() => void>()
  private _version = 0
  private _info: Info = EMPTY_INFO
  private bpmCache = new Map<number, number>()
  private bytesPerMinute = DEFAULT_BPM
  private lastSample: { t: number; bytes: number } | null = null
  private hits = new Map<number, string[]>()
  private searchToken = 0
  private hintCfg: HintConfig | null = null
  /** Space above the text of every page, so that the hint above the first line is not clipped (0 without hints). */
  private topInset = 0
  toc: FlatToc[] = []
  /** Object URL of the cover picture; the closed book is drawn from it instead of from the cover section. */
  coverUrl: string | null = null

  private constructor(o: Options, sp: SectionProgressApi, tp: TocProgressApi) {
    this.opts = o
    this.foliate = o.foliate
    this.book = o.book
    this.rtl = o.book.dir === 'rtl'
    this.sectionProgress = sp
    this.tocProgress = tp
    try {
      const v = Number(localStorage.getItem(BPM_KEY))
      if (v >= 500 && v <= 6000) this.bytesPerMinute = v
    } catch {
      // storage unavailable
    }
    this.slots.forEach((s) => this.wire(s))
  }

  static async create(o: Options) {
    const { book, foliate } = o
    const sp = new foliate.SectionProgress(book.sections, 1500, 1600)
    const tp = new foliate.TOCProgress()
    const c = new BookController(o, sp, tp)
    await tp.init({ toc: book.toc ?? [], ids: book.sections.map((s) => s.id), splitHref: book.splitTOCHref.bind(book), getFragment: book.getTOCFragment.bind(book) })
    await c.buildToc()
    if (book.coverIndex !== undefined && book.getCover) {
      try {
        const blob = await book.getCover()
        if (blob?.type.startsWith('image/')) c.coverUrl = URL.createObjectURL(blob)
      } catch {
        // no readable cover image: the cover section is shown as it is
      }
    }
    return c
  }

  // ---- subscription (useSyncExternalStore) ----
  subscribe = (fn: () => void) => {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }
  version = () => this._version
  private notify() {
    this._version++
    this.listeners.forEach((f) => f())
  }
  get info() {
    return this._info
  }

  // ---- setup ----
  private get sections(): Section[] {
    return this.book.sections
  }

  private async buildToc() {
    const out: FlatToc[] = []
    const walk = async (items: TocItem[], depth: number) => {
      for (const it of items) {
        let index = -1
        try {
          const [id] = (await this.book.splitTOCHref(it.href)) ?? []
          index = this.sections.findIndex((s) => s.id === id)
        } catch {
          // unresolvable entry
        }
        out.push({ id: it.id ?? out.length, label: (it.label ?? '').trim(), href: it.href, depth, index, fraction: index >= 0 ? this.sectionProgress.sectionFractions[index] : -1 })
        if (it.subitems?.length) await walk(it.subitems, depth + 1)
      }
    }
    await walk(this.book.toc ?? [], 0)
    this.toc = out
  }

  attach(park: HTMLElement) {
    this.park = park
    for (const s of this.slots) park.append(s.wrap)
  }

  private wire(s: Slot) {
    const el = s.el
    this.wireChapterEdge(el)
    el.addEventListener('relocate', (e) => this.onRelocate(s, (e as CustomEvent<RelocateDetail>).detail))
    el.addEventListener('load', (e) => this.onLoad(s, (e as CustomEvent<{ doc: Document; index: number }>).detail))
    el.addEventListener('create-overlayer', (e) => {
      const d = (e as CustomEvent<{ doc: Document; index: number; attach: (o: Overlayer) => void }>).detail
      const overlayer = new this.foliate.Overlayer()
      d.attach(overlayer)
      // Foliate applies the styles inside its load callback, while it still points at the previous view, so a newly loaded
      // section would stay unstyled (the EPUB's own colours and fonts). It switches views right after this event.
      queueMicrotask(() => {
        if (this.styles && !this.destroyed) el.setStyles(this.styles)
      })
      s.hints?.cancel()
      s.hints = null
      s.overlay = { overlayer, doc: d.doc, index: d.index }
      this.drawHits(s)
      this.paintHints(s)
    })
    // `open` registers a stylesheet transform on the book; one registration is enough.
    if (!this.opened) {
      this.opened = true
      el.open(this.book)
    } else {
      el.bookDir = this.book.dir
      el.sections = this.book.sections
    }
  }

  /**
   * Two columns: the cover page sits alone on the right-hand page, like on the cover of a printed book. A spacer in the
   * first column pushes the cover into the second (a left-to-right book; a right-to-left one already starts on the right).
   */
  private placeCover(doc: Document, index: number) {
    if (index !== this.book.coverIndex) return
    let spacer = doc.querySelector<HTMLElement>('[data-cover-spacer]')
    if (!spacer && doc.body) {
      spacer = doc.createElement('div')
      spacer.setAttribute('data-cover-spacer', '')
      doc.body.prepend(spacer)
    }
    if (!spacer) return
    const two = this.geo?.mode === 'pages' && this.geo.cols === 2 && !this.rtl
    spacer.style.cssText = two ? 'display:block;height:1px;width:1px;break-after:column;' : 'display:none;'
    if (doc.querySelector('img[src^="blob:"]') && doc.body.children.length === 2) {
      // The synthetic cover page: the picture is scaled to fit and centred in both directions.
      doc.body.style.cssText = 'margin:0;padding:0;height:100%;'
      const img = doc.querySelector<HTMLElement>('img')
      if (img) img.style.cssText = 'display:block;width:auto;height:100%;max-width:100%;margin:0 auto;position:relative;top:50%;transform:translateY(-50%);object-fit:contain;object-position:center;break-inside:avoid;'
    }
  }

  private onLoad(_s: Slot, { doc, index }: { doc: Document; index: number }) {
    const lang = this.book.metadata?.language
    this.placeCover(doc, index)
    doc.documentElement.lang ||= (Array.isArray(lang) ? lang[0] : lang) ?? ''
    if (this.rtl && !doc.documentElement.dir) doc.documentElement.dir = 'rtl'
    doc.addEventListener('click', (e) => {
      const a = (e.target as Element | null)?.closest?.('a[href]')
      if (!a) {
        if (this.geo?.mode === 'scroll') this.opts.onTap()
        return
      }
      e.preventDefault()
      this.followLink(index, a.getAttribute('href') ?? '')
    })
    doc.addEventListener('keydown', (e) => this.opts.onKey(e))
    this.wireChapterEdge(doc)
    this.wireWords(doc, index)
  }

  /** Scroll mode: whether the current section is scrolled to its start (-1) or end (1). */
  private atEdge(dir: 1 | -1) {
    const el = this.cur.el
    return dir > 0 ? el.end >= el.viewSize - 2 : el.start <= 2
  }

  private edgeAt = 0

  /** Crosses into the adjacent section (foliate shows one section at a time); a short cooldown keeps momentum from skipping two. */
  private crossEdge(dir: 1 | -1) {
    const now = performance.now()
    const index = this.cur.detail?.index
    // Foliate throws when asked to go past the first or last section.
    if (now < this.edgeAt || index == null || this.adjacent(index, dir) == null) return false
    this.edgeAt = now + 700
    this.scrollBy(dir)
    return true
  }

  /**
   * Scroll mode: wheel or swipe past the end (start) of a section goes on to the next (previous) one, as one continuous
   * scroll would. Momentum that merely arrives at the edge must not switch, so the section has to be at its edge when the
   * gesture starts, or the wheel has to push on for a good while beyond it. `target` is a section document, or the
   * paginator for the margins around the text.
   */
  private wireChapterEdge(target: Document | HTMLElement) {
    // Wheel: a burst ends after a pause; `armed` is whether it began at the edge it is pushing against.
    let last = 0
    let burstDir = 0
    let armed = false
    let over = 0
    target.addEventListener('wheel', (ev) => {
      const e = ev as WheelEvent
      if (this.geo?.mode !== 'scroll' || e.ctrlKey || Math.abs(e.deltaY) < Math.abs(e.deltaX) || !e.deltaY) return
      const dir = e.deltaY > 0 ? 1 : -1
      const now = performance.now()
      if (now - last > 200 || dir !== burstDir) {
        burstDir = dir
        armed = this.atEdge(dir)
        over = 0
      }
      last = now
      if (!this.atEdge(dir)) {
        over = 0
        return
      }
      over += Math.abs(e.deltaY)
      if (over >= (armed ? 30 : 150) && this.crossEdge(dir)) {
        over = 0
        armed = false
      }
    }, { passive: true })

    // Touch: the swipe has to start on a section already at its edge, then drag on past it.
    let y0 = 0
    let edge = 0
    let done = true
    target.addEventListener('touchstart', (ev) => {
      const t = (ev as TouchEvent).touches
      done = t.length !== 1 || this.geo?.mode !== 'scroll'
      if (done) return
      y0 = t[0].clientY
      edge = this.atEdge(1) ? 1 : this.atEdge(-1) ? -1 : 0
    }, { passive: true })
    target.addEventListener('touchmove', (ev) => {
      const t = (ev as TouchEvent).touches
      if (done || !edge || t.length !== 1) return
      const dy = y0 - t[0].clientY
      if (dy * edge > 60 && this.atEdge(edge as 1 | -1)) {
        done = true
        this.crossEdge(edge as 1 | -1)
      }
    }, { passive: true })
  }

  /**
   * Turns word hints on (a config) or off (null); the loaded sections are redone, the ones loaded later follow `hintCfg`.
   * Hints live in the overlay above the text, so the document, and with it every CFI, is the same with or without them.
   */
  setHints(cfg: HintConfig | null) {
    const prev = this.hintCfg
    this.hintCfg = cfg
    if (prev && cfg && prev.lang === cfg.lang && prev.level === cfg.level) {
      if (prev.color !== cfg.color) for (const s of this.spareList()) s.hints?.recolor(cfg.color)
      return
    }
    for (const s of this.spareList()) {
      s.hints?.cancel()
      s.hints = null
      this.paintHints(s)
    }
  }

  private paintHints(s: Slot) {
    const cfg = this.hintCfg
    if (!cfg || !s.overlay || this.destroyed) return
    const { overlayer, doc } = s.overlay
    s.hints = new HintRun(overlayer, doc, cfg)
    const run = s.hints
    void run.start().catch(() => {
      // hints are a nicety; a failure leaves the page as it is
    })
    return run
  }

  /** Language of the book as a two-letter code ("de-DE" becomes "de"), or "" if the book does not say. */
  bookLang(): string {
    const l = this.book.metadata?.language
    const first = (Array.isArray(l) ? l[0] : l) ?? ''
    return first.trim().toLowerCase().split(/[-_]/)[0]
  }

  /**
   * Scrolled sections receive the pointer inside their own document: a double-click (mouse) or a long press (touch, pen)
   * picks the word. Paged spreads are covered by a shield, so the page turner calls `wordAt` there.
   */
  private wireWords(doc: Document, index: number) {
    const pick = (x: number, y: number) => {
      if (this.geo?.mode !== 'scroll') return false
      const hit = this.hitAt(doc, index, x, y)
      if (hit) this.opts.onWord?.(hit)
      return !!hit
    }
    doc.addEventListener('dblclick', (e) => {
      if (pick(e.clientX, e.clientY)) doc.getSelection()?.removeAllRanges()
    })
    let press: { id: number; x: number; y: number; timer: number } | null = null
    let fired = false
    const stop = () => {
      if (press) window.clearTimeout(press.timer)
      press = null
    }
    doc.addEventListener('pointerdown', (e) => {
      stop()
      fired = false
      if (e.pointerType === 'mouse' || !e.isPrimary) return
      const { clientX: x, clientY: y } = e
      press = {
        id: e.pointerId, x, y,
        timer: window.setTimeout(() => {
          press = null
          if (pick(x, y)) {
            fired = true
            doc.getSelection()?.removeAllRanges()
          }
        }, LONG_PRESS_MS),
      }
    })
    doc.addEventListener('pointermove', (e) => {
      if (press && e.pointerId === press.id && Math.hypot(e.clientX - press.x, e.clientY - press.y) > LONG_PRESS_SLOP) stop()
    })
    for (const type of ['pointerup', 'pointercancel']) doc.addEventListener(type, stop)
    // The browser's own menu / selection after a long press would cover the card.
    doc.addEventListener('contextmenu', (e) => {
      if (fired) e.preventDefault()
    })
    doc.addEventListener('selectstart', (e) => {
      if (press === null && fired) e.preventDefault()
    })
  }

  /** The word under a screen point of a paged spread, if any. */
  wordAt(clientX: number, clientY: number): WordHit | null {
    const contents = this.cur.el.getContents()[0]
    const frame = contents?.doc.defaultView?.frameElement
    if (!contents || !frame) return null
    const r = frame.getBoundingClientRect()
    return this.hitAt(contents.doc, contents.index, clientX - r.left, clientY - r.top)
  }

  /** Finds the word at a point in the viewport of a section's document (the point is relative to its iframe). */
  private hitAt(doc: Document, _index: number, x: number, y: number): WordHit | null {
    const frame = doc.defaultView?.frameElement
    if (!frame) return null
    let node: Node | null = null
    let offset = 0
    const d = doc as Document & { caretPositionFromPoint?: (x: number, y: number) => { offsetNode: Node; offset: number } | null }
    if (d.caretPositionFromPoint) {
      const p = d.caretPositionFromPoint(x, y)
      node = p?.offsetNode ?? null
      offset = p?.offset ?? 0
    } else if (doc.caretRangeFromPoint) {
      const c = doc.caretRangeFromPoint(x, y)
      node = c?.startContainer ?? null
      offset = c?.startOffset ?? 0
    }
    if (!node || node.nodeType !== Node.TEXT_NODE) return null
    const text = (node as Text).data
    const lang = doc.documentElement.lang || this.bookLang() || undefined
    let words: Intl.Segmenter
    let sentences: Intl.Segmenter
    try {
      words = new Intl.Segmenter(lang, { granularity: 'word' })
      sentences = new Intl.Segmenter(lang, { granularity: 'sentence' })
    } catch {
      words = new Intl.Segmenter(undefined, { granularity: 'word' })
      sentences = new Intl.Segmenter(undefined, { granularity: 'sentence' })
    }
    let seg: Intl.SegmentData | null = null
    for (const w of words.segment(text)) {
      if (!w.isWordLike) continue
      // The caret sits between characters: at the end of a word it belongs to that word.
      if (offset >= w.index && offset <= w.index + w.segment.length && (seg === null || offset < w.index + w.segment.length)) seg = w
    }
    if (!seg) return null
    const range = doc.createRange()
    range.setStart(node, seg.index)
    range.setEnd(node, seg.index + seg.segment.length)
    // The caret lands on the nearest text even for a tap in empty space; only a tap on the word itself counts.
    const slop = 4
    const onWord = Array.from(range.getClientRects()).some((q) => x >= q.left - slop && x <= q.right + slop && y >= q.top - slop && y <= q.bottom + slop)
    if (!onWord) return null

    // The sentence: the text of the enclosing block, cut at sentence ends.
    const block = (node.parentElement?.closest('p, li, blockquote, dd, dt, td, th, figcaption, h1, h2, h3, h4, h5, h6, div, section, article') ?? doc.body) as Element
    const pre = doc.createRange()
    pre.selectNodeContents(block)
    pre.setEnd(node, seg.index)
    const at = pre.toString().length
    const full = block.textContent ?? ''
    let sentence = seg.segment
    let before = 0 // where the word starts in the sentence, in UTF-16 units
    for (const sn of sentences.segment(full)) {
      if (at >= sn.index && at < sn.index + sn.segment.length) {
        sentence = sn.segment
        before = at - sn.index
        break
      }
    }
    // Whitespace is collapsed and trimmed: the position moves with it.
    const squash = (x: string) => x.replace(/\s+/g, ' ')
    const lead = squash(sentence).length - squash(sentence).trimStart().length
    before = Math.max(0, squash(sentence.slice(0, before)).length - lead)
    sentence = squash(sentence).trim().slice(0, 600)
    const wordPos = before + seg.segment.length <= sentence.length ? Array.from(sentence.slice(0, before)).length : -1

    const fr = frame.getBoundingClientRect()
    const b = range.getBoundingClientRect()
    const key = 'dict-word'
    const slotOf = () => this.spareList().find((sl) => sl.overlay?.doc === doc)?.overlay
    return {
      word: seg.segment,
      sentence,
      offset: wordPos,
      lang: this.bookLang(),
      rect: { left: fr.left + b.left, top: fr.top + b.top, right: fr.left + b.right, bottom: fr.top + b.bottom },
      mark: () => {
        try {
          slotOf()?.overlayer.add(key, range, this.foliate.Overlayer.highlight, { color: '#f5c542' })
        } catch {
          // the section was unloaded
        }
      },
      clear: () => {
        try {
          slotOf()?.overlayer.remove(key)
        } catch {
          // the section was unloaded
        }
      },
    }
  }

  /** The link under a screen point of a paged spread, if any. */
  linkAt(clientX: number, clientY: number): { index: number; href: string } | null {
    const s = this.cur
    const contents = s.el.getContents()[0]
    const frame = contents?.doc.defaultView?.frameElement
    if (!contents || !frame) return null
    const r = frame.getBoundingClientRect()
    const hit = contents.doc.elementFromPoint(clientX - r.left, clientY - r.top)
    const a = hit?.closest?.('a[href]')
    return a ? { index: contents.index, href: a.getAttribute('href') ?? '' } : null
  }

  followLink(index: number, raw: string) {
    const section = this.sections[index]
    const href = section?.resolveHref?.(raw) ?? raw
    if (this.book.isExternal?.(href)) this.opts.onLink(raw, true)
    else void this.jump(href)
  }

  // ---- geometry and style ----
  private spareList() {
    return this.spareSlot ? [...this.slots, this.spareSlot] : this.slots
  }

  setGeometry(g: Geometry) {
    const same = this.geo && JSON.stringify(this.geo) === JSON.stringify(g)
    this.geo = g
    if (same) return
    for (const s of this.spareList()) this.applyGeometry(s)
    if (this.started) this.syncSoon(true)
  }

  private contentsOf(s: Slot) {
    try {
      return s.el.getContents()
    } catch {
      return []
    }
  }

  private applyGeometry(s: Slot) {
    const g = this.geo
    if (!g) return
    const { wrap, el } = s
    if (g.mode === 'pages') {
      const C = g.cols * g.pageW
      // The text lives between the insets; the wrap keeps the full page so turning lines up.
      const Ct = C - g.inL - g.inR
      const gap = 2 * g.padX
      const share = gap / (Ct + gap)
      // Foliate keeps its text area (a grid) narrower than the element by the share of the gap, so the element
      // is made wider by exactly that and centred over the spread.
      const W = Ct / (1 - share) + 2
      wrap.style.cssText = `position:absolute;left:${wrap.style.left || '0px'};top:0;width:${C}px;height:${g.pageH}px;overflow:hidden;`
      el.style.cssText = `position:absolute;top:0;width:${W}px;height:${g.pageH}px;left:${g.inL - (W - Ct) / 2}px;`
      el.removeAttribute('flow')
      el.setAttribute('gap', `${(share * 100).toFixed(4)}%`)
      el.setAttribute('margin', `${g.padY}px`)
      el.setAttribute('max-block-size', `${g.pageH - 2 * g.padY}px`)
      el.setAttribute('max-column-count', String(g.cols))
      el.setAttribute('max-inline-size', `${g.pageW}px`)
    } else {
      wrap.style.cssText = 'position:absolute;left:0;top:0;width:100%;height:100%;overflow:hidden;'
      el.style.cssText = 'position:absolute;inset:0;width:100%;height:100%;'
      el.setAttribute('flow', 'scrolled')
      el.setAttribute('gap', '3%')
      el.setAttribute('margin', `${g.padY}px`)
      el.setAttribute('max-column-count', '1')
      el.setAttribute('max-inline-size', `${g.measure}px`)
    }
    el.setAttribute('top-inset', String(this.topInset))
    for (const c of this.contentsOf(s)) this.placeCover(c.doc, c.index)
    el.render()
    this.bpmCache.clear()
  }

  /** Space in px above the text of each page (paged) or section (scrolled); the loaded paginators lay out anew if it changes. */
  setTopInset(px: number) {
    if (px === this.topInset) return
    this.topInset = px
    for (const s of this.spareList()) s.el.setAttribute('top-inset', String(px))
    if (this.started) this.syncSoon(true)
  }

  setStyles(css: [string, string]) {
    this.styles = css
    for (const s of this.spareList()) s.el.setStyles(css)
    if (this.started) this.syncSoon(true)
  }

  // ---- hosting the paginators in the page ----
  /**
   * Puts a slot's wrapper into `parent`. Where moving keeps the iframes alive (moveBefore) the
   * slot is just moved; elsewhere a loaded paginator would reload and break, so a new one is built
   * and brought back to the same position.
   */
  private adopt(s: Slot, parent: HTMLElement, left: number) {
    if (s.wrap.parentElement !== parent) {
      const loaded = s.detail !== null
      // Also while the section is still loading: a re-attached iframe reloads, and foliate styles only the first load.
      if (!s.wrap.parentNode || (!loaded && !CAN_MOVE)) parent.append(s.wrap)
      else if (CAN_MOVE) (parent as HTMLElement & { moveBefore: (n: Node, r: Node | null) => void }).moveBefore(s.wrap, null)
      else {
        const cfi = s.detail ? this.cfiOf(s.detail) : null
        s.wrap.remove()
        try {
          s.el.destroy()
        } catch {
          // never loaded
        }
        s.rebuild()
        this.wire(s)
        parent.append(s.wrap)
        s.wrap.style.left = `${left}px`
        this.applyGeometry(s)
        if (this.styles) s.el.setStyles(this.styles)
        if (cfi) void this.reshow(s, cfi)
      }
    }
    s.wrap.style.left = `${left}px`
  }

  private async reshow(s: Slot, cfi: string) {
    const r = this.resolve(cfi)
    if (!r) return
    await s.el.goTo({ index: r.index, anchor: (r.anchor as never) ?? 0 })
    s.loc = { index: r.index, page: s.el.page }
    s.ready = true
    if (s === this.cur && this.started) {
      this.afterCurrent(s.detail)
      this.sync(true)
    }
  }

  mount(id: number, host: HTMLElement, left = 0) {
    this.adopt(id === 3 ? this.spare() : this.slots[id], host, left)
  }

  unmount(id: number) {
    const s = id === 3 ? this.spareSlot : this.slots[id]
    if (!s) return
    if (id === 3 && !CAN_MOVE) {
      // The spare is cheap to make again; do not keep a second copy of the section around.
      try {
        s.el.destroy()
      } catch {
        // never loaded
      }
      s.wrap.remove()
      this.spareSlot = null
    } else if (this.park) this.adopt(s, this.park, 0)
  }

  /** The paginator behind the back of a curling sheet; created on first use. */
  private spare() {
    if (!this.spareSlot) {
      const s = new Slot(3)
      this.wire(s)
      this.spareSlot = s
      if (this.geo) this.applyGeometry(s)
      if (this.styles) s.el.setStyles(this.styles)
    }
    return this.spareSlot
  }

  /** Makes the spare show what the slot of spread `i` shows. */
  pointSpare(i: number) {
    const from = this.slots[this.slotOf(i)]
    const s = this.spare()
    if (from.loc) void this.show(s, { index: from.loc.index, page: from.loc.page }, false)
  }

  // ---- slots and windows ----
  slotOf(i: number) {
    return ((i % 3) + 3) % 3
  }
  get cur() {
    return this.slots[this.slotOf(this.virt)]
  }
  get index() {
    return this.virt
  }
  /** A slot with something to show (the current one or a neighbour); others stay hidden. */
  active(id: number) {
    return id === this.slotOf(this.virt) || !!this.slots[id].want
  }
  /** Whether the previous / next spread is ready to be turned to. */
  get nav() {
    if (this.geo?.mode === 'scroll') return { prev: false, next: false }
    const p = this.slots[this.slotOf(this.virt - 1)]
    const n = this.slots[this.slotOf(this.virt + 1)]
    return { prev: !!p.want && p.ready, next: !!n.want && n.ready }
  }

  private show(s: Slot, loc: Loc, force: boolean) {
    s.want = loc
    s.ready = false
    s.chain = s.chain.then(async () => {
      if (this.destroyed || s.want !== loc) return
      if (!force && s.loc && loc.page !== 'last' && s.loc.index === loc.index && s.loc.page === loc.page && s.detail) {
        s.ready = true
        this.notify()
        return
      }
      await s.el.goTo({ index: loc.index, anchor: () => this.anchorOf(s, loc.page) })
      if (s.want === loc) {
        s.loc = { index: loc.index, page: s.el.page }
        s.ready = true
        this.notify()
      }
    })
    return s.chain
  }

  /** Fraction of a section that makes foliate show the given text page. */
  private anchorOf(s: Slot, page: number | 'last') {
    if (page === 'last') return 1
    const text = s.el.pages - 2
    return text <= 1 ? 0 : Math.min(1, Math.max(0, (page - 1) / (text - 1)))
  }

  private adjacent(index: number, dir: 1 | -1) {
    for (let i = index + dir; i >= 0 && i < this.sections.length; i += dir) if (this.sections[i]?.linear !== 'no') return i
    return null
  }

  private step(s: Slot, dir: 1 | -1): Loc | null {
    const loc = s.loc
    if (!loc) return null
    const text = s.el.pages - 2
    if (dir > 0) {
      if (loc.page < text) return { index: loc.index, page: loc.page + 1 }
      const n = this.adjacent(loc.index, 1)
      return n === null ? null : { index: n, page: 1 }
    }
    if (loc.page > 1) return { index: loc.index, page: loc.page - 1 }
    const p = this.adjacent(loc.index, -1)
    return p === null ? null : { index: p, page: 'last' }
  }

  /** Points the two slots next to the current one at the neighbouring spreads. */
  private sync(force: boolean) {
    if (!this.started || this.geo?.mode === 'scroll') return
    const c = this.cur
    c.loc = { index: c.el.getContents()[0]?.index ?? c.loc?.index ?? 0, page: c.el.page }
    for (const dir of [-1, 1] as const) {
      const s = this.slots[this.slotOf(this.virt + dir)]
      const target = this.step(c, dir)
      if (!target) {
        s.want = null
        s.ready = false
      } else if (force || !s.want || s.want.index !== target.index || s.want.page !== target.page) void this.show(s, target, force)
    }
    this.notify()
  }

  private syncSoon(force: boolean) {
    clearTimeout(this.syncTimer)
    this.syncTimer = window.setTimeout(() => this.sync(force), 120)
  }

  // ---- navigation ----
  /** Shows the first position: stored CFI (or "fraction:<0..1>"), or the start of the text. */
  async start(locator: string | null) {
    let target: { index: number; anchor?: unknown } | null = null
    if (locator?.startsWith('fraction:')) {
      // Not a CFI (e.g. set by a Kobo e-reader): jump to the stored share of the book.
      const f = Number.parseFloat(locator.slice('fraction:'.length))
      if (f > 0 && f <= 1) target = this.resolve({ fraction: f })
    } else if (locator) target = this.resolve(locator)
    // A book that was never opened starts at its cover page.
    if (!target && (!locator || locator.startsWith('fraction:')) && this.book.coverIndex !== undefined) target = { index: this.book.coverIndex }
    if (!target) {
      const b = this.book
      const land = b.landmarks?.find((m) => m.type.includes('bodymatter') || m.type.includes('text'))
      target = (land && this.resolve(land.href)) || { index: Math.max(0, this.sections.findIndex((s) => s.linear !== 'no')) }
    }
    await this.cur.el.goTo({ index: target.index, anchor: (target.anchor as never) ?? 0 })
    this.started = true
    this.cur.ready = true
    this.afterCurrent(this.cur.detail)
    this.sync(true)
  }

  private resolve(target: string | { fraction: number }): { index: number; anchor?: unknown } | null {
    try {
      if (typeof target !== 'string') {
        const [index, frac] = this.sectionProgress.getSection(target.fraction)
        return { index, anchor: frac }
      }
      if (this.foliate.CFI.isCFI.test(target)) {
        if (this.book.resolveCFI) return this.book.resolveCFI(target)
        const parts = this.foliate.CFI.parse(target)
        const index = this.foliate.CFI.fake.toIndex((parts.parent ?? parts).shift())
        return { index, anchor: (doc: Document) => this.foliate.CFI.toRange(doc, parts) }
      }
      return this.book.resolveHref(target)
    } catch (e) {
      console.warn('cannot resolve', target, e)
      return null
    }
  }

  async jump(target: string | { fraction: number }) {
    const r = this.resolve(target)
    if (!r) return
    this.lastSample = null
    const s = this.cur
    s.ready = false
    s.want = null
    await s.el.goTo({ index: r.index, anchor: (r.anchor as never) ?? 0 })
    s.loc = { index: r.index, page: s.el.page }
    s.want = { index: r.index, page: s.el.page }
    s.ready = true
    this.afterCurrent(s.detail)
    this.sync(true)
  }

  /** The page turner moved to virtual spread `i`. */
  turned(i: number) {
    const from = this.virt
    this.virt = i
    const s = this.cur
    if (s.detail?.range) void s.el.scrollToAnchor(s.detail.range)
    this.afterCurrent(s.detail, i > from)
    this.sync(false)
  }

  /** Scroll mode: step forward or back by a screen. */
  scrollBy(dir: 1 | -1) {
    // Past the first or last section foliate throws and stays locked, so nothing happens there.
    const index = this.cur.detail?.index
    if (this.atEdge(dir) && (index == null || this.adjacent(index, dir) == null)) return
    void (dir > 0 ? this.cur.el.next() : this.cur.el.prev())
  }

  // ---- relocation and progress ----
  private onRelocate(s: Slot, d: RelocateDetail) {
    s.detail = d
    if (s !== this.spareSlot && this.geo?.mode === 'pages') this.measure(s, d)
    if (s === this.cur) {
      if (this.started) this.afterCurrent(d)
      if (d.reason === 'anchor') this.syncSoon(true)
    } else if (s !== this.spareSlot) this.notify()
  }

  /** Bytes of markup per page of a section, to estimate page numbers of the whole book. */
  private measure(s: Slot, d: RelocateDetail) {
    const text = s.el.pages - 2
    const size = this.sectionProgress.sizes[d.index]
    if (text > 0 && size > 0) this.bpmCache.set(d.index, size / (text * (this.geo?.cols ?? 1)))
  }

  private bytesPerPage() {
    let bytes = 0
    let pages = 0
    for (const [index, bpp] of this.bpmCache) {
      const size = this.sectionProgress.sizes[index]
      bytes += size
      pages += size / bpp
    }
    return pages > 0 ? bytes / pages : 0
  }

  private startFraction(d: RelocateDetail) {
    const { sectionFractions, sizes, sizeTotal } = this.sectionProgress
    const size = sizes[d.index] ?? 0
    return sizeTotal > 0 ? sectionFractions[d.index] + ((d.fraction ?? 0) * size) / sizeTotal : 0
  }

  private compute(d: RelocateDetail): Info {
    const { sizeTotal } = this.sectionProgress
    const end = this.sectionProgress.getProgress(d.index, d.fraction ?? 0, d.size ?? 0).fraction
    const start = this.startFraction(d)
    const cols = this.geo?.mode === 'pages' ? this.geo.cols : 1
    const bpp = this.bytesPerPage()
    const totalPages = bpp > 0 ? Math.max(cols, Math.round(sizeTotal / bpp)) : 0
    const page = totalPages ? Math.min(totalPages, Math.round((start * sizeTotal) / bpp / cols) * cols + 1) : 0
    const item = this.tocProgress.getProgress(d.index, d.range) ?? null
    const flat = item ? this.toc.find((t) => t.id === item.id) : undefined
    let chapterEnd = 1
    if (flat) {
      const at = this.toc.indexOf(flat)
      const next = this.toc.slice(at + 1).find((t) => t.fraction > Math.max(flat.fraction, 0) + 1e-9 && t.fraction >= 0)
      chapterEnd = next ? next.fraction : 1
    }
    const bpm = this.bytesPerMinute
    return {
      ready: true,
      chapter: item?.label?.trim() || null,
      chapterId: item?.id ?? null,
      fraction: Math.min(1, end),
      page,
      pageEnd: totalPages ? Math.min(totalPages, page + cols - 1) : 0,
      totalPages,
      minutesChapter: sizeTotal > 0 ? Math.max(0, ((chapterEnd - end) * sizeTotal) / bpm) : null,
      minutesBook: sizeTotal > 0 ? Math.max(0, ((1 - end) * sizeTotal) / bpm) : null,
    }
  }

  private afterCurrent(d: RelocateDetail | null, turned = false) {
    if (!d) return
    this._info = this.compute(d)
    const s = this.cur
    s.loc = { index: d.index, page: s.el.page }
    if (turned) this.learn(d)
    this.notify()
    // The CFI of the start of what is visible resumes at this page.
    try {
      const cfi = this.cfiOf(d)
      this.opts.onPosition(cfi, this._info.fraction)
    } catch (e) {
      console.warn('cfi failed', e)
    }
  }

  private cfiOf(d: RelocateDetail) {
    const { CFI } = this.foliate
    const base = this.sections[d.index].cfi ?? CFI.fake.fromIndex(d.index)
    if (this.sections[d.index].id === COVER_ID) return base
    return d.range ? CFI.joinIndir(base, CFI.fromRange(d.range)) : base
  }

  /** Learns the reading speed from the time between two forward turns. */
  private learn(d: RelocateDetail) {
    const bytes = this.startFraction(d) * this.sectionProgress.sizeTotal
    const now = performance.now()
    const last = this.lastSample
    this.lastSample = { t: now, bytes }
    if (!last || document.visibilityState !== 'visible') return
    const dt = (now - last.t) / 1000
    const db = bytes - last.bytes
    if (dt < 3 || dt > 180 || db <= 0 || db > 30000) return
    const sample = (db / dt) * 60
    this.bytesPerMinute = Math.min(6000, Math.max(500, this.bytesPerMinute * 0.8 + sample * 0.2))
    try {
      localStorage.setItem(BPM_KEY, String(Math.round(this.bytesPerMinute)))
    } catch {
      // storage unavailable
    }
  }

  /** Numbers for the page labels of the spread shown by a slot. */
  labels(id: number): { first: number; second: number; fraction: number; minutes: number | null } | null {
    const s = id === 3 ? this.spareSlot : this.slots[id]
    const d = s?.detail
    if (!s || !d || !this.geo || this.geo.mode !== 'pages') return null
    if (this.sections[d.index]?.id === COVER_ID) return null
    const bpp = this.bytesPerPage()
    const total = bpp > 0 ? Math.max(this.geo.cols, Math.round(this.sectionProgress.sizeTotal / bpp)) : 0
    if (!total) return null
    const first = Math.min(total, Math.round((this.startFraction(d) * this.sectionProgress.sizeTotal) / bpp / this.geo.cols) * this.geo.cols + 1)
    const end = this.sectionProgress.getProgress(d.index, d.fraction ?? 0, d.size ?? 0).fraction
    return { first, second: first + 1 <= total ? first + 1 : 0, fraction: end, minutes: Math.max(0, ((1 - end) * this.sectionProgress.sizeTotal) / this.bytesPerMinute) }
  }

  /** The cover picture when the spread of slot `id` (3 = the spare) is the cover: the book is shown closed then. */
  coverOf(id: number): string | null {
    if (!this.coverUrl || this.geo?.mode !== 'pages') return null
    const s = id === 3 ? this.spareSlot : this.slots[id]
    const index = s?.loc?.index ?? s?.detail?.index
    return index !== undefined && index === this.book.coverIndex ? this.coverUrl : null
  }

  get pagesTotal() {
    return this._info.totalPages
  }

  /** Start of every chapter as a fraction of the book, for the ticks of the progress track. */
  ticks() {
    return this.toc.filter((t) => t.depth === 0 && t.fraction > 0.001 && t.fraction < 0.999).map((t) => t.fraction)
  }

  // ---- search ----
  private drawHits(s: Slot) {
    const o = s.overlay
    if (!o) return
    for (const cfi of this.hits.get(o.index) ?? []) {
      try {
        const r = this.resolve(cfi)
        const range = r?.anchor ? (r.anchor as (d: Document) => Range)(o.doc) : null
        if (range) o.overlayer.add(`search:${cfi}`, range, this.foliate.Overlayer.highlight, { color: '#f5c542' })
      } catch {
        // stale hit
      }
    }
  }

  clearSearch() {
    this.searchToken++
    for (const s of this.slots) {
      for (const cfi of this.hits.get(s.overlay?.index ?? -1) ?? []) s.overlay?.overlayer.remove(`search:${cfi}`)
    }
    this.hits.clear()
  }

  /** Searches the whole book section by section; `onGroup` is called per section with hits. */
  async search(query: string, onGroup: (g: SearchGroup) => void, onProgress: (p: number) => void) {
    this.clearSearch()
    const token = this.searchToken
    const lang = this.book.metadata?.language
    const matcher = this.foliate.searchMatcher(this.foliate.textWalker, { defaultLocale: Array.isArray(lang) ? lang[0] : lang, query })
    const secs = this.sections
    for (let index = 0; index < secs.length; index++) {
      if (token !== this.searchToken) return
      const sec = secs[index]
      if (!sec.createDocument) continue
      const doc = await sec.createDocument()
      const hits: SearchHit[] = []
      for (const { range, excerpt } of matcher(doc, query)) {
        hits.push({ cfi: this.joinCfi(index, range), excerpt })
        if (hits.length >= 200) break
      }
      onProgress((index + 1) / secs.length)
      if (hits.length) {
        this.hits.set(index, hits.map((h) => h.cfi))
        for (const s of this.slots) if (s.overlay?.index === index) this.drawHits(s)
        const item = this.tocProgress.getProgress(index)
        onGroup({ label: item?.label?.trim() ?? '', index, hits })
      }
      await new Promise((r) => setTimeout(r, 0))
    }
  }

  private joinCfi(index: number, range: Range) {
    const { CFI } = this.foliate
    return CFI.joinIndir(this.sections[index].cfi ?? CFI.fake.fromIndex(index), CFI.fromRange(range))
  }

  destroy() {
    this.destroyed = true
    if (this.coverUrl) URL.revokeObjectURL(this.coverUrl)
    this.coverUrl = null
    clearTimeout(this.syncTimer)
    for (const s of this.spareList()) {
      s.hints?.cancel()
      try {
        s.el.destroy()
      } catch {
        // already gone
      }
      s.wrap.remove()
    }
  }
}
