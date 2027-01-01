// Page curl geometry. Pure functions; the engine writes the results straight into the DOM.
//
// Local sheet coordinates (q): x runs from the spine (0) across the sheet to its outer edge (W),
// y from the top (0) to the bottom (H) of the page. The sheet lies on the side `sg` of the spine
// (+1 = right of it, -1 = left). The grabbed corner starts at (W, cy) with cy = 0 (top) or H (bottom)
// and the pointer P moves it. The fold is the perpendicular bisector of the corner and P: the part
// of the sheet beyond the fold is flipped over (its back shows the next page), the rest stays flat.
//
// A single sheet (one page shown, no facing page) turns around the spine and disappears behind the
// book: its back is cut at the spine, and the shadow and sheen fade out as the fold gets there.

export type Pt = [number, number]

export type CurlSetup = {
  /** Side of the spine the sheet lies on. */
  sg: 1 | -1
  /** Page size in px. */
  W: number
  H: number
  /** Stage x of the spine and stage y of the page top. */
  X0: number
  T: number
  /** Grabbed corner row: 0 (top) or H (bottom). */
  cy: number
}

export type CurlFrame = {
  /** Clip of the part of the sheet that still lies flat. */
  frontClip: string
  /** Clip of the area of the new page that the lifted flap uncovers. */
  revealClip: string
  /** Clip of the flipped flap (the back of the sheet). */
  backClip: string
  /**
   * One clip for the whole old spread when it is turned in place (the spread element itself is
   * clipped instead of drawing separate faces): the flat part of the sheet plus, with `cover`, the
   * page on the other side of the spine.
   */
  fromClip: string
  /** Single matrix mapping the back face onto the flipped flap. */
  backMatrix: string
  /** Soft shadow the flap casts, and the highlight along the fold: strips rotated onto the fold. */
  castTransform: string
  sheenTransform: string
  /** 0..1, grows with the lift (a single sheet: falls again near the spine); scales the shadow and sheen opacity. */
  amount: number
}

const f = (n: number) => n.toFixed(2)

/** Keeps the pointer where a real sheet could be: the page never tears from the spine. */
export function clampPoint(x: number, y: number, s: Pick<CurlSetup, 'W' | 'H' | 'cy'>): Pt {
  const { W, H, cy } = s
  const a1: Pt = [0, cy]
  const a2: Pt = [0, H - cy]
  let q: Pt = [x, y]
  let d = Math.hypot(q[0] - a1[0], q[1] - a1[1])
  if (d > W) q = [a1[0] + ((q[0] - a1[0]) * W) / d, a1[1] + ((q[1] - a1[1]) * W) / d]
  const D = Math.hypot(W, H)
  d = Math.hypot(q[0] - a2[0], q[1] - a2[1])
  if (d > D) q = [a2[0] + ((q[0] - a2[0]) * D) / d, a2[1] + ((q[1] - a2[1]) * D) / d]
  return q
}

const EMPTY = 'polygon(0 0, 0 0, 0 0)'

export function curlFrame(s: CurlSetup, px: number, py: number, cover = false, single = false): CurlFrame {
  const { sg, W, H, X0, T, cy } = s
  const S = (q: Pt): Pt => [X0 + sg * q[0], T + q[1]]
  const Sinv = (z: Pt): Pt => [sg * (z[0] - X0), z[1] - T]
  const mid: Pt = [(W + px) / 2, (cy + py) / 2]
  const len = Math.hypot(W - px, cy - py) || 1
  const nx = (W - px) / len
  const ny = (cy - py) / len
  const side = (q: Pt) => (q[0] - mid[0]) * nx + (q[1] - mid[1]) * ny
  const reflect = (q: Pt): Pt => {
    const t = 2 * side(q)
    return [q[0] - t * nx, q[1] - t * ny]
  }
  // Sutherland-Hodgman against one line: keeps the part where `dist` is not negative.
  const clip = (poly: Pt[], dist: (q: Pt) => number): Pt[] => {
    const out: Pt[] = []
    for (let i = 0; i < poly.length; i++) {
      const a = poly[i]
      const b = poly[(i + 1) % poly.length]
      const sa = dist(a)
      const sb = dist(b)
      if (sa >= 0) out.push(a)
      if (sa >= 0 !== sb >= 0) {
        const t = sa / (sa - sb)
        out.push([a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t])
      }
    }
    return out
  }
  const rect: Pt[] = [[0, 0], [W, 0], [W, H], [0, H]]
  const flap = clip(rect, side) // lifted part, beyond the fold
  const flat = clip(rect, (q) => -side(q)) // stays on the page
  const poly = (pts: Pt[]) =>
    pts.length < 3
      ? EMPTY
      : `polygon(${pts
          .map((q) => {
            const z = S(q)
            return `${f(z[0])}px ${f(z[1])}px`
          })
          .join(', ')})`

  const subpath = (pts: Pt[]) =>
    pts.length < 3
      ? ''
      : pts
          .map((q, i) => {
            const z = S(q)
            return `${i ? 'L' : 'M'}${f(z[0])} ${f(z[1])}`
          })
          .join('') + 'Z'
  const otherPage: Pt[] = [[0, 0], [-W, 0], [-W, H], [0, H]]
  const fromPath = subpath(flat) + (cover ? subpath(otherPage) : '')

  // Where the back face's corners land: mirror about the spine, then about the fold.
  const G = (z: Pt): Pt => {
    const q = Sinv(z)
    return S(reflect([-q[0], q[1]]))
  }
  const g0 = G([0, 0])
  const g1 = G([1, 0])
  const g2 = G([0, 1])
  const back = flap.map(reflect)
  // 1 while the fold is well away from the spine of a single sheet, 0 once it has reached it.
  const nearSpine = single ? Math.max(0, Math.min(1, mid[0] / (0.2 * W))) : 1
  const midS = S(mid)
  const nS: Pt = [sg * nx, ny]
  const strip = (dir: Pt) => {
    const ang = Math.atan2(dir[1], dir[0]) - Math.PI / 2
    return `translate(${f(midS[0])}px, ${f(midS[1])}px) rotate(${ang.toFixed(5)}rad) translate(-1500px, 0)`
  }
  return {
    frontClip: poly(flat),
    revealClip: poly(flap),
    backClip: poly(single ? clip(back, (q) => q[0]) : back),
    fromClip: fromPath ? `path('${fromPath}')` : EMPTY,
    backMatrix: `matrix(${[g1[0] - g0[0], g1[1] - g0[1], g2[0] - g0[0], g2[1] - g0[1], g0[0], g0[1]].map((x) => x.toFixed(5)).join(', ')})`,
    castTransform: strip(nS),
    sheenTransform: strip([-nS[0], -nS[1]]),
    amount: Math.min(1, len / 160) * nearSpine,
  }
}

export const easeInOut = (t: number) => (t < 0.5 ? 2 * t * t : 1 - Math.pow(-2 * t + 2, 2) / 2)
export const easeOut = (t: number) => 1 - Math.pow(1 - t, 3)
