// Where the sentences of a passage begin in its audio. The voice service only gives the audio, so
// the pauses in it are matched with what the lengths of the sentences suggest. Pure.

/** Seconds per measured frame and the shortest pause that counts. */
const FRAME = 0.01
const PAUSE = 0.1
/** Quieter than this share of the loud frames is silence. */
const QUIET = 0.06
/** How far from the estimate a pause may be, what not using one costs and how much a longer one is preferred. */
const REACH = 2
const NO_PAUSE = 1
const LONGER = 1.5
/** A sentence begins this much before its pause ends. */
const LEAD = 0.05

/** The start of every sentence of `text` in seconds; `starts` are their first characters, the first 0. */
export function sentenceTimes(samples: Float32Array, rate: number, text: string, starts: readonly number[]): number[] {
  const size = Math.max(1, Math.round(rate * FRAME))
  const frames = Math.floor(samples.length / size)
  const level = new Float32Array(frames)
  for (let f = 0; f < frames; f++) {
    let sum = 0
    for (let i = f * size; i < (f + 1) * size; i++) sum += samples[i] * samples[i]
    level[f] = Math.sqrt(sum / size)
  }
  const threshold = (level.toSorted()[Math.floor(frames * 0.95)] ?? 0) * QUIET
  /** Pauses as [first frame, frame after it]; `before` is the voiced frames up to it. */
  const pauses: { from: number; to: number; before: number }[] = []
  let voiced = 0
  for (let f = 0; f < frames; ) {
    let to = f
    while (to < frames && level[to] <= threshold) to++
    if ((to - f) * FRAME >= PAUSE - 1e-9) pauses.push({ from: f, to, before: voiced })
    else voiced += to - f
    if (to < frames) voiced++
    f = to + 1
  }
  if (!voiced) return starts.map((at) => (at / text.length) * (samples.length / rate))

  const wanted = starts.slice(1).map((at) => (at / text.length) * voiced)
  // Pauses at the very beginning or end separate nothing.
  const inner = pauses.filter((p) => p.from > 0 && p.to < frames)
  const m = inner.length
  // Cheapest choice of pauses in their order; state k: the last one used is k - 1, 0: none yet.
  let cost = [0, ...inner.map(() => Infinity)]
  const back: number[][] = []
  for (const want of wanted) {
    const next = cost.map((c) => c + NO_PAUSE)
    const from = cost.map((_, k) => k)
    let best = 0
    for (let k = 1; k <= m; k++) {
      if (cost[k - 1] < cost[best]) best = k - 1
      const p = inner[k - 1]
      const off = Math.abs(p.before - want) * FRAME
      const c = cost[best] + off - LONGER * (p.to - p.from) * FRAME
      if (off <= REACH && c < next[k]) {
        next[k] = c
        from[k] = best
      }
    }
    cost = next
    back.push(from)
  }
  const chosen: (number | undefined)[] = []
  let k = cost.indexOf(Math.min(...cost))
  for (let i = wanted.length - 1; i >= 0; i--) {
    const prev = back[i][k]
    if (prev !== k) chosen[i] = k - 1
    k = prev
  }

  /** The time at which this much has been voiced. */
  const at = (want: number) => {
    let skipped = 0
    for (const p of pauses) {
      if (p.before >= want) break
      skipped += p.to - p.from
    }
    return (want + skipped) * FRAME
  }
  const times = [0]
  wanted.forEach((want, i) => {
    const p = chosen[i] === undefined ? undefined : inner[chosen[i]!]
    times.push(Math.max(times[i] + LEAD, p ? p.to * FRAME - LEAD : at(want)))
  })
  return times
}
