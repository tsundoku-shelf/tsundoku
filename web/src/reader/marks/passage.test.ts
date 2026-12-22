import assert from 'node:assert/strict'
import { test } from 'node:test'
import { JSDOM } from 'jsdom'
import { clipSpan, passageAt, sentenceSpan, startsWithin, tidyQuote, visiblePoint, type Extent } from './passage.ts'

const page = (html: string) => new JSDOM(`<!doctype html><body>${html}</body>`).window.document

/** The text node that contains `word`, and where the word is in it. */
function find(doc: Document, word: string): [Text, number, number] {
  const w = doc.createTreeWalker(doc.body, 4)
  for (let n = w.nextNode() as Text | null; n; n = w.nextNode() as Text | null) {
    const i = n.data.indexOf(word)
    if (i >= 0) return [n, i, i + word.length]
  }
  throw new Error(`no ${word}`)
}
const quote = (html: string, word: string, extent: Extent, lang = 'en') => passageAt(...find(page(html), word), extent, lang)?.quote
const sentence = (text: string, word: string, lang = 'en') => {
  const [a, b] = sentenceSpan(text, text.indexOf(word), lang)
  return text.slice(a, b)
}

test('finds the sentence around a position', () => {
  const s = 'It rained. The old lighthouse  stood alone! Nobody came.'
  assert.equal(sentence(s, 'lighthouse'), 'The old lighthouse  stood alone!')
  assert.equal(sentence(s, 'It'), 'It rained.')
  assert.equal(sentence(s, 'Nobody'), 'Nobody came.')
})

test('an abbreviation does not end the sentence', () => {
  assert.equal(sentence('He left. Then Mr. Harker met Dr. J. Seward there. Night fell.', 'Seward'), 'Then Mr. Harker met Dr. J. Seward there.')
  assert.equal(sentence('Dr. Weiß kam. Es war spät.', 'kam', 'de'), 'Dr. Weiß kam.')
})

test('a sentence goes on through inline elements and source line ends', () => {
  const html = '<p>First one. She read\n  the <em>whole <b>letter</b></em> twice, <a href="#n">slowly</a>. Last one.</p>'
  for (const word of ['She', 'whole', 'letter', 'twice', 'slowly']) assert.equal(quote(html, word, 'sentence'), 'She read the whole letter twice, slowly.')
  assert.equal(quote(html, 'letter', 'word'), 'letter')
  assert.equal(quote(html, 'letter', 'paragraph'), 'First one. She read the whole letter twice, slowly. Last one.')
})

test('the range covers exactly the quote', () => {
  const doc = page('<p>First. A <em>second</em> one here. Third.</p>')
  const p = passageAt(...find(doc, 'one'), 'sentence', 'en')
  assert.equal(p?.range.toString(), 'A second one here.')
})

test('a paragraph ends at blocks and at an empty line', () => {
  const div = '<div>Alone in the div.<p>In a paragraph.</p>After it.</div>'
  assert.equal(quote(div, 'Alone', 'paragraph'), 'Alone in the div.')
  assert.equal(quote(div, 'After', 'paragraph'), 'After it.')
  assert.equal(quote('<div>Verse one,<br>verse two.<br><br>Next stanza.</div>', 'two', 'paragraph'), 'Verse one, verse two.')
  assert.equal(quote('<ul><li>Outer<ul><li>Inner</li></ul></li></ul>', 'Outer', 'paragraph'), 'Outer')
})

test('quotes are tidy and not too long', () => {
  assert.equal(tidyQuote('  a\n b\u00adc '), 'a bc')
  const long = 'word '.repeat(1000)
  const [a, b] = clipSpan(long, 0, long.length)
  assert.ok(b - a <= 2000 && long.slice(a, b).endsWith('word'))
  const q = quote(`<p>${long}</p>`, 'word', 'paragraph') ?? ''
  assert.ok(q.length <= 2000 && q.length > 1900)
})

test('places that look the same are the same', () => {
  const doc = page('<section>\n <p id="p">  Text</p><img></section>')
  const p = doc.getElementById('p')!
  const text = p.firstChild!
  assert.deepEqual(visiblePoint(p, 0, doc.body), [text, 2])
  assert.deepEqual(visiblePoint(doc.body, 0, doc.body), [text, 2])
  assert.deepEqual(visiblePoint(text, 6, doc.body), [doc.querySelector('img'), 0])
  assert.equal(visiblePoint(doc.body, doc.body.childNodes.length, doc.body), null)
})

test('a mark belongs to the page it starts on, and to that one only', () => {
  const doc = page('<p id="a">one two</p>\n<p id="b">three four</p><p id="c">five</p>')
  const at = (id: string, offset?: number) => [offset === undefined ? doc.getElementById(id)! : doc.getElementById(id)!.firstChild!, offset ?? 0] as const
  const range = (from: readonly [Node, number], to = from) => {
    const r = doc.createRange()
    r.setStart(...from)
    r.setEnd(...to)
    return r
  }
  // Page 1 ends within #b; page 2 begins there and ends with the whole of #c (foliate gives the element).
  const one = range(at('a'), at('b', 5))
  const two = range(at('b', 6), at('c'))
  const on = (m: Range) => [startsWithin(m, one), startsWithin(m, two)]
  assert.deepEqual(on(range(at('a', 0))), [true, false])
  assert.deepEqual(on(range(at('b'))), [true, false])
  assert.deepEqual(on(range(at('b', 5))), [false, true]) // the space at the break
  assert.deepEqual(on(range(at('b', 6))), [false, true])
  assert.deepEqual(on(range(at('c', 0), at('c', 4))), [false, true])
})
