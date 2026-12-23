// Word hints ("Word Wise"): a short explanation in small type above rare words of the section on screen.
//
// The hints are drawn into foliate's overlay (an SVG above the iframe, the one that carries search
// highlights), not into the book's text. Wrapping words in <ruby> would change the DOM that foliate
// derives its CFIs from (element indices, text node splits, offsets), so a saved position could land
// elsewhere with hints on or off. The overlay leaves the document untouched: positions, search,
// selection and the double-click lookup work exactly as without hints.
import { dictionaryHints, dictionaryUsable, type DictionaryStatus } from '../../api/dictionary'
import type { Overlayer } from './foliate'

/** Tokens per request; the server takes up to 20000, but a smaller request answers (and draws) sooner. */
export const CHUNK_TOKENS = 3000
/** A sentence longer than this many tokens is split, so that one request always has room for it. */
const MAX_SENTENCE_TOKENS = 400
const OVERLAY_KEY = 'ts-hints'
/** Hint text is this share of the size of the word it explains. */
const SCALE = 0.56
const SLICE_MS = 8

export type HintConfig = {
  /** Two-letter language of the dictionary. */
  lang: string
  /** 1..5, see docs/dictionary.md. */
  level: number
  /** Colour of the hint text (muted ink of the paper). */
  color: string
}

/** Elements whose text is not prose to be explained. */
const BLOCK = 'p, li, blockquote, dd, dt, td, th, figcaption, h1, h2, h3, h4, h5, h6, div, section, article'
const SKIP = 'a, code, pre, kbd, samp, rt, rp, script, style, svg, math, [aria-hidden="true"]'

// The hints of a sentence are asked for once per language, level and sentence text: [token index, hint] pairs.
const cache = new Map<string, [number, string][]>()
const CACHE_MAX = 20000

/** Whether hints can be made for this language: the dictionary is installed and has the frequency data. */
export function hintsReady(list: DictionaryStatus[] | undefined, lang: string) {
  const d = list?.find((x) => x.lang === lang)
  return dictionaryUsable(d) && !!d?.hints
}

/** Lets the browser breathe: the next idle moment, or soon in browsers without requestIdleCallback. */
const idle = () =>
  new Promise<void>((resolve) => {
    if (typeof requestIdleCallback === 'function') requestIdleCallback(() => resolve(), { timeout: 120 })
    else setTimeout(resolve, 16)
  })

type Pos = { node: Text; offset: number }
type Token = { text: string; start: Pos; end: Pos }
/** A sentence of one block of text: all its tokens (words and punctuation, no spaces) in order. */
type Sentence = { tokens: Token[]; key: string }
type Placed = { range: Range; hint: string; size: number }

let canvas: CanvasRenderingContext2D | null = null
const widths = new Map<string, number>()
const FONT = 'system-ui, -apple-system, "Segoe UI", Roboto, sans-serif'
function textWidth(text: string, size: number) {
  const key = `${size}|${text}`
  let w = widths.get(key)
  if (w === undefined) {
    canvas ??= document.createElement('canvas').getContext('2d')
    if (canvas) {
      canvas.font = `${size}px ${FONT}`
      w = canvas.measureText(text).width
    } else w = text.length * size * 0.55
    if (widths.size > 5000) widths.clear()
    widths.set(key, w)
  }
  return w
}

/** One section's hints: collects words, asks for hints, draws them. `cancel` stops it (new section, new setting). */
export class HintRun {
  private dead = false
  private abort = new AbortController()
  private placed: Placed[] = []
  private overlayer: Overlayer
  private doc: Document
  private cfg: HintConfig
  private sizes = new WeakMap<Element, number>()

  constructor(overlayer: Overlayer, doc: Document, cfg: HintConfig) {
    this.overlayer = overlayer
    this.doc = doc
    this.cfg = cfg
  }

  cancel() {
    this.dead = true
    this.abort.abort() // the server stops computing hints for a section nobody reads any more
    this.placed = []
    try {
      this.overlayer.remove(OVERLAY_KEY)
    } catch {
      // the section is gone
    }
  }

  /** Same words, new colour. */
  recolor(color: string) {
    this.cfg = { ...this.cfg, color }
    this.draw()
  }

