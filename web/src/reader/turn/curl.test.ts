import assert from 'node:assert/strict'
import { test } from 'node:test'
import { clampPoint, curlFrame, type CurlSetup, type Pt } from './curl.ts'

const W = 400
const H = 600
const X0 = 500
const T = 40

const setups: CurlSetup[] = ([1, -1] as const).flatMap((sg) => [0, H].map((cy) => ({ sg, W, H, X0, T, cy })))

/** Vertices of a clip polygon in sheet coordinates (x: 0 at the spine, positive on the sheet's side). */
const points = (clip: string, s: CurlSetup): Pt[] =>
  clip
    .slice('polygon('.length, -1)
    .split(', ')
    .map((p) => {
      const [x, y] = p.split(' ').map(parseFloat)
      return clip === 'polygon(0 0, 0 0, 0 0)' ? [0, 0] : [s.sg * (x - s.X0), y - s.T]
    })

const area = (pts: Pt[]) => Math.abs(pts.reduce((sum, a, i) => sum + a[0] * pts[(i + 1) % pts.length][1] - pts[(i + 1) % pts.length][0] * a[1], 0)) / 2

/** Pointer positions all over the reach of the corner. */
const positions = (s: CurlSetup): Pt[] => {
  const out: Pt[] = []
  for (let x = -W; x <= W; x += 25) for (let y = -H / 2; y <= H * 1.5; y += 50) out.push(clampPoint(x, y, s))
  return out
}

test('the back of a single sheet never reaches across the spine', () => {
  for (const s of setups) {
    let overhang = false
    for (const [x, y] of positions(s)) {
      const back = points(curlFrame(s, x, y, false, true).backClip, s)
      for (const q of back) {
        assert.ok(q[0] >= -0.01, `sg ${s.sg}, cy ${s.cy}, pointer ${x},${y}: vertex at x ${q[0]}`)
        if (q[1] < -1 || q[1] > H + 1) overhang = true
      }
    }
    assert.ok(overhang, 'the flap may still stick out above or below the page')
  }
})

test('a completed single turn leaves nothing visible', () => {
  for (const s of setups) {
    const frame = curlFrame(s, -W, s.cy, false, true)
    assert.ok(area(points(frame.backClip, s)) < 0.01)
    assert.ok(area(points(frame.frontClip, s)) < 0.01)
    assert.equal(frame.amount, 0)
  }
})

test('the shadow of a single sheet fades as the fold reaches the spine', () => {
  const s = setups[0]
  // The fold lies at (W + x) / 2; the fade covers the last fifth of the page width.
  assert.equal(curlFrame(s, -W * 0.6, s.cy, false, true).amount, 1)
  assert.ok(Math.abs(curlFrame(s, -W * 0.8, s.cy, false, true).amount - 0.5) < 1e-9)
})

test('two-page turns reach across the spine and keep their shadow', () => {
  for (const s of setups) {
    const done = curlFrame(s, -W, s.cy, true)
    assert.ok(Math.min(...points(done.backClip, s).map((q) => q[0])) <= -W + 0.01)
    for (const [x, y] of positions(s)) {
      const len = Math.hypot(W - x, s.cy - y) || 1
      assert.equal(curlFrame(s, x, y, true).amount, Math.min(1, len / 160))
    }
  }
})
