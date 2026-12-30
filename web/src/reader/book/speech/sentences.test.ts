import assert from 'node:assert/strict'
import { test } from 'node:test'
import { JSDOM } from 'jsdom'
import { MAX_SPOKEN, piecesOf, sentencesOf, speakable, splitLong } from './sentences.ts'

const page = (html: string, lang = '') => new JSDOM(`<!doctype html><html${lang && ` lang="${lang}"`}><body>${html}</body></html>`).window.document
const texts = (html: string) => sentencesOf(page(html), 'de').map((s) => s.text)

test('spoken text loses soft hyphens and extra spaces, and remembers where it came from', () => {
  const raw = '  Vor\u00adlesen   ist\u00a0schön. '
  const { text, map } = speakable(raw, 0, raw.length)
  assert.equal(text, 'Vorlesen ist schön.')
  assert.equal(map.length, text.length)
  for (let i = 0; i < text.length; i++) if (text[i] !== ' ') assert.equal(raw[map[i]], text[i])
})

test('abbreviations and initials do not end a sentence; pieces without letters or digits are dropped', () => {
  assert.deepEqual(piecesOf('Dr. J. Weiß kam z. B. heute. Dann ging er.', 'de').map((p) => p.text), ['Dr. J. Weiß kam z. B. heute.', 'Dann ging er.'])
  assert.deepEqual(piecesOf('* * *', 'de'), [])
})

test('long sentences are cut after punctuation or at a space', () => {
  const long = `${'wort '.repeat(30).trim()}, ${'mehr '.repeat(40).trim()}.`
  const parts = splitLong(long).map(([a, b]) => long.slice(a, b))
  assert.ok(parts.length > 1 && parts.every((p) => p.length <= MAX_SPOKEN))
  assert.ok(parts[0].endsWith(','))
  assert.equal(parts.join(' '), long)
  assert.ok(splitLong('x'.repeat(500)).every(([a, b]) => b - a <= MAX_SPOKEN))
})

test('sentences follow the blocks in document order and never cross one', () => {
  const html = '<h1>Titel</h1>\n<div>Vorweg<p>Erster. Zweiter</p>danach</div><p>Zeile eins,<br>Zeile zwei<br/><br/>Neue Strophe</p><script>nein()</script><p><ruby>漢<rt>kan</rt></ruby>字</p>'
  assert.deepEqual(texts(html), ['Titel', 'Vorweg', 'Erster.', 'Zweiter', 'danach', 'Zeile eins, Zeile zwei', 'Neue Strophe', '漢字'])
})

test('a sentence knows its place in the document', () => {
  const doc = page('<p>Eins. Hier <em>kommt die</em>\n  zwei\u00adte.</p>')
  const s = sentencesOf(doc, 'de')[1]
  assert.equal(s.text, 'Hier kommt die zweite.')
  assert.equal(s.range.toString(), 'Hier <em>kommt die</em>\n  zwei\u00adte.'.replace(/<\/?em>/g, ''))
  const [node, offset] = s.point(s.text.indexOf('die'))
  assert.equal(node.data.slice(offset, offset + 3), 'die')
  const [last, at] = s.point(s.text.indexOf('te.'))
  assert.equal(last.data.slice(at), 'te.')
  assert.equal(sentencesOf(doc, 'de'), sentencesOf(doc, 'de'))
})

test('the language is the closest lang attribute, else that of the book', () => {
  const langs = (doc: Document) => sentencesOf(doc, 'de-AT').map((s) => s.lang)
  assert.deepEqual(langs(page('<p>Hallo.</p><p lang="en">Hello.</p>')), ['de-AT', 'en'])
  assert.deepEqual(langs(page('<p>Bonjour.</p>', 'fr')), ['fr'])
})