  async start() {
    const sentences = await this.collect()
    if (this.dead || sentences.length === 0) return
    const prefix = `${this.cfg.lang}:${this.cfg.level}:`
    // Requests of a few thousand tokens each, in reading order; the hints of a chunk are drawn when it is answered.
    for (let i = 0; i < sentences.length; ) {
      const chunk: Sentence[] = []
      let n = 0
      for (; i < sentences.length && (chunk.length === 0 || n + sentences[i].tokens.length <= CHUNK_TOKENS); i++) {
        chunk.push(sentences[i])
        n += sentences[i].tokens.length
      }
      const unknown = new Map<string, Sentence>()
      for (const s of chunk) if (!cache.has(prefix + s.key)) unknown.set(s.key, s)
      if (unknown.size > 0) {
        const list = [...unknown.values()]
        let got: [number, number, string][]
        try {
          got = await dictionaryHints(this.cfg.lang, list.map((s) => s.tokens.map((t) => t.text)), this.cfg.level, this.abort.signal)
        } catch {
          return // dictionary missing or the server is away: no hints, no retry loop
        }
        if (this.dead) return
        if (cache.size > CACHE_MAX) cache.clear()
        const by = list.map((): [number, string][] => [])
        for (const [si, ti, hint] of got) by[si]?.push([ti, hint])
        list.forEach((s, k) => cache.set(prefix + s.key, by[k]))
      }
      // Ranges for the hinted words, a slice at a time.
      let t0 = performance.now()
      for (const s of chunk) {
        for (const [ti, hint] of cache.get(prefix + s.key) ?? []) {
          const tok = s.tokens[ti]
          if (!tok) continue
          try {
            const range = this.doc.createRange()
            range.setStart(tok.start.node, tok.start.offset)
            range.setEnd(tok.end.node, tok.end.offset)
            this.placed.push({ range, hint, size: 0 })
          } catch {
            // the text changed under us
          }
        }
        if (performance.now() - t0 > SLICE_MS) {
          await idle()
          if (this.dead) return
          t0 = performance.now()
        }
      }
      this.draw()
    }
  }

