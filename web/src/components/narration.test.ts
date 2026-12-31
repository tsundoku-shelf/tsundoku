import assert from 'node:assert/strict'
import { test } from 'node:test'
import { sampleSentence } from './narration.ts'

const s = (length: number, lang = 'de-DE', c = 'a') => ({ lang, text: c.repeat(length) })

test('the sample is a sentence of fitting length past the first pages, in the language of the book', () => {
  const sentences = Array.from({ length: 100 }, () => s(10))
  sentences[1] = s(80, 'de-DE', 'title')
  sentences[6] = s(80, 'en')
  sentences[7] = s(201)
  sentences[8] = s(60)
  sentences[9] = s(90)
  assert.equal(sampleSentence({ lang: 'de', sentences }), sentences[8])
})

test('without a fitting one it is the longest of the first 50', () => {
  const sentences = Array.from({ length: 60 }, () => s(10))
  sentences[2] = s(40)
  sentences[3] = s(50, 'en')
  sentences[55] = s(300)
  assert.equal(sampleSentence({ lang: 'de', sentences }), sentences[2])
  assert.equal(sampleSentence({ lang: 'fr', sentences }), sentences[3])
  assert.equal(sampleSentence({ lang: 'de', sentences: [] }), undefined)
})
