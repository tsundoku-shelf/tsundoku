/** The numbers as text with consecutive whole numbers joined: "3, 5–7, 12". Halves and other fractions stand alone. */
export function volumeRanges(numbers: number[], format: (n: number) => string = String): string {
  const sorted = [...numbers].sort((a, b) => a - b)
  const parts: string[] = []
  for (let i = 0; i < sorted.length; ) {
    let j = i
    while (Number.isInteger(sorted[j]) && sorted[j + 1] === sorted[j] + 1) j++
    parts.push(i === j ? format(sorted[i]) : `${format(sorted[i])}–${format(sorted[j])}`)
    i = j + 1
  }
  return parts.join(', ')
}

export type MissingSort = 'title' | 'most' | 'almost'

export const MISSING_SORTS: MissingSort[] = ['title', 'most', 'almost']

/** The server sends the series in title order, which is kept for 'title'; the other orders break ties by title.
 * For 'almost', series with nothing left to request (only requested volumes) come last. */
export function sortSeries<T extends { title: string; missing: number[] }>(items: T[], sort: MissingSort, lang: string): T[] {
  if (sort === 'title') return items
  const collator = new Intl.Collator(lang, { numeric: true })
  const rank = (n: number) => (sort === 'most' ? -n : n === 0 ? Number.MAX_SAFE_INTEGER : n)
  return [...items].sort((a, b) => rank(a.missing.length) - rank(b.missing.length) || collator.compare(a.title, b.title))
}

/** What a cell of the volume strip stands for. */
export type CellState = 'shelf' | 'missing' | 'requested' | 'skipped'

/** More cells than this are merged. */
export const MAX_CELLS = 120

const MAX_SKIPPED = 5

/**
 * The whole numbers between the first and last volume on the shelf that are neither there nor requested, for a series
 * whose number of volumes is unknown. Empty unless they are few (at most 5, and fewer than the owned ones): a series
 * numbered by chapters would otherwise be told it skipped nearly everything.
 */
export function skippedNumbers(shelf: number[], requested: number[]): number[] {
  if (shelf.length < 2) return []
  const known = new Set([...shelf, ...requested])
  const last = Math.max(...shelf)
  const out: number[] = []
  for (let n = Math.min(...shelf) + 1; n < last; n++) {
    if (known.has(n)) continue
    if (out.push(n) > MAX_SKIPPED) return []
  }
  return out.length < shelf.length ? out : []
}

// The most important state last: it wins a number or a merged cell.
const WEIGHT: Record<CellState, number> = { shelf: 0, skipped: 1, requested: 2, missing: 3 }

/** One cell per whole volume number, ascending; more than MAX_CELLS are merged, the most important state winning. */
export function stripCells({ shelf, missing = [], requested = [], skipped = [] }: { shelf: number[]; missing?: number[]; requested?: number[]; skipped?: number[] }): CellState[] {
  const states = new Map<number, CellState>()
  const add = (numbers: number[], state: CellState) => {
    for (const n of numbers) {
      const old = states.get(n)
      if (Number.isInteger(n) && (!old || WEIGHT[state] > WEIGHT[old])) states.set(n, state)
    }
  }
  add(shelf, 'shelf')
  add(skipped, 'skipped')
  add(requested, 'requested')
  add(missing, 'missing')
  const cells = [...states].sort((a, b) => a[0] - b[0]).map(([, state]) => state)
  if (cells.length <= MAX_CELLS) return cells
  return Array.from({ length: MAX_CELLS }, (_, i) =>
    cells.slice(Math.floor((i * cells.length) / MAX_CELLS), Math.floor(((i + 1) * cells.length) / MAX_CELLS)).reduce((a, b) => (WEIGHT[b] > WEIGHT[a] ? b : a)),
  )
}
