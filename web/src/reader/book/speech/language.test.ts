import assert from 'node:assert/strict'
import { test } from 'node:test'
import { blockLanguage } from './language.ts'

test('another language than that of the book needs words that bear it out', () => {
  assert.equal(blockLanguage('en', 'de', 'Erwachen'), 'de')
  assert.equal(blockLanguage('en-GB', 'de', 'It was the best of times.'), 'en-GB')
  assert.equal(blockLanguage('en', 'de', 'Er war in London und sah the Tower.'), 'de')
  // Soft hyphens do not cut words apart.
  assert.equal(blockLanguage('en', 'de', 'W\u00adith\u00adout them'), 'de')
  assert.equal(blockLanguage('en', 'de', 'Th\u00adey'), 'en')
  // A tie is not enough.
  assert.equal(blockLanguage('en', 'de', 'the und'), 'de')
  for (const [lang, text] of [['fr', 'Je ne sais pas.'], ['es', 'No sé por qué.'], ['it', 'Non lo so.'], ['pt', 'Eu não sei.'], ['nl', 'Ik weet het niet.']]) assert.equal(blockLanguage(lang, 'de', text), lang)
})

test('the declared language is believed for the same one, for those without a word list and for a guessed book language', () => {
  assert.equal(blockLanguage('de-CH', 'de', 'Erwachen'), 'de-CH')
  assert.equal(blockLanguage('ja', 'de', '目覚め'), 'ja')
  assert.equal(blockLanguage('de', 'ja', 'Erwachen'), 'de')
  assert.equal(blockLanguage('en', 'de-AT', 'Erwachen', false), 'en')
  assert.equal(blockLanguage('', 'de-AT', 'Erwachen'), 'de-AT')
})
