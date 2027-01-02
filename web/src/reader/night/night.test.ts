import assert from 'node:assert/strict'
import { test } from 'node:test'
import { isOn, levels, nextBoundary, parsePrefs, swipeDim, tint, type NightPrefs } from './night.ts'

const prefs = (p: Partial<NightPrefs> = {}): NightPrefs => ({ ...parsePrefs(null), ...p })
/** A local time on a day in March 2026. */
const at = (day: number, h: number, m = 0) => new Date(2026, 2, day, h, m)

test('defaults, garbage and out of range values', () => {
  const defaults = { on: false, at: 0, dim: 50, warm: 30, auto: false, from: '22:00', to: '06:30' }
  assert.deepEqual(parsePrefs(null), defaults)
  for (const raw of ['', 'nope', 'null', '5', '"x"', '[]']) assert.deepEqual(parsePrefs(raw), defaults)
  assert.deepEqual(parsePrefs('{"on":"yes","at":"1","dim":"80","warm":null,"auto":1,"from":"25:00","to":"6:30"}'), defaults)
  assert.deepEqual(parsePrefs('{"dim":400,"warm":-3}'), { ...defaults, dim: 90, warm: 0 })
})

test('without a schedule the switch decides', () => {
  assert.equal(isOn(prefs({ on: true }), at(5, 12)), true)
  assert.equal(isOn(prefs({ on: false }), at(5, 23)), false)
  assert.equal(nextBoundary(prefs(), at(5, 23)), null)
})

test('a schedule over midnight', () => {
  const p = prefs({ auto: true })
  assert.equal(isOn(p, at(5, 21, 59)), false)
  assert.equal(isOn(p, at(5, 22)), true)
  assert.equal(isOn(p, at(6, 3)), true)
  assert.equal(isOn(p, at(6, 6, 30)), false)
  assert.equal(nextBoundary(p, at(5, 23)), at(6, 6, 30).getTime())
  assert.equal(nextBoundary(p, at(6, 7)), at(6, 22).getTime())
})

test('a schedule within one day', () => {
  const p = prefs({ auto: true, from: '13:00', to: '15:00' })
  assert.equal(isOn(p, at(5, 12)), false)
  assert.equal(isOn(p, at(5, 14)), true)
  assert.equal(isOn(p, at(5, 16)), false)
})

test('a switch by hand wins until the next boundary', () => {
  const off = prefs({ auto: true, on: false, at: at(5, 23).getTime() })
  assert.equal(isOn(off, at(5, 23, 30)), false)
  assert.equal(isOn(off, at(6, 6)), false)
  assert.equal(isOn(off, at(6, 22)), true)
  const on = prefs({ auto: true, on: true, at: at(5, 12).getTime() })
  assert.equal(isOn(on, at(5, 21)), true)
  assert.equal(isOn(on, at(5, 23)), true)
  assert.equal(isOn(on, at(6, 7)), false)
})

test('the same start and end is no schedule', () => {
  const p = prefs({ auto: true, from: '10:00', to: '10:00', on: true })
  assert.equal(isOn(p, at(5, 12)), true)
  assert.equal(isOn({ ...p, on: false }, at(5, 10)), false)
  assert.equal(nextBoundary(p, at(5, 12)), null)
})

test('the menus stay readable and the page gets the rest', () => {
  assert.deepEqual(levels(50, 30, false, true), { k: 1, ui: 1, page: 1, warm: 0 })
  for (const [dim, dark, ui] of [[20, true, 0.8], [90, true, 0.6], [90, false, 0.35], [50, false, 0.5]] as const) {
    const l = levels(dim, 30, true, dark)
    assert.ok(Math.abs(l.ui - ui) < 1e-9)
    assert.ok(Math.abs(l.page * l.ui - (1 - dim / 100)) < 1e-9)
    assert.equal(l.warm, 0.3)
  }
  assert.equal(tint(1, 0), 'rgb(255, 255, 255)')
  assert.equal(tint(0.6, 1), 'rgb(153, 119, 69)')
})

test('the edge swipe', () => {
  assert.equal(swipeDim(40, 10, 800), 40)
  assert.equal(swipeDim(40, -16, 800), 40)
  assert.equal(swipeDim(0, 16 + 140, 800), 45)
  assert.equal(swipeDim(45, -(16 + 140), 800), 0)
  assert.equal(swipeDim(0, 2000, 800), 90)
  assert.equal(swipeDim(30, -2000, 800), 0)
  // The whole range takes 260 to 300 px on any screen.
  assert.equal(swipeDim(0, 16 + 260, 360), 90)
  assert.equal(swipeDim(0, 16 + 300, 2000), 90)
})
