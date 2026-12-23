// Run with: node --test src/components/home/logic.test.ts
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { monthBars, numberList, withSection } from './logic.ts'

test('withSection hides and shows one section and keeps the rest', () => {
  assert.deepEqual(withSection(['year'], 'next', false), ['year', 'next'])
  assert.deepEqual(withSection(['year', 'next'], 'year', true), ['next'])
  assert.deepEqual(withSection(['next'], 'next', false), ['next'])
})

test('numberList joins in the language', () => {
  assert.equal(numberList([7], 'de'), '7')
  assert.equal(numberList([7, 9], 'de'), '7 und 9')
  assert.equal(numberList([2, 7, 9.5], 'en'), '2, 7, and 9.5')
})

test('monthBars scales to the highest month and marks only one', () => {
  const bars = monthBars([2, 0, 4, 1, 4, 0, 0, 0, 0, 0, 0, 0], 2026, new Date(2026, 5, 15))
  assert.equal(bars.length, 12)
  assert.equal(bars[0].height, 0.5)
  assert.deepEqual(bars.filter((b) => b.peak).map((b) => b.month), [4])
  assert.deepEqual(bars.filter((b) => b.future).map((b) => b.month), [6, 7, 8, 9, 10, 11])
})

test('monthBars: an empty year has no peak, a past year no future months', () => {
  const bars = monthBars([], 2025, new Date(2026, 0, 1))
  assert.ok(bars.every((b) => !b.peak && !b.future && b.height === 0 && b.value === 0))
})
