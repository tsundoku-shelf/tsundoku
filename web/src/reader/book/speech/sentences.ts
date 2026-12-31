// The text of a section as a list of sentences to be read aloud, each with its place in the document.
// The list only depends on the text, so it is the same for every copy of a section and sentences can be
// addressed by their index.
import { BLOCK, SKIP, sentenceSpans, trimSpan } from '../../marks/passage.ts'
import { blockLanguage } from './language.ts'

/** Some voices of browsers stop after about 15 s: longer sentences are spoken in pieces. */
export const MAX_SPOKEN = 220
/** The voices of the server speak several sentences at once, of this many characters; one long sentence up to MAX_PASSAGE, the server's limit. */
const PASSAGE = 180
export const MAX_PASSAGE = 300
/** A shorter end of a paragraph is not left alone, if it then stays within MAX_SPOKEN. */
const SHORT_REST = 40

/** Sentences of one block that are spoken in one clip. */
export type Passage = {
  readonly text: string
  /** Where each of its sentences begins in `text`. */
  readonly starts: readonly number[]
  /** Which of them this sentence is. */
  readonly index: number
}

/** Not read either; the sanitizer takes most of these out of a shown document (see sanitize.ts). */
const UNSPOKEN = `${SKIP}, svg, noscript, iframe, frame, object, embed, applet`

export type Sentence = {
  /** What is spoken: without soft hyphens, spaces collapsed. */
  readonly text: string
  readonly lang: string
  readonly passage: Passage
  /** A new range over the sentence. */
  readonly range: Range
  /** The text node and offset of character `char` of `text`. */
  point(char: number): [Text, number]
}

/** A piece of a block's text: what is spoken and, per character, where it is in the block. */
export type Spoken = { text: string; map: number[] }

/** Removes soft hyphens and collapses spaces in raw[start, end), remembering where every character came from. */
export function speakable(raw: string, start: number, end: number): Spoken {
  let text = ''
  const map: number[] = []
  let space = -1
  for (let i = start; i < end; i++) {
    const c = raw[i]
    if (c === '\u00ad') continue
    if (/\s/.test(c)) {
      if (text && space < 0) space = i
      continue
    }
    if (space >= 0) {
      text += ' '
      map.push(space)
      space = -1
    }
    text += c
    map.push(i)
  }
  return { text, map }
}

/** Spans of at most `max` characters, cut after punctuation or a dash, else at a space. */
export function splitLong(text: string, max = MAX_SPOKEN): [number, number][] {
  const out: [number, number][] = []
  let start = 0
  while (text.length - start > max) {
    const part = text.slice(start, start + max + 1)
    let cut = 0
    for (const m of part.matchAll(/[,;:](?= )|[–—]| -(?= )/g)) if (m.index < max) cut = m.index + m[0].length
    // A comma right at the beginning would leave a stump.
    if (cut < max / 3) cut = part.lastIndexOf(' ')
    if (cut <= 0) {
      cut = max
      // Not between the two halves of one character.
      if (/[\udc00-\udfff]/.test(text[start + cut])) cut--
    }
    out.push(trimSpan(text, start, start + cut))
    start += cut
    while (text[start] === ' ') start++
  }
  if (start < text.length) out.push([start, text.length])
  return out
}

/**
 * The pieces of a block's text to be spoken one after the other; those without a letter or digit are
 * dropped. `of` is the same for the pieces of one sentence.
 */
export function piecesOf(raw: string, lang?: string): (Spoken & { of: number })[] {
  const out: (Spoken & { of: number })[] = []
  let of = 0
  for (const [a, b] of sentenceSpans(raw, lang)) {
    of++
    const whole = speakable(raw, a, b)
    for (const [from, to] of splitLong(whole.text)) {
      const text = whole.text.slice(from, to)
      if (/[\p{L}\p{N}]/u.test(text)) out.push({ text, map: whole.map.slice(from, to), of })
    }
  }
  return out
}

