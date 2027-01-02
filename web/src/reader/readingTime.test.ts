import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createReadingClock, STARTS_AFTER_MS } from './readingTime.ts'

test('passes after a minute on screen, not before', () => {
  assert.equal(STARTS_AFTER_MS, 60_000)
  const clock = createReadingClock(false, true, 1000)
  assert.equal(clock.remaining(1000), 60_000)
  assert.equal(clock.remaining(60_999), 1)
  assert.equal(clock.remaining(61_000), 0)
})

test('adds up the time on screen over hiding and showing', () => {
  const clock = createReadingClock(false, true, 0)
  clock.hide(20_000)
  clock.show(500_000)
  // A second show must not drop what was counted since the first one.
  clock.show(510_000)
  assert.equal(clock.remaining(520_000), 20_000)
  clock.hide(520_000)
  clock.show(600_000)
  assert.equal(clock.remaining(620_000), 0)
})

test('does not count hidden time, also not after coming back', () => {
  const clock = createReadingClock(false, true, 0)
  clock.hide(10_000)
  clock.hide(100_000)
  assert.equal(clock.remaining(900_000), 50_000)
  clock.show(900_000)
  assert.equal(clock.remaining(900_000), 50_000)
  clock.report(901_000)
  assert.equal(clock.remaining(901_000), 49_000)
})

test('counts hidden time up to a position reported while hidden', () => {
  const clock = createReadingClock(false, true, 0)
  clock.hide(10_000)
  clock.report(40_000)
  assert.equal(clock.remaining(55_000), 20_000)
  clock.report(60_000)
  assert.equal(clock.remaining(60_000), 0)
})

test('counts from the last report on when opened in the background', () => {
  const clock = createReadingClock(false, false, 0)
  clock.report(5000)
  clock.show(300_000)
  assert.equal(clock.remaining(300_000), 55_000)
})

test('stays passed', () => {
  const clock = createReadingClock(false, true, 0)
  clock.hide(70_000)
  clock.show(80_000)
  assert.equal(clock.remaining(80_000), 0)
})

test('a book already started passes at once', () => {
  assert.equal(createReadingClock(true, true, 0).remaining(0), 0)
  assert.equal(createReadingClock(true, false, 0).remaining(0), 0)
})
