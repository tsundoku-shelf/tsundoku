import assert from 'node:assert/strict'
import { test } from 'node:test'
import { scrolledFraction, visibleSpan } from './scrolled.ts'

test('measures the bottom edge of the view', () => {
  assert.equal(scrolledFraction(0, 100, 1000), 0.1)
  assert.equal(scrolledFraction(400, 100, 1000), 0.5)
})

test('is 1 only at the end', () => {
  assert.equal(scrolledFraction(899.5, 100, 1000), 1)
  assert.equal(scrolledFraction(897, 100, 1000), 0.99)
  assert.equal(scrolledFraction(0, 100, 80), 1)
  assert.equal(scrolledFraction(0, 100, 0), 0)
})

test('takes the last pixels of a section as its end', () => {
  assert.deepEqual(visibleSpan(0, 100, 1000), [0, 0.1])
  assert.deepEqual(visibleSpan(898.4, 100, 1000), [1, 0])
  assert.deepEqual(visibleSpan(0, 100, 80), [1, 0])
})
