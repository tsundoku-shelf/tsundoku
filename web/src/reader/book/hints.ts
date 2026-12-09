// Word hints ("Word Wise"): a short explanation in small type above rare words of the section on screen.
//
// The hints are drawn into foliate's overlay (an SVG above the iframe, the one that carries search
// highlights), not into the book's text. Wrapping words in <ruby> would change the DOM that foliate
// derives its CFIs from (element indices, text node splits, offsets), so a saved position could land
// elsewhere with hints on or off. The overlay leaves the document untouched: positions, search,
// selection and the double-click lookup work exactly as without hints.
import { dictionaryHints, type DictionaryStatus } from '../../api'
import type { Overlayer } from './foliate'

export const MAX_WORDS = 2000
const OVERLAY_KEY = 'ts-hints'
const MIN_LETTERS = 3
/** Hint text is this share of the size of the word it explains. */
const SCALE = 0.56
const SLICE_MS = 8

export type HintConfig = {
  /** Two-letter language of the dictionary. */
  lang: string
  /** 1..5, see docs/dictionary.md. */
  level: number
  /** What a hint says: an explanation in `lang`, or the translation into `target`. */
  mode: 'explain' | 'translate'
  /** Language of the translations (mode translate). */
  target: string
  /** Colour of the hint text (muted ink of the paper). */
  color: string
}

/** Elements whose text is not prose to be explained. */
const SKIP = 'a, code, pre, kbd, samp, rt, rp, script, style, svg, math, [aria-hidden="true"]'

// Hints are asked for once per language, level and word; "" remembers a word without hint.
const cache = new Map<string, Map<string, string>>()
const cacheOf = (lang: string, level: number, mode: string, target: string) => {
  const key = `${lang}:${level}:${mode}:${mode === 'translate' ? target : ''}`
  let m = cache.get(key)
  if (!m) cache.set(key, (m = new Map()))
  return m
}

/** Whether hints can be made for this language: the dictionary is installed and has the frequency data. */
export function hintsReady(list: DictionaryStatus[] | undefined, lang: string) {
  const d = list?.find((x) => x.lang === lang)
  return d?.state === 'installed' && d.hints
}

/** Lets the browser breathe: the next idle moment, or soon in browsers without requestIdleCallback. */
const idle = () =>
  new Promise<void>((resolve) => {
    if (typeof requestIdleCallback === 'function') requestIdleCallback(() => resolve(), { timeout: 120 })
    else setTimeout(resolve, 16)
  })

type Occurrence = { node: Text; start: number; end: number; word: string }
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
    const occ = await this.collect()
    if (this.dead || occ.length === 0) return
    const cache = cacheOf(this.cfg.lang, this.cfg.level, this.cfg.mode, this.cfg.target)
    const unknown = [...new Set(occ.map((o) => o.word))].filter((w) => !cache.has(w))
    for (let i = 0; i < unknown.length; i += MAX_WORDS) {
      const batch = unknown.slice(i, i + MAX_WORDS)
      let got: Record<string, string>
      try {
        got = await dictionaryHints(this.cfg.lang, batch, this.cfg.level, this.cfg.mode, this.cfg.target)
      } catch {
        return // dictionary missing or the server is away: no hints, no retry loop
      }
      if (this.dead) return
      for (const w of batch) cache.set(w, got[w] ?? '')
    }
    // Ranges for the hinted words, a slice at a time.
    let t0 = performance.now()
    for (const o of occ) {
      const hint = cache.get(o.word)
      if (!hint) continue
      try {
        const range = this.doc.createRange()
        range.setStart(o.node, o.start)
        range.setEnd(o.node, o.end)
        this.placed.push({ range, hint, size: 0 })
      } catch {
        // the text changed under us
      }
      if (performance.now() - t0 > SLICE_MS) {
        await idle()
        if (this.dead) return
        t0 = performance.now()
      }
    }
    this.draw()
  }

  /** The words of the section, in reading order, found a slice at a time. */
  private async collect(): Promise<Occurrence[]> {
    const doc = this.doc
    if (!doc.body) return []
    let seg: Intl.Segmenter
    try {
      seg = new Intl.Segmenter(doc.documentElement.lang || this.cfg.lang, { granularity: 'word' })
    } catch {
      seg = new Intl.Segmenter(this.cfg.lang, { granularity: 'word' })
    }
    const walker = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT, {
      acceptNode: (n) => (n.parentElement?.closest(SKIP) ? NodeFilter.FILTER_REJECT : /\S/.test((n as Text).data) ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP),
    })
    const out: Occurrence[] = []
    let t0 = performance.now()
    for (let n = walker.nextNode() as Text | null; n; n = walker.nextNode() as Text | null) {
      for (const s of seg.segment(n.data)) {
        if (!s.isWordLike) continue
        const word = s.segment
        if (word.length < MIN_LETTERS || /^[\d\s.,'’-]+$/.test(word)) continue
        out.push({ node: n, start: s.index, end: s.index + word.length, word })
      }
      if (performance.now() - t0 > SLICE_MS) {
        await idle()
        if (this.dead) return []
        t0 = performance.now()
      }
    }
    return out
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
      for (const p of list) {
        let r: DOMRect | undefined
        try {
          r = p.range.getClientRects()[0]
        } catch {
          continue
        }
        if (!r || r.width < 1) continue
        const fs = fontSize(p.range.startContainer.parentElement)
        const size = Math.max(7.5, Math.round(fs * SCALE * 10) / 10)
        const w = Math.max(textWidth(p.hint, size), r.width)
        const cx = r.left + r.width / 2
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
