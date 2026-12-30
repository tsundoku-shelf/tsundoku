// Passages of a text book: the sentence or paragraph around a word as a DOM range, the rectangles of a range, and
// the question whether a place lies in the visible part of a section. No foliate and no React in here.

export type Extent = 'word' | 'sentence' | 'paragraph'

/** Longest quote (characters); a longer passage is cut. */
export const MAX_QUOTE = 2000

export const BLOCK = 'p, li, blockquote, dd, dt, td, th, figcaption, h1, h2, h3, h4, h5, h6, div, section, article, aside, header, footer, main, ul, ol, dl, table, tr, figure, pre, hr, body'
/** Not part of the running text: code, styles and the readings above characters. */
export const SKIP = 'script, style, template, rt, rp'

type Piece = { node: Text; at: number }

/** The running text around `node`: the text nodes of its block, without blocks nested in it or beside it. */
export function textAround(node: Text): { text: string; pieces: Piece[] } {
  const block = node.parentElement?.closest(BLOCK) ?? node.ownerDocument.body
  let text = ''
  let pieces: Piece[] = []
  let found = false
  let done = false
  let br = false
  const cut = () => {
    if (found) done = true
    else {
      text = ''
      pieces = []
    }
  }
  const walk = (parent: Node) => {
    for (let n = parent.firstChild; n && !done; n = n.nextSibling) {
      if (n.nodeType === 3) {
        const t = n as Text
        if (t.data.trim()) br = false
        if (t === node) found = true
        pieces.push({ node: t, at: text.length })
        text += t.data
      } else if (n.nodeType === 1) {
        const el = n as Element
        if (el.localName === 'br') {
          // One line break separates the lines of a verse, two in a row are a new paragraph.
          if (br) cut()
          br = true
          text += ' '
        } else if (el.matches(BLOCK)) cut()
        else if (!el.matches(SKIP)) walk(el)
      }
    }
  }
  walk(block)
  // Line ends in the source are plain spaces; the segmenter would take them for the end of a sentence.
  return { text: text.replace(/\s/g, ' '), pieces }
}

