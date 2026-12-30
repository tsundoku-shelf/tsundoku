// The book engine's brain: owns the foliate paginators, their positions and everything derived from
// them (progress, page numbers, chapters, search). React only renders what it reports.
//
// Why several paginators: foliate-js renders one section per iframe and scrolls it by pages. A page
// turn needs the neighbouring pages to be there already (slide) or to be drawn twice (curl), so the
// controller keeps a ring of three paginators ("slots") that show the previous, the current and the
// next spread, plus a spare for the back of a curling sheet. Turning a page only re-points the
// slot that fell out of the window (usually just a scroll inside an already loaded iframe).
// Slot s shows virtual spread index i when i % 3 === s; the page turner is given the same indices.
import { watchInput } from '../keepAwake'
import { visibleSpan } from '../scrolled'
import { installTouchMenuGuard } from '../../lib/touchMenu'
import { COVER_ID } from './open'
import { HintRun, type HintConfig } from './hints'
import { sentencesOf, type Sentence } from './speech/sentences'
import type { Pos } from './speech/player'
import { passageAt, startsWithin, textRects, visiblePoint, type Extent } from '../marks/passage'
import type { Mark } from '../marks/useMarks'
import type { Book, Foliate, Overlayer, Paginator, RelocateDetail, Section, SectionProgressApi, TocItem, TocProgressApi } from './foliate'

export type Loc = { index: number; page: number | 'last' }

export type Geometry = {
  mode: 'pages' | 'scroll'
  cols: 1 | 2
  pageW: number
  pageH: number
  /** Side margin of a page, and the margins above and below the text. */
  padX: number
  padTop: number
  padBottom: number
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

/** A mark on a spread and the page it is on (one page: always 'right'). */
export type PlacedMark = { mark: Mark; side: 'left' | 'right' }
/** What lies on the spread of a slot: bookmarks, and notes that belong to the page and not to a passage. */
export type SpreadMarks = { bookmarks: PlacedMark[]; notes: PlacedMark[] }
const NO_MARKS: SpreadMarks = { bookmarks: [], notes: [] }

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
  /** Marks of the loaded section by locator: where they are in its document (null: not found). */
  places = new Map<string, Range | null>()
  /** Highlighted passages in the overlay, by the id of the note. */
  drawn = new Map<string, { locator: string; range: Range }>()
  /** The marks on the spread shown, for the position and the list they were worked out for. */
  onSpread: { detail: RelocateDetail; version: number; marks: SpreadMarks } | null = null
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
    this.forgetMarks()
    this.chain = Promise.resolve()
  }
  /** Another document: nothing that was found in the old one is true any more. */
  forgetMarks() {
    this.places.clear()
    this.drawn.clear()
    this.onSpread = null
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
  /** The word, or the sentence or paragraph around it, for a note: its CFI, its text and where it is on screen. */
  passage: (extent: Extent) => { cfi: string; quote: string; rect: WordHit['rect'] } | null
  /** Highlights that passage in the page; null takes the highlight away. */
  preview: (extent: Extent | null) => void
}

