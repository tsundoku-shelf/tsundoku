import assert from 'node:assert/strict'
import { test } from 'node:test'
import { sentenceTimes } from './boundaries.ts'

const RATE = 8000
/** Seconds of tone (positive) and silence (negative). */
function sound(...parts: number[]) {
  const out = new Float32Array(Math.round(parts.reduce((n, p) => n + Math.abs(p), 0) * RATE))
  let at = 0
  for (const p of parts) {
    const n = Math.round(Math.abs(p) * RATE)
    if (p > 0) for (let i = 0; i < n; i++) out[at + i] = 0.5 * Math.sin(i / 3)
    at += n
  }
  return out
}
const near = (got: number[], want: number[], by = 0.03) => {
  assert.equal(got.length, want.length)
  got.forEach((t, i) => assert.ok(Math.abs(t - want[i]) <= by, `${got} is not ${want}`))
}
const text = 'x'.repeat(100)

test('a sentence begins shortly before the pause in front of it ends', () => {
  near(sentenceTimes(sound(-0.2, 2, -0.4, 1, -0.4, 1), RATE, text, [0, 50, 75]), [0, 2.55, 3.95])
})

test('short breaks within a sentence are not taken for the longer one between two', () => {
  near(sentenceTimes(sound(1, -0.12, 1.2, -0.5, 1.8), RATE, text, [0, 50]), [0, 2.77])
  // Too short to be a pause at all.
  near(sentenceTimes(sound(1, -0.05, 1), RATE, text, [0, 25]), [0, 0.5125])
})

test('without a fitting pause the estimate from the voiced time is used', () => {
  near(sentenceTimes(sound(4), RATE, text, [0, 25, 75]), [0, 1, 3])
  // The only pause goes to the boundary next to it; the other one is estimated around it.
  near(sentenceTimes(sound(3, -1, 3), RATE, text, [0, 17, 50]), [0, 1.02, 3.95])
  near(sentenceTimes(new Float32Array(RATE), RATE, text, [0, 50]), [0, 0.5])
})
