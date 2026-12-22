// Run with: node --test src/reader/book/secondCover.test.ts   (or `npm test`)
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { findSecondCover } from './secondCover.ts'

const COVER = 'added:cover'

/** A section whose pictures are `hrefs`; null is a text page. */
const page = (id: string, hrefs: string[] | null, linear = 'yes') => ({ id, linear, createDocument: async () => ({ hrefs }) as unknown as Document })

const find = (sections: ReturnType<typeof page>[], coverIndex?: number) =>
  findSecondCover(sections, {
    coverIndex,
    coverId: COVER,
    coverHref: undefined,
    picture: (doc) => {
      const { hrefs } = doc as unknown as { hrefs: string[] | null }
      return hrefs && { hrefs }
    },
  })

test('takes the picture page shown second', async () => {
  const found = await find([page('a', ['1.jpg']), page('b', ['2.jpg']), page('c', null)], 0)
  assert.deepEqual(found, { index: 1, doc: 'b', src: '2.jpg', keepSrc: '1.jpg' })
})

test('skips sections that are not shown, but not the cover', async () => {
  const found = await find([page('a', ['1.jpg'], 'no'), page('b', ['x.jpg'], 'no'), page('c', ['2.jpg'])], 0)
  assert.equal(found?.doc, 'c')
  assert.equal(found?.index, 2)
})

test('page 1 without a single picture has nothing to show', async () => {
  const found = await find([page('a', ['1.jpg', '3.jpg']), page('b', ['2.jpg'])], 0)
  assert.equal(found?.keepSrc, null)
})

test('nothing to offer', async () => {
  assert.equal(await find([page('a', ['1.jpg'])], 0), undefined)
  assert.equal(await find([page('a', ['1.jpg']), page('b', null)], 0), undefined)
  assert.equal(await find([page('a', ['1.jpg']), page('b', ['2.jpg', '3.jpg'])], 0), undefined)
  assert.equal(await find([page('a', null), page('b', ['2.jpg'])]), undefined)
  // Behind the added cover page the next section is the first one of the file.
  assert.equal(await find([page(COVER, ['1.jpg']), page('a', ['2.jpg'])], 0), undefined)
})
