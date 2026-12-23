import type { Hit } from '../../api/requests.ts'

export const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().trim()

/** "Rowling, J. K." -> "J. K. Rowling". */
export function firstLast(name: string): string {
  const i = name.indexOf(',')
  return i > 0 ? `${name.slice(i + 1).trim()} ${name.slice(0, i).trim()}`.trim() : name.trim()
}

/** Surname plus first initial, so "J.K. Rowling", "Rowling, J. K." and "Joanne K. Rowling" meet. */
export function authorKey(name: string): string {
  const toks = fold(firstLast(name)).replace(/[^\p{L}\p{N}\s]+/gu, ' ').split(/\s+/).filter(Boolean)
  if (toks.length === 0) return ''
  return toks.length === 1 ? toks[0] : `${toks[toks.length - 1]}|${toks[0][0]}`
}

export type AuthorEntry = { key: string; name: string; hits: Hit[] }

export function authorsOf(hits: Hit[], q: string): AuthorEntry[] {
  const map = new Map<string, AuthorEntry>()
  for (const h of hits) {
    const seen = new Set<string>()
    for (const n of h.authors ?? []) {
      const key = authorKey(n)
      if (!key || seen.has(key)) continue
      seen.add(key)
      const name = firstLast(n)
      const e = map.get(key) ?? { key, name, hits: [] }
      if (name.length > e.name.length) e.name = name
      e.hits.push(h)
      map.set(key, e)
    }
  }
  const fq = fold(q)
  return [...map.values()]
    .filter((e) => e.hits.length >= 2 || (fq !== '' && fold(e.name).includes(fq)))
    .sort((x, y) => y.hits.length - x.hits.length)
    .slice(0, 6)
}

export type SeriesEntry = { key: string; name: string; hits: Hit[] }

/** Book hits that are volumes of a series, grouped; a series needs two volumes to get a card. */
export function seriesOf(books: Hit[], covered: Set<string>): { series: SeriesEntry[]; rest: Hit[] } {
  const map = new Map<string, SeriesEntry>()
  for (const h of books) {
    if (!h.series || covered.has(fold(h.series))) continue
    const key = fold(h.series)
    const e = map.get(key) ?? { key, name: h.series, hits: [] }
    e.hits.push(h)
    map.set(key, e)
  }
  const series = [...map.values()].filter((e) => e.hits.length >= 2)
  for (const e of series) e.hits.sort((x, y) => (x.volume ?? 0) - (y.volume ?? 0))
  const used = new Set(series.flatMap((e) => e.hits))
  return { series, rest: books.filter((h) => !used.has(h)) }
}

/**
 * The volumes of a series card that are still to be requested: the first hit of each number. Hits without a number
 * are left out, and so is a volume of which any hit is in a library or requested.
 */
export function openVolumes(hits: Hit[]): Hit[] {
  const taken = new Set(hits.filter((h) => h.in_library || h.requested).map((h) => h.volume))
  return hits.filter((h) => {
    if (h.volume == null || taken.has(h.volume)) return false
    taken.add(h.volume)
    return true
  })
}
