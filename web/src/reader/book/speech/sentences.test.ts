import assert from 'node:assert/strict'
import { test } from 'node:test'
import { JSDOM } from 'jsdom'
import { MAX_PASSAGE, MAX_SPOKEN, passageSizes, piecesOf, sentencesOf, speakable, splitLong } from './sentences.ts'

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
  assert.deepEqual(langs(page('<p>Hallo.</p><p lang="en">This is it.</p>')), ['de-AT', 'en'])
  assert.deepEqual(langs(page('<p>Il est là.</p>', 'fr')), ['fr'])
})

test('a heading marked as English in a German book is German, unless the book names no language', () => {
  const html = '<h1 lang="en" xml:lang="en">Erwachen</h1>'
  assert.equal(sentencesOf(page(html), 'de')[0].lang, 'de')
  assert.equal(sentencesOf(page(html, 'en'), 'de')[0].lang, 'de')
  assert.equal(sentencesOf(page(html), 'de-AT', false)[0].lang, 'en')
})

test('a heading takes the language of its section when the book names the wrong one', () => {
  const doc = page('<h1>Erwachen</h1><p>Es war Nacht, und der Regen fiel auf die Stadt.</p>', 'de')
  assert.deepEqual(sentencesOf(doc, 'en').map((s) => s.lang), ['de', 'de'])
})

test('an inline element gives the language only if it holds the whole text of the block', () => {
  const lang = (html: string) => sentencesOf(page(html), 'de', false)[0].lang
  assert.equal(lang('<p><i lang="en">Hello</i> sagte er.</p>'), 'de')
  assert.equal(lang('<p>\n <i lang="en">Hello there</i>\n</p>'), 'en')
  assert.equal(lang('<p>«<i lang="en">Hello</i>»</p>'), 'en')
  assert.equal(lang('<p lang="fr"><i lang="en">Hello</i> dit-il.</p>'), 'fr')
})

const sizes = (...lengths: (number | [number, number])[]) =>
  passageSizes(lengths.map((l, i) => (Array.isArray(l) ? { text: 'x'.repeat(l[0]), of: l[1] } : { text: 'x'.repeat(l), of: 100 + i })))

test('passages take whole sentences up to 180 characters', () => {
  assert.deepEqual(sizes(89, 90, 50), [2, 1])
  assert.deepEqual(sizes(90, 90, 50), [1, 2])
  assert.deepEqual(sizes(), [])
})

test('a long sentence cut into pieces stays in one passage up to 300 characters', () => {
  assert.deepEqual(sizes(20, [200, 1], [99, 1], 50), [1, 2, 1])
  assert.deepEqual(sizes([200, 1], [100, 1]), [1, 1])
  assert.deepEqual(sizes([150, 1], [149, 1], [100, 1]), [2, 1])
})

test('a short end of a paragraph is appended if the passage stays within 220', () => {
  assert.deepEqual(sizes(180, 39), [2])
  assert.deepEqual(sizes(180, 40), [1, 1])
  assert.deepEqual(sizes(181, 39), [1, 1])
  assert.deepEqual(sizes(175, 10, 10), [3])
})

test('a sentence knows its passage, which never crosses a block', () => {
  const long = `${'wort, '.repeat(45).trim()} ende.`
  const list = sentencesOf(page(`<p>Eins. Zwei.</p><p>Drei.</p><p>${long}</p>`), 'de')
  assert.deepEqual(list.slice(0, 3).map((s) => s.passage), [
    { text: 'Eins. Zwei.', starts: [0, 6], index: 0 },
    { text: 'Eins. Zwei.', starts: [0, 6], index: 1 },
    { text: 'Drei.', starts: [0], index: 0 },
  ])
  assert.equal(list.length, 5)
  assert.ok(long.length <= MAX_PASSAGE && long.length > MAX_SPOKEN)
  assert.equal(list[3].passage.text, long)
  for (const s of list) assert.equal(s.passage.text.slice(s.passage.starts[s.passage.index], s.passage.starts[s.passage.index] + s.text.length), s.text)
})