/** How the reader got somewhere: a page turn, a jump, or (scroll mode) moving through the text. */
export type Navigation = 'turn' | 'jump' | 'scroll'
/** Where a spoken place is: on the screen, on the next spread (scroll mode: further down), elsewhere, or not shown at all. */
export type Place = 'visible' | 'next' | 'elsewhere' | 'unknown'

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
  /** Highlighted passages were tapped inside a scrolled section (paged spreads use `notesAt`). */
  onNotes?: (ids: string[], x: number, y: number) => void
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
  private fractionListeners = new Set<(fraction: number) => void>()
  private _version = 0
  private _info: Info = EMPTY_INFO
  private bpmCache = new Map<number, number>()
  private bytesPerMinute = DEFAULT_BPM
  private lastSample: { t: number; bytes: number } | null = null
  private hits = new Map<number, string[]>()
  private searchToken = 0
  private hintCfg: HintConfig | null = null
  private bookmarks: Mark[] = []
  private notes: Mark[] = []
  private marksVersion = 0
  private markColor = '#8f2a2a'
  /** Section and anchor of a locator; null when it points nowhere in this file. */
  private located = new Map<string, { index: number; anchor?: (doc: Document) => unknown } | null>()
  /** Space above the text of every page, so that the hint above the first line is not clipped (0 without hints). */
  private topInset = 0
  /** The sentence being read aloud. */
  private spoken: Pos | null = null
  /** Sentences of sections that no paginator shows, parsed for reading aloud. */
  private spokenCache = new Map<number, Promise<Sentence[]>>()
  private navListeners = new Set<(how: Navigation) => void>()
  private jumping = 0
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
  /** Scroll mode: the position on every scroll event; `info` only follows when the scrolling rests. */
  onScrollFraction = (fn: (fraction: number) => void) => {
    this.fractionListeners.add(fn)
    return () => void this.fractionListeners.delete(fn)
  }
  /** Whether the paginator shows section `index`: while another one loads it has the new index but not yet its layout. */
  private shows(s: Slot, index: number) {
    const c = this.contentsOf(s)[0]
    return !!c && c.index === index && s.overlay?.doc === c.doc
  }

  /**
   * Progress of the book at the end of what is visible, when section `index` of the current slot starts at `fraction`.
   * A paged relocation brings the share of one page; a scrolled one does not, so the paginator is asked.
   */
  private endFraction(index: number, fraction: number, pageSize = 0) {
    const s = this.cur
    if (this.geo?.mode === 'scroll' && this.shows(s, index)) {
      const view = s.el.viewSize
      if (view > 0) [fraction, pageSize] = visibleSpan(fraction * view, s.el.size, view)
    }
    return Math.min(1, this.sectionProgress.getProgress(index, fraction, pageSize).fraction)
  }

  /** The same number `compute` gets from a relocation, read from the paginator itself. */
  private onScroll(s: Slot) {
    if (!this.fractionListeners.size || s !== this.cur || this.geo?.mode !== 'scroll') return
    const c = this.contentsOf(s)[0]
    if (!c || !this.shows(s, c.index)) return
    const view = s.el.viewSize
    if (!(view > 0)) return
    const fraction = this.endFraction(c.index, s.el.start / view)
    this.fractionListeners.forEach((f) => f(fraction))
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
    el.addEventListener('scroll', () => this.onScroll(s))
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
      s.forgetMarks()
      this.drawMarks(s)
      this.drawHits(s)
      this.drawSpeech(s)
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
    // Scroll mode: a click on a noted passage opens the note, unless a second click picks the word.
    let openNote = 0
    doc.addEventListener('dblclick', () => window.clearTimeout(openNote))
    doc.addEventListener('click', (e) => {
      const a = (e.target as Element | null)?.closest?.('a[href]')
      if (!a) {
        if (this.geo?.mode !== 'scroll') return
        const ids = this.notesIn(doc, e.clientX, e.clientY)
        const frame = doc.defaultView?.frameElement?.getBoundingClientRect()
        if (!ids.length || !frame) return this.opts.onTap()
        window.clearTimeout(openNote)
        const open = () => this.opts.onNotes?.(ids, frame.left + e.clientX, frame.top + e.clientY)
        if ((e as PointerEvent).pointerType === 'mouse') openNote = window.setTimeout(open, 280)
        else open()
        return
      }
      e.preventDefault()
      this.followLink(index, a.getAttribute('href') ?? '')
    })
    doc.addEventListener('keydown', (e) => this.opts.onKey(e))
    watchInput(doc)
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
    // The browser's own menu / selection after a long press would cover the card. The menu can come before our
    // timer, and a press on a picture has no use for it either.
    installTouchMenuGuard(doc, { all: true })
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
  private hitAt(doc: Document, index: number, x: number, y: number): WordHit | null {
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
    const wordNode = node as Text
    const { index: from, segment: picked } = seg
    const passage = (extent: Extent) => passageAt(wordNode, from, from + picked.length, extent, lang)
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
      passage: (extent) => {
        const p = passage(extent)
        if (!p) return null
        const at = frame.getBoundingClientRect()
        const q = p.range.getBoundingClientRect()
        return { cfi: this.joinCfi(index, p.range), quote: p.quote, rect: { left: at.left + q.left, top: at.top + q.top, right: at.left + q.right, bottom: at.top + q.bottom } }
      },
      preview: (extent) => {
        try {
          const p = extent && passage(extent)
          if (p) this.paint(slotOf()?.overlayer, 'mark-preview', p.range, true)
          else slotOf()?.overlayer.remove('mark-preview')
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
      // Foliate's margin is the same above and below: it gets the smaller one, the element is moved for the rest.
      const margin = Math.min(g.padTop, g.padBottom)
      const textH = g.pageH - g.padTop - g.padBottom
      el.style.cssText = `position:absolute;top:${g.padTop - margin}px;width:${W}px;height:${textH + 2 * margin}px;left:${g.inL - (W - Ct) / 2}px;`
      el.removeAttribute('flow')
      el.setAttribute('gap', `${(share * 100).toFixed(4)}%`)
      el.setAttribute('margin', `${margin}px`)
      el.setAttribute('max-block-size', `${textH}px`)
      el.setAttribute('max-column-count', String(g.cols))
      el.setAttribute('max-inline-size', `${g.pageW}px`)
    } else {
      wrap.style.cssText = 'position:absolute;left:0;top:0;width:100%;height:100%;overflow:hidden;'
      el.style.cssText = 'position:absolute;inset:0;width:100%;height:100%;'
      el.setAttribute('flow', 'scrolled')
      el.setAttribute('gap', '3%')
      el.setAttribute('margin', `${g.padTop}px`)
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
  /** The section of what is shown now. */
  get section() {
    return this.cur.detail?.index ?? null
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

  /** `byHand` is false for the jumps that follow the voice. */
  async jump(target: string | { fraction: number }, byHand = true) {
    const r = this.resolve(target)
    if (!r) return
    this.lastSample = null
    const s = this.cur
    s.ready = false
    s.want = null
    this.jumping++
    try {
      await s.el.goTo({ index: r.index, anchor: (r.anchor as never) ?? 0 })
    } finally {
      this.jumping--
    }
    s.loc = { index: r.index, page: s.el.page }
    s.want = { index: r.index, page: s.el.page }
    s.ready = true
    this.afterCurrent(s.detail)
    this.sync(true)
    if (byHand) this.navigated('jump')
  }

  /** The page turner moved to virtual spread `i`. */
  turned(i: number) {
    const from = this.virt
    this.virt = i
    const s = this.cur
    if (s.detail?.range) void s.el.scrollToAnchor(s.detail.range)
    this.afterCurrent(s.detail, i > from)
    this.sync(false)
    this.navigated('turn')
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
      // A new layout ('anchor') and a running jump are not the reader moving through the text.
      else if (this.started && this.geo?.mode === 'scroll' && !this.jumping) this.navigated('scroll')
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
    const end = this.endFraction(d.index, d.fraction ?? 0, d.size ?? 0)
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
      fraction: end,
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

  // ---- bookmarks and notes ----
  /** The place shown now, as a mark stores it: the start of what is visible. */
  position(): { locator: string; percent: number; label: string } | null {
    const d = this.cur.detail
    if (!d) return null
    try {
      return { locator: this.cfiOf(d), percent: Math.min(1, this.startFraction(d)), label: this._info.chapter ?? '' }
    } catch (e) {
      console.warn('cfi failed', e)
      return null
    }
  }

  /** Estimated page number of a place, as the page labels count (0 while the length is unknown). */
  pageAt(fraction: number) {
    const total = this._info.totalPages
    const cols = this.geo?.mode === 'pages' ? this.geo.cols : 1
    return total > 0 ? Math.min(total, Math.round((fraction * total) / cols) * cols + 1) : 0
  }

  setMarks(bookmarks: Mark[], notes: Mark[]) {
    this.bookmarks = bookmarks
    this.notes = notes
    this.marksVersion++
    for (const s of this.spareList()) this.drawMarks(s)
    this.notify()
  }

  /** Colour of the highlighted passages. */
  setMarkColor(color: string) {
    if (color === this.markColor) return
    this.markColor = color
    for (const s of this.spareList()) {
      for (const [id, d] of s.drawn) this.paint(s.overlay?.overlayer, `mark:${id}`, d.range)
    }
  }

  private locate(locator: string) {
    let r = this.located.get(locator)
    if (r === undefined) {
      r = null
      try {
        const { CFI } = this.foliate
        if (CFI.isCFI.test(locator)) {
          const t = this.resolve(locator)
          if (t && this.sections[t.index]) r = { index: t.index, anchor: typeof t.anchor === 'function' ? (t.anchor as (doc: Document) => unknown) : undefined }
        }
      } catch {
        // not a place in this file
      }
      this.located.set(locator, r)
    }
    return r
  }

  /** Where a mark is in the document a slot has loaded; null when it is elsewhere or not to be found. */
  private placeOf(s: Slot, locator: string): Range | null {
    const o = s.overlay
    const at = this.locate(locator)
    if (!o || !at || at.index !== o.index) return null
    let range = s.places.get(locator)
    if (range === undefined) {
      range = null
      try {
        const found = at.anchor?.(o.doc)
        if (found && typeof found === 'object' && 'startContainer' in found) range = found as Range
      } catch {
        // the text has changed since (the file was converted again)
      }
      s.places.set(locator, range)
    }
    return range
  }

  /** The highlight of a noted passage: a light tint with a line under it, one shape per line of text. */
  private paint(overlayer: Overlayer | undefined, key: string, range: Range, strong = false) {
    const color = this.markColor
    const draw = (rects: DOMRectList) => {
      const NS = 'http://www.w3.org/2000/svg'
      const g = document.createElementNS(NS, 'g')
      g.setAttribute('fill', color)
      for (const { left, top, width, height } of rects as unknown as DOMRect[]) {
        for (const [y, h, o] of [[top, height, strong ? 0.26 : 0.13], [top + height - 1.5, 1.5, strong ? 0.9 : 0.6]]) {
          const r = document.createElementNS(NS, 'rect')
          r.setAttribute('x', String(left))
          r.setAttribute('y', String(y))
          r.setAttribute('width', String(width))
          r.setAttribute('height', String(h))
          r.setAttribute('fill-opacity', String(o))
          g.append(r)
        }
      }
      return g
    }
    // The overlay asks for the rectangles again after every layout; it needs nothing else of the range.
    overlayer?.add(key, { getClientRects: () => textRects(range) } as unknown as Range, draw)
  }

  /** Brings the highlighted passages of a slot in line with the notes. */
  private drawMarks(s: Slot) {
    const o = s.overlay
    if (!o) return
    const want = new Map<string, { locator: string; range: Range }>()
    for (const m of this.notes) {
      const range = m.quote ? this.placeOf(s, m.locator) : null
      if (range && !range.collapsed) want.set(m.id, { locator: m.locator, range })
    }
    try {
      for (const id of s.drawn.keys()) if (!want.has(id)) o.overlayer.remove(`mark:${id}`)
      for (const [id, w] of want) if (s.drawn.get(id)?.locator !== w.locator) this.paint(o.overlayer, `mark:${id}`, w.range)
    } catch {
      // the section was unloaded
    }
    s.drawn = want
  }

  /** Bookmarks and page notes on the spread of slot `id`. Worked out once per position and list of marks. */
  marksOn(id: number): SpreadMarks {
    const s = this.slots[id]
    const d = s?.detail
    if (!s || !d || !this.geo) return NO_MARKS
    if (s.onSpread?.detail === d && s.onSpread.version === this.marksVersion) return s.onSpread.marks
    const pick = (list: Mark[]) => {
      const out: PlacedMark[] = []
      for (const mark of list) {
        // The cover is one page, whatever its document looks like.
        if (d.index === this.book.coverIndex) {
          if (this.locate(mark.locator)?.index === d.index) out.push({ mark, side: this.rtl && this.geo?.cols === 2 ? 'left' : 'right' })
          continue
        }
        const range = this.placeOf(s, mark.locator)
        if (range && d.range && this.isShown(s, range, d.range)) out.push({ mark, side: this.sideOf(s, range) })
      }
      return out
    }
    const marks = { bookmarks: pick(this.bookmarks), notes: pick(this.notes.filter((m) => !m.quote)) }
    // A new document that has not reported its position yet: ask again.
    if (s.overlay && d.range && d.range.startContainer.ownerDocument === s.overlay.doc) s.onSpread = { detail: d, version: this.marksVersion, marks }
    return marks
  }

  /** Changes when a slot shows another place; marks that come and go in between were set or removed there. */
  placeKey(id: number) {
    const s = this.slots[id]
    return s?.detail ? `${s.detail.index}:${s.detail.fraction ?? 0}` : ''
  }

  /** Where the start of a range is on screen (its first character, or picture). */
  private screenRect(range: Range) {
    const doc = range.startContainer.ownerDocument
    const frame = doc?.defaultView?.frameElement
    const at = doc && visiblePoint(range.startContainer, range.startOffset, doc.body)
    if (!doc || !frame || !at) return null
    const r = doc.createRange()
    if (at[0].nodeType === 3) {
      r.setStart(at[0], at[1])
      r.setEnd(at[0], at[1] + 1)
    } else r.selectNode(at[0])
    const f = frame.getBoundingClientRect()
    const q = r.getBoundingClientRect()
    return { left: f.left + q.left, top: f.top + q.top }
  }

  private isShown(s: Slot, range: Range, visible: Range) {
    if (this.geo?.mode !== 'scroll') return startsWithin(range, visible)
    // A jump puts the line exactly on the upper edge, where foliate no longer counts it as visible: ask the screen.
    const at = this.screenRect(range)
    const box = s.wrap.getBoundingClientRect()
    return !!at && at.top > box.top + this.geo.padTop - 8 && at.top < box.bottom - this.geo.padBottom
  }

  /** The page of a two-page spread a place is on. */
  private sideOf(s: Slot, range: Range): 'left' | 'right' {
    if (this.geo?.mode !== 'pages' || this.geo.cols !== 2) return 'right'
    const box = s.wrap.getBoundingClientRect()
    const at = this.screenRect(range)
    return !at || at.left < box.left + box.width / 2 ? 'left' : 'right'
  }

  /** The notes whose passage is under a screen point of a paged spread, the shortest passage first. */
  notesAt(clientX: number, clientY: number): string[] {
    const o = this.cur.overlay
    const r = o?.doc.defaultView?.frameElement?.getBoundingClientRect()
    return o && r ? this.notesIn(o.doc, clientX - r.left, clientY - r.top) : []
  }

  private notesIn(doc: Document, x: number, y: number): string[] {
    const s = this.spareList().find((sl) => sl.overlay?.doc === doc)
    const hits: { id: string; length: number }[] = []
    for (const [id, { range }] of s?.drawn ?? []) {
      // A little slack between the lines, so that a tap there does not turn the page.
      if (textRects(range).some((q) => x >= q.left && x <= q.right && y >= q.top - 3 && y <= q.bottom + 3)) hits.push({ id, length: range.toString().length })
    }
    return hits.sort((a, b) => a.length - b.length).map((h) => h.id)
  }

  /** Goes to a mark; one that is not in the file any more leads to its share of the book. */
  async jumpToMark(m: Pick<Mark, 'locator' | 'percent'>) {
    const at = this.locate(m.locator)
    let ok = !!at
    if (at?.anchor) {
      try {
        // Tried on the text of the section first: a failure inside the paginator would leave it halfway.
        const doc = this.cur.overlay?.index === at.index ? this.cur.overlay.doc : await this.sections[at.index].createDocument?.()
        if (doc) at.anchor(doc)
      } catch {
        ok = false
      }
    }
    return this.jump(ok ? m.locator : { fraction: m.percent })
  }

  // ---- reading aloud ----
  // A sentence is addressed by (section, index): every slot has its own copy of a section's document.
  onNavigate(fn: (how: Navigation) => void) {
    this.navListeners.add(fn)
    return () => void this.navListeners.delete(fn)
  }

  private navigated(how: Navigation) {
    this.navListeners.forEach((f) => f(how))
  }

  /** The book's language as a full tag, for documents that do not name their own. */
  private get language() {
    const l = this.book.metadata?.language
    return (Array.isArray(l) ? l[0] : l) || navigator.language
  }

  nextSection(index: number, dir: 1 | -1) {
    return this.adjacent(index, dir)
  }

  /** At once for a section a paginator shows, so that the first sentence can be spoken within the click. */
  speechSentences(index: number): Sentence[] | Promise<Sentence[]> {
    const loaded = this.spareList().find((s) => s.overlay?.index === index)?.overlay
    if (loaded) return sentencesOf(loaded.doc, this.language)
    let list = this.spokenCache.get(index)
    if (!list) {
      list = this.parseSection(index).then((doc) => sentencesOf(doc, this.language))
      list.catch(() => this.spokenCache.delete(index))
      this.spokenCache.set(index, list)
      // Only the sections around the one being read are of use.
      if (this.spokenCache.size > 3) this.spokenCache.delete(this.spokenCache.keys().next().value!)
    }
    return list
  }

  private async parseSection(index: number) {
    const section = this.sections[index]
    const doc = await section.createDocument()
    if (!doc.querySelector('parsererror')) return doc
    // Broken XHTML is shown as HTML (see sanitize.ts); read it the same way.
    const file = await this.book.loadBlob?.(section.id)
    return file ? new DOMParser().parseFromString(await file.text(), 'text/html') : doc
  }

  /** Where a character of a sentence is on screen, in the document a slot shows; null if it is not drawn. */
  private spokenRect(s: Slot, sentence: Sentence, char: number): DOMRect | null {
    const frame = s.overlay?.doc.defaultView?.frameElement?.getBoundingClientRect()
    if (!frame) return null
    const [node, offset] = sentence.point(char)
    const range = node.ownerDocument.createRange()
    range.setStart(node, offset)
    range.setEnd(node, Math.min(node.length, offset + 1))
    const r = Array.from(range.getClientRects()).find((q) => q.width > 0 && q.height > 0)
    return r ? new DOMRect(frame.left + r.left, frame.top + r.top, r.width, r.height) : null
  }

  /** Before (-1), on (0) or after (1) the page a slot shows. `floor` is where something covers the screen from below. */
  private sideOfPage(s: Slot, r: DOMRect, floor = Infinity): -1 | 0 | 1 {
    const g = this.geo!
    const box = s.wrap.getBoundingClientRect()
    if (g.mode === 'scroll') {
      if (r.bottom <= box.top + 1) return -1
      return r.bottom <= Math.min(box.bottom, floor) + 1 ? 0 : 1
    }
    // The neighbouring pages begin half a gap or more outside the text area.
    const x = r.left + r.width / 2
    if (x < box.left + g.inL - g.padX / 2) return this.rtl ? 1 : -1
    if (x > box.right - g.inR + g.padX / 2) return this.rtl ? -1 : 1
    return 0
  }

  /**
   * Where reading starts: the first sentence that starts on the visible page, or the one the page is in the middle of.
   * `visible` is false when the page has no text left and the sentence is further on.
   */
  speechStart(): { pos: Pos; visible: boolean } | null {
    const s = this.cur
    const index = this.contentsOf(s)[0]?.index
    if (!this.started || !this.geo || index === undefined || !this.shows(s, index)) return null
    const list = sentencesOf(s.overlay!.doc, this.language)
    const side = (i: number, char: number) => {
      const r = this.spokenRect(s, list[i], char)
      return r ? this.sideOfPage(s, r) : null
    }
    // Binary search for the first sentence that does not end before the page; hidden ones are stepped over.
    let lo = 0
    let hi = list.length
    while (lo < hi) {
      const mid = (lo + hi) >> 1
      let k = mid
      let end: number | null = null
      while (k < hi && (end = side(k, list[k].text.length - 1)) === null) k++
      if (end === -1) lo = k + 1
      else hi = mid
    }
    while (lo < list.length && side(lo, 0) === null) lo++
    if (lo >= list.length) {
      const next = this.adjacent(index, 1)
      return next === null ? null : { pos: { section: next, sentence: 0 }, visible: false }
    }
    if (side(lo, 0) === -1 && lo + 1 < list.length && side(lo + 1, 0) === 0) lo++
    return { pos: { section: index, sentence: lo }, visible: side(lo, 0) !== 1 }
  }

  speechPlace(pos: Pos, char: number, floor?: number): Place {
    if (!this.geo) return 'unknown'
    const look = (s: Slot) => {
      if (s.overlay?.index !== pos.section) return undefined
      const sentence = sentencesOf(s.overlay.doc, this.language)[pos.sentence]
      const r = sentence && this.spokenRect(s, sentence, char)
      return r ? this.sideOfPage(s, r, floor) : null
    }
    const here = look(this.cur)
    if (here === null) return 'unknown'
    if (here === 0) return 'visible'
    if (this.geo.mode === 'scroll') return here === 1 ? 'next' : 'elsewhere'
    return this.nav.next && look(this.slots[this.slotOf(this.virt + 1)]) === 0 ? 'next' : 'elsewhere'
  }

  /** Brings a spoken place on screen (without a page turn). */
  async speechReveal(pos: Pos, char: number) {
    try {
      const sentence = (await this.speechSentences(pos.section))[pos.sentence]
      if (!sentence || this.destroyed) return
      const range = sentence.range
      range.setStart(...sentence.point(char))
      if (this.geo?.mode === 'scroll' && this.shows(this.cur, pos.section) && range.startContainer.ownerDocument === this.cur.overlay?.doc) await this.cur.el.scrollToAnchor(range)
      else await this.jump(this.joinCfi(pos.section, range), false)
    } catch (e) {
      console.warn('cannot show the spoken sentence', e)
    }
  }

  /** Highlights the sentence in every slot that shows its section; null takes the highlight away. */
  showSpeech(pos: Pos | null) {
    this.spoken = pos
    if (!this.destroyed) for (const s of this.spareList()) this.drawSpeech(s)
  }

  private drawSpeech(s: Slot) {
    const o = s.overlay
    if (!o) return
    try {
      const sentence = this.spoken?.section === o.index ? sentencesOf(o.doc, this.language)[this.spoken.sentence] : undefined
      if (!sentence) return o.overlayer.remove('speech')
      const range = sentence.range
      // Like the notes (see paint): one rectangle per line, also across elements.
      o.overlayer.add('speech', { getClientRects: () => textRects(range) } as unknown as Range, this.foliate.Overlayer.highlight, { color: '#4f9de8' })
    } catch {
      // the section was unloaded
    }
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
