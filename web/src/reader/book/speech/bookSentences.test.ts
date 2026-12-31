import assert from 'node:assert/strict'
import { test } from 'node:test'
import { JSDOM } from 'jsdom'
import { sentencesOfBook } from './bookSentences.ts'
import type { SpokenBook } from './bookText.ts'

const section = (html: string, linear = 'yes') => ({ id: '', size: 0, linear, load: async () => '', createDocument: async () => new JSDOM(`<!doctype html><body>${html}</body>`).window.document })

test('the passages of a book: each once, in reading order, without non-linear sections', async () => {
  const book = {
    metadata: { language: ['de-AT'] },
    loadBlob: () => null,
    sections: [section('<p>Eins. Zwei.</p>'), section('<p>Fußnote.</p>', 'no'), section('<p>Eins. Zwei.</p><p>Drei.</p><p lang="en">The end.</p><h1 lang="en">Drei.</h1>')],
  } as unknown as SpokenBook
  assert.deepEqual(await sentencesOfBook(book), {
    lang: 'de',
    sentences: [
      { lang: 'de-AT', text: 'Eins. Zwei.' },
      { lang: 'de-AT', text: 'Drei.' },
      { lang: 'en', text: 'The end.' },
    ],
  })
  await assert.rejects(sentencesOfBook(book, AbortSignal.abort()))
})