  /**
   * The sentences of the section, in reading order, found a slice at a time. The text nodes of one block (a paragraph,
   * a list item...) are joined, so that a sentence can run across inline elements (italics, spans); the block's text is cut
   * into sentences and words with Intl.Segmenter, and every token remembers where it is in the DOM.
   */
  private async collect(): Promise<Sentence[]> {
    const doc = this.doc
    if (!doc.body) return []
    const lang = doc.documentElement.lang || this.cfg.lang
    const segmenter = (granularity: 'word' | 'sentence') => {
      try {
        return new Intl.Segmenter(lang, { granularity })
      } catch {
        return new Intl.Segmenter(this.cfg.lang, { granularity })
      }
    }
    const words = segmenter('word')
    const sents = segmenter('sentence')
    const walker = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT, {
      acceptNode: (n) => (n.parentElement?.closest(SKIP) ? NodeFilter.FILTER_REJECT : /\S/.test((n as Text).data) ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP),
    })
    const out: Sentence[] = []
    let group: Text[] = []
    let block: Element | null = null
    const flush = () => {
      if (group.length) this.sentencesOf(group, words, sents, out)
      group = []
    }
    let t0 = performance.now()
    for (let n = walker.nextNode() as Text | null; n; n = walker.nextNode() as Text | null) {
      const b = n.parentElement?.closest(BLOCK) ?? doc.body
      if (b !== block) {
        flush()
        block = b
      }
      group.push(n)
      if (performance.now() - t0 > SLICE_MS) {
        await idle()
        if (this.dead) return []
        t0 = performance.now()
      }
    }
    flush()
    return out
  }

  /** Cuts the joined text of some text nodes into sentences of tokens. */
  private sentencesOf(nodes: Text[], words: Intl.Segmenter, sents: Intl.Segmenter, out: Sentence[]) {
    const starts: number[] = []
    let full = ''
    for (const n of nodes) {
      starts.push(full.length)
      full += n.data
    }
    // Position in the DOM of an index of `full`; an end index belongs to the node that holds the char before it.
    const at = (idx: number, end: boolean): Pos => {
      const probe = end ? idx - 1 : idx
      let lo = 0
      let hi = starts.length - 1
      while (lo < hi) {
        const mid = (lo + hi + 1) >> 1
        if (starts[mid] <= probe) lo = mid
        else hi = mid - 1
      }
      return { node: nodes[lo], offset: idx - starts[lo] }
    }
    const tokens: { text: string; index: number }[] = []
    for (const w of words.segment(full)) if (/\S/.test(w.segment)) tokens.push({ text: w.segment, index: w.index })
    let k = 0
    for (const sn of sents.segment(full)) {
      const end = sn.index + sn.segment.length
      const toks: Token[] = []
      for (; k < tokens.length && tokens[k].index < end; k++) {
        const t = tokens[k]
        toks.push({ text: t.text, start: at(t.index, false), end: at(t.index + t.text.length, true) })
      }
      for (let j = 0; j < toks.length; j += MAX_SENTENCE_TOKENS) {
        const piece = toks.slice(j, j + MAX_SENTENCE_TOKENS)
        if (piece.some((t) => /\p{L}/u.test(t.text))) out.push({ tokens: piece, key: piece.map((t) => t.text).join('\u241f') })
      }
    }
  }

  private fontSize(el: Element | null) {
    if (!el) return 16
    let v = this.sizes.get(el)
    if (v === undefined) {
      v = Number.parseFloat(this.doc.defaultView?.getComputedStyle(el).fontSize ?? '') || 16
      this.sizes.set(el, v)
    }
    return v
  }

  /**
   * Maps an x position in the document to the [left, right] of the text column it is in (the column's content box,
   * so excluding the gutter and the page's outer padding), or null where there is no such limit (vertical text).
   * Paged: foliate sets the root as one page wide with CSS columns and the next pages overflow to the right (left in rtl).
   * Scrolled: the text is the body, centred.
   */
  private columnBounds(): (x: number) => [number, number] | null {
    const none = () => null
    const view = this.doc.defaultView
    const root = this.doc.documentElement
    if (!view || !this.doc.body) return none
    const cs = view.getComputedStyle(root)
    if (cs.writingMode && !cs.writingMode.startsWith('horizontal')) return none
    const padL = Number.parseFloat(cs.paddingLeft) || 0
    const padR = Number.parseFloat(cs.paddingRight) || 0
    if (cs.columnWidth === 'auto') {
      const b = this.doc.body.getBoundingClientRect()
      const bs = view.getComputedStyle(this.doc.body)
      const l = b.left + (Number.parseFloat(bs.paddingLeft) || 0)
      const rr = b.right - (Number.parseFloat(bs.paddingRight) || 0)
      return rr - l > 40 ? () => [l, rr] : none
    }
    const page = root.getBoundingClientRect().width
    const gap = Number.parseFloat(cs.columnGap) || 0
    const spec = Number.parseFloat(cs.columnWidth) || 0
    const content = page - padL - padR
    if (page < 40 || content < 40 || spec <= 0) return none
    const n = Math.max(1, Math.floor((content + gap) / (spec + gap)))
    const cw = (content - (n - 1) * gap) / n
    const rtl = cs.direction === 'rtl'
    return (x) => {
      const pg = Math.floor(x / page)
      let rel = x - pg * page
      if (rtl) rel = page - rel
      const k = Math.min(n - 1, Math.max(0, Math.floor((rel - (rtl ? padR : padL)) / (cw + gap))))
      const a = (rtl ? padR : padL) + k * (cw + gap)
      return rtl ? [pg * page + page - a - cw, pg * page + page - a] : [pg * page + a, pg * page + a + cw]
    }
  }

  /**
   * Draws every hint centred above its word. A hint that would run into the one before it on the same line is
   * left out: the layout of the book is not changed to make room, so crowded places stay unexplained.
   */
  private draw() {
    if (this.dead) return
    const { color } = this.cfg
    const list = this.placed
    const fontSize = (el: Element | null) => this.fontSize(el)
    const draw = () => {
      const NS = 'http://www.w3.org/2000/svg'
      const g = document.createElementNS(NS, 'g')
      g.setAttribute('fill', color)
      g.setAttribute('font-family', FONT)
      g.setAttribute('text-anchor', 'middle')
      g.setAttribute('class', 'ts-hints')
      let lastRight = -Infinity
      let lastTop = -Infinity
      const bounds = this.columnBounds()
      for (const p of list) {
        let r: DOMRect | undefined
        try {
          // A word split across lines (hyphenation) has one rect per fragment: the hint goes over the longest one.
          for (const q of p.range.getClientRects()) if (q.width >= 1 && (!r || q.width > r.width + 0.5)) r = q
        } catch {
          continue
        }
        if (!r) continue
        const fs = fontSize(p.range.startContainer.parentElement)
        let size = Math.max(7.5, Math.round(fs * SCALE * 10) / 10)
        // Keep the text inside the column it belongs to: shifted sideways, or slightly smaller if it is wider than the column.
        const col = bounds(r.left + r.width / 2)
        let tw = textWidth(p.hint, size)
        if (col && tw > col[1] - col[0]) {
          const shrunk = Math.floor(((size * (col[1] - col[0])) / tw) * 10) / 10
          if (shrunk < Math.max(6.5, size * 0.85)) continue
          size = shrunk
          tw = textWidth(p.hint, size)
        }
        const w = Math.max(tw, r.width)
        let cx = r.left + r.width / 2
        if (col) cx = Math.min(Math.max(cx, col[0] + w / 2), col[1] - w / 2)
        const left = cx - w / 2
        const sameLine = Math.abs(r.top - lastTop) < fs * 0.6
        if (sameLine && left < lastRight + 4) continue
        lastTop = r.top
        lastRight = cx + w / 2
        // Brace: hairline, as wide as the word, tip up towards the hint, ends curling down to the word.
        const bh = Math.max(2.5, size * 0.45)
        const by = r.top + fs * 0.02 // bottom of the brace (the ends), just above the glyphs
        const x0 = r.left + 1
        const x1 = r.right - 1
        const bw = x1 - x0
        if (bw > 2) {
          const h = Math.min(bh, bw / 2.5)
          const c = Math.min(h, bw / 4) // curl size at each end
          const mx = (x0 + x1) / 2
          const ty = by - h // top line
          const f = (n: number) => String(Math.round(n * 10) / 10)
          const d =
            `M${f(x0)} ${f(by)}C${f(x0)} ${f(by - c * 0.6)} ${f(x0 + c * 0.2)} ${f(ty)} ${f(x0 + c)} ${f(ty)}` +
            `H${f(mx - c)}C${f(mx - c * 0.5)} ${f(ty)} ${f(mx)} ${f(ty - h * 0.3)} ${f(mx)} ${f(ty - h * 0.6)}` +
            `C${f(mx)} ${f(ty - h * 0.3)} ${f(mx + c * 0.5)} ${f(ty)} ${f(mx + c)} ${f(ty)}` +
            `H${f(x1 - c)}C${f(x1 - c * 0.2)} ${f(ty)} ${f(x1)} ${f(by - c * 0.6)} ${f(x1)} ${f(by)}`
          const b = document.createElementNS(NS, 'path')
          b.setAttribute('d', d)
          b.setAttribute('fill', 'none')
          b.setAttribute('stroke', color)
          b.setAttribute('stroke-width', f(Math.max(0.6, size * 0.08)))
          b.setAttribute('stroke-linecap', 'round')
          b.setAttribute('stroke-linejoin', 'round')
          g.append(b)
        }
        const t = document.createElementNS(NS, 'text')
        t.setAttribute('x', String(Math.round(cx * 10) / 10))
        t.setAttribute('y', String(Math.round((by - bh * 1.6 - size * 0.16) * 10) / 10))
        t.setAttribute('font-size', String(size))
        t.textContent = p.hint
        g.append(t)
      }
      return g
    }
    try {
      // The overlay calls `draw` again whenever the section is laid out anew.
      this.overlayer.add(OVERLAY_KEY, this.doc.createRange(), draw)
    } catch {
      // the section was unloaded
    }
  }
}