/** How many of the pieces of a block go into each passage, one space between them. Only depends on the texts. */
export function passageSizes(pieces: readonly { text: string; of: number }[]): number[] {
  const join = (a: number, b: number) => (a ? a + 1 + b : b)
  /** What is kept together: a sentence, or as much of a very long one as fits. */
  const units: { count: number; length: number; of: number }[] = []
  for (const { text, of } of pieces) {
    const last = units.at(-1)
    if (last?.of === of && join(last.length, text.length) <= MAX_PASSAGE) {
      last.count++
      last.length = join(last.length, text.length)
    } else units.push({ count: 1, length: text.length, of })
  }
  const out: number[] = []
  let length = 0
  for (let i = 0; i < units.length; i++) {
    const unit = units[i]
    if (length && join(length, unit.length) <= PASSAGE) {
      length = join(length, unit.length)
      out[out.length - 1] += unit.count
      continue
    }
    const rest = units.slice(i).reduce((n, u) => join(n, u.length), 0)
    if (length && rest < SHORT_REST && join(length, rest) <= MAX_SPOKEN) {
      out[out.length - 1] += units.slice(i).reduce((n, u) => n + u.count, 0)
      break
    }
    length = unit.length
    out.push(unit.count)
  }
  return out
}

type Piece = { node: Text; at: number }

const langOf = (el: Element | null) => {
  for (; el; el = el.parentElement) {
    const l = el.getAttribute('lang') || el.getAttribute('xml:lang')
    if (l) return l
  }
  return ''
}

/** The element that holds all the text of a block: an inline one only if nothing is outside of it. */
function holder(nodes: Piece[]): Element | null {
  const worded = nodes.filter((n) => /[\p{L}\p{N}]/u.test(n.node.data))
  let el = worded[0]?.node.parentElement ?? null
  for (const { node } of worded) while (el && !el.contains(node)) el = el.parentElement
  return el
}

function make({ text, map }: Spoken, nodes: Piece[], lang: string, passage: Passage): Sentence {
  const point = (char: number): [Text, number] => {
    const at = map[Math.max(0, Math.min(map.length - 1, char))]
    let lo = 0
    let hi = nodes.length - 1
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1
      if (nodes[mid].at <= at) lo = mid
      else hi = mid - 1
    }
    const { node, at: start } = nodes[lo]
    return [node, Math.min(node.length, at - start)]
  }
  return {
    text,
    lang,
    passage,
    point,
    get range() {
      const [from, start] = point(0)
      const [to, end] = point(map.length - 1)
      const range = from.ownerDocument.createRange()
      range.setStart(from, start)
      range.setEnd(to, Math.min(to.length, end + 1))
      return range
    },
  }
}

const cache = new WeakMap<Document, Sentence[]>()

/**
 * The sentences of a section in document order; none of them crosses a block. `fallback` is the book's
 * language; `known` is false when the book names none and `fallback` is a guess.
 */
export function sentencesOf(doc: Document, fallback: string, known = true): Sentence[] {
  let out = cache.get(doc)
  if (out) return out
  const body = doc.body ?? doc.querySelector('body')
  // The whole section is better evidence than a heading: with it blocks are compared, not with the book.
  const declared = langOf(body)
  const base = blockLanguage(declared, fallback, body?.textContent ?? '', known)
  const list: Sentence[] = []
  let raw = ''
  let nodes: Piece[] = []
  let br = false
  const flush = () => {
    if (nodes.length && raw.trim()) {
      const lang = blockLanguage(langOf(holder(nodes)), base, raw, known || !!declared)
      // Line ends in the source are plain spaces; the segmenter would take them for the end of a sentence.
      const pieces = piecesOf(raw.replace(/\s/g, ' '), lang)
      let first = 0
      for (const size of passageSizes(pieces)) {
        const own = pieces.slice(first, (first += size))
        const text = own.map((p) => p.text).join(' ')
        let at = 0
        const starts = own.map((p) => {
          const start = at
          at += p.text.length + 1
          return start
        })
        own.forEach((p, index) => list.push(make(p, nodes, lang, { text, starts, index })))
      }
    }
    raw = ''
    nodes = []
  }
  const walk = (parent: Node) => {
    for (let n = parent.firstChild; n; n = n.nextSibling) {
      if (n.nodeType === 3) {
        const t = n as Text
        if (t.data.trim()) br = false
        nodes.push({ node: t, at: raw.length })
        raw += t.data
      } else if (n.nodeType === 1) {
        const el = n as Element
        if (el.localName === 'br') {
          // As in textAround: two line breaks in a row are a new paragraph.
          if (br) flush()
          br = true
          raw += ' '
        } else if (el.matches(UNSPOKEN)) continue
        else if (el.matches(BLOCK)) {
          flush()
          walk(el)
          flush()
        } else walk(el)
      }
    }
  }
  if (body) walk(body)
  flush()
  out = list
  cache.set(doc, out)
  return out
}