/** An abbreviation or initial at the end: the full stop is not the end of the sentence. */
const ABBREVIATION = /(?:^|[\s("'„“‚‘«»])(?:Mr|Mrs|Ms|Dr|Prof|St|Hr|Fr|Nr|z\. ?B|d\. ?h|u\. ?a|z|d|\p{Lu})\.\s*$/u

/** The sentences of `text` as spans, which include the spaces after them. */
export function* sentenceSpans(text: string, lang?: string): Generator<[number, number]> {
  let seg: Intl.Segmenter
  try {
    seg = new Intl.Segmenter(lang, { granularity: 'sentence' })
  } catch {
    seg = new Intl.Segmenter(undefined, { granularity: 'sentence' })
  }
  let start = 0
  for (const s of seg.segment(text)) {
    const end = s.index + s.segment.length
    if (end < text.length && ABBREVIATION.test(text.slice(start, end))) continue
    yield [start, end]
    start = end
  }
  if (start < text.length) yield [start, text.length]
}

/** Start and end of the sentence around position `at`, without the spaces around it. */
export function sentenceSpan(text: string, at: number, lang?: string): [number, number] {
  let last: [number, number] = [text.length, text.length]
  for (const [start, end] of sentenceSpans(text, lang)) {
    last = [start, end]
    if (at < end) break
  }
  return trimSpan(text, ...last)
}

export function trimSpan(text: string, start: number, end: number): [number, number] {
  while (start < end && /\s/.test(text[start])) start++
  while (end > start && /\s/.test(text[end - 1])) end--
  return [start, end]
}

/** Cuts a span to at most `max` characters, at a space if there is one near the end. */
export function clipSpan(text: string, start: number, end: number, max = MAX_QUOTE): [number, number] {
  if (end - start <= max) return [start, end]
  const space = text.lastIndexOf(' ', start + max)
  return trimSpan(text, start, space > start + max / 2 ? space : start + max)
}

/** The quote as it is stored: one line, single spaces, no soft hyphens. */
export const tidyQuote = (s: string) => s.replace(/\u00ad/g, '').replace(/\s+/g, ' ').trim().slice(0, MAX_QUOTE)

/** The passage around the word node[start, end): its range and its text. */
export function passageAt(node: Text, start: number, end: number, extent: Extent, lang?: string): { range: Range; quote: string } | null {
  const range = node.ownerDocument.createRange()
  if (extent === 'word') {
    range.setStart(node, start)
    range.setEnd(node, end)
    return { range, quote: tidyQuote(range.toString()) }
  }
  const { text, pieces } = textAround(node)
  const own = pieces.find((p) => p.node === node)
  if (!own) return null
  const span = extent === 'sentence' ? sentenceSpan(text, own.at + start, lang) : trimSpan(text, 0, text.length)
  const [a, b] = clipSpan(text, span[0], span[1])
  // The start belongs to the node it is in, the end to the node it closes.
  const from = pieces.findLast((p) => p.at <= a)
  const to = pieces.findLast((p) => p.at < b)
  if (!from || !to || b <= a) return null
  range.setStart(from.node, Math.min(from.node.length, a - from.at))
  range.setEnd(to.node, Math.min(to.node.length, b - to.at))
  return { range, quote: tidyQuote(text.slice(a, b)) }
}

/**
 * The rectangles of the text in a range, one per line where possible. Range.getClientRects() also lists the boxes of
 * the elements inside, which would paint an <em> twice.
 */
export function textRects(range: Range): DOMRect[] {
  const doc = range.startContainer.ownerDocument
  if (!doc) return []
  const out: DOMRect[] = []
  const add = (node: Text) => {
    const r = doc.createRange()
    r.setStart(node, node === range.startContainer ? range.startOffset : 0)
    r.setEnd(node, node === range.endContainer ? range.endOffset : node.length)
    for (const q of r.getClientRects()) {
      if (q.width < 0.5 || q.height < 0.5) continue
      const last = out[out.length - 1]
      const mid = q.top + q.height / 2
      // Goes on where the last one ended, on the same line: one rectangle.
      if (last && mid > last.top && mid < last.bottom && Math.abs(q.left - last.right) < 2) out[out.length - 1] = new DOMRect(last.left, last.top, q.right - last.left, last.height)
      else if (last && mid > last.top && mid < last.bottom && Math.abs(last.left - q.right) < 2) out[out.length - 1] = new DOMRect(q.left, last.top, last.right - q.left, last.height)
      else out.push(q)
    }
  }
  const root = range.commonAncestorContainer
  if (root.nodeType === 3) add(root as Text)
  else {
    const walker = doc.createTreeWalker(root, 4 /* text */)
    for (let n = walker.nextNode() as Text | null; n; n = walker.nextNode() as Text | null) if (n.data.trim() && range.intersectsNode(n)) add(n)
  }
  return out
}

export type Point = [Node, number]

const MEDIA = 'img, svg, video, picture, canvas, object, hr'

/** Next node in document order; with `skip` without going into `n`. Ends at `root`. */
function after(n: Node, root: Node, skip: boolean): Node | null {
  if (!skip && n.firstChild) return n.firstChild
  for (let c: Node | null = n; c && c !== root; c = c.parentNode) if (c.nextSibling) return c.nextSibling
  return null
}

/**
 * Moves a place forward to the next thing one can see: a character that is not a space, or a picture. Two places that
 * look the same (before a paragraph, before its first word) become equal this way. Null at the end of the section.
 */
export function visiblePoint(node: Node, offset: number, root: Node): Point | null {
  let n: Node | null
  if (node.nodeType === 3) {
    const k = (node as Text).data.slice(offset).search(/\S/)
    if (k >= 0) return [node, offset + k]
    n = after(node, root, true)
  } else if (offset === 0) n = node
  else n = node.childNodes[offset] ?? after(node, root, true)
  while (n) {
    let skip = false
    if (n.nodeType === 3) {
      const k = (n as Text).data.search(/\S/)
      if (k >= 0) return [n, k]
    } else if (n.nodeType === 1) {
      if ((n as Element).matches(MEDIA)) return [n, 0]
      skip = (n as Element).matches('script, style, template')
    }
    n = after(n, root, skip)
  }
  return null
}

function compare(a: Point, b: Point): number {
  if (a[0] === b[0]) return a[1] - b[1]
  return a[0].compareDocumentPosition(b[0]) & 4 /* following */ ? -1 : 1
}

/** Whether the start of `mark` lies in the visible range (its start counts, its end does not). */
export function startsWithin(mark: Range, visible: Range): boolean {
  const root = visible.startContainer.ownerDocument?.body
  if (!root || mark.startContainer.ownerDocument !== root.ownerDocument) return false
  // A page without anything to see: foliate reports the body.
  if (visible.startContainer === root) return mark.startContainer === root
  const from = visiblePoint(visible.startContainer, visible.startOffset, root)
  const at = visiblePoint(mark.startContainer, mark.startOffset, root)
  if (!from || !at || compare(at, from) < 0) return false
  // The range ends in front of an element that is the last visible one: it belongs to the page.
  const { endContainer: end, endOffset } = visible
  let to: Point | null
  if (end.nodeType === 3) to = visiblePoint(end, endOffset, root)
  else {
    const next = after(end, root, true)
    to = next && visiblePoint(next, 0, root)
  }
  return !to || compare(at, to) < 0
}
