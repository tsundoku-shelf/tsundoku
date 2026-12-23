// Pure helpers of the home page sections (no imports, so node can test them).

/** The sections of the home page; the server stores the hidden ones as `home_hidden`. */
export const HOME_SECTIONS = ['continue', 'next', 'new', 'author', 'almost', 'spotlight', 'requests', 'upcoming', 'newvolumes', 'year'] as const

export type HomeSection = (typeof HOME_SECTIONS)[number]

/** The new list of hidden sections after one of them was switched. Unknown IDs are kept. */
export function withSection(hidden: string[], id: HomeSection, shown: boolean): string[] {
  const rest = hidden.filter((h) => h !== id)
  return shown ? rest : [...rest, id]
}

/** "7 and 9" in the given language. */
export function numberList(numbers: number[], lang: string): string {
  const num = new Intl.NumberFormat(lang)
  return new Intl.ListFormat(lang, { type: 'conjunction' }).format(numbers.map((n) => num.format(n)))
}

export type MonthBar = {
  /** 0 to 11 */
  month: number
  value: number
  /** Height as a fraction of the highest month, 0 to 1. */
  height: number
  future: boolean
  /** The one month that carries its value above the bar: the highest, the latest of equals. */
  peak: boolean
}

/** The bars of a reading year. `year` is the one shown, `now` tells which of its months are still to come. */
export function monthBars(months: number[], year: number, now: Date): MonthBar[] {
  const all = Array.from({ length: 12 }, (_, month) => {
    const future = year > now.getFullYear() || (year === now.getFullYear() && month > now.getMonth())
    return { month, value: future ? 0 : (months[month] ?? 0), future }
  })
  const max = Math.max(0, ...all.map((m) => m.value))
  const peak = max > 0 ? all.map((m) => m.value).lastIndexOf(max) : -1
  return all.map((m) => ({ ...m, height: max > 0 ? m.value / max : 0, peak: m.month === peak }))
}
