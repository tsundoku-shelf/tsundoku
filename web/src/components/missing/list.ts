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
