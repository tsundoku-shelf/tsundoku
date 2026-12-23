import assert from 'node:assert/strict'
import { test } from 'node:test'
import { popupLeft, popupPlacement } from './usePopupPosition.ts'

// The limits of the three popups.
const SETS = {
  select: { minHeight: 96, maxHeight: 320 },
  categories: { minHeight: 120, maxHeight: 340 },
  series: { minHeight: 96, maxHeight: 300 },
}
const VH = 800
/** An anchor of 48px at `top`. */
const at = (top: number) => ({ top, bottom: top + 48 })

test('popupPlacement goes below when there is room', () => {
  for (const [name, set] of Object.entries(SETS)) {
    assert.deepEqual(popupPlacement(at(40), 1000, VH, set), { above: false, maxHeight: set.maxHeight, top: 94 }, name)
  }
})

test('popupPlacement goes above when the content does not fit below and there is more room there', () => {
  for (const [name, set] of Object.entries(SETS)) {
    assert.deepEqual(popupPlacement(at(722), 1000, VH, set), { above: true, maxHeight: set.maxHeight, bottom: 84 }, name)
  }
})

test('popupPlacement stays below when a short list fits there', () => {
  for (const [name, set] of Object.entries(SETS)) {
    // 150px below the anchor, 588px above it.
    // The height limit is the room, not the content.
    assert.deepEqual(popupPlacement(at(602), 136, VH, set), { above: false, maxHeight: 136, top: 656 }, name)
  }
})

test('popupPlacement measures the fit against the limit of the popup', () => {
  // 310px below the anchor: enough for the series list, not for the other two.
  const anchor = at(428)
  assert.equal(popupPlacement(anchor, 1000, VH, SETS.series).above, false)
  assert.equal(popupPlacement(anchor, 1000, VH, SETS.select).above, true)
  assert.equal(popupPlacement(anchor, 1000, VH, SETS.categories).above, true)
})

test('popupPlacement keeps the minimum height in a small viewport', () => {
  for (const [name, set] of Object.entries(SETS)) {
    assert.deepEqual(popupPlacement(at(40), 1000, 150, set), { above: false, maxHeight: set.minHeight, top: 94 }, name)
  }
})

test('popupPlacement stays below when both sides are equally short', () => {
  assert.equal(popupPlacement({ top: 100, bottom: 148 }, 320, 248, SETS.select).above, false)
})

test('popupLeft keeps the popup inside the viewport', () => {
  assert.equal(popupLeft(100, 240, 1280), 100)
  assert.equal(popupLeft(0, 240, 1280), 8)
  assert.equal(popupLeft(1200, 240, 1280), 1032)
  // Wider than the viewport: the margin on the left wins.
  assert.equal(popupLeft(100, 500, 390), 8)
})
