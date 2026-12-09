/** Scroll position of the library pages, kept while a series page is open so "back" returns to the same shelf. */
const positions = new Map<string, number>()

export function rememberScroll(key: string, y: number) {
  positions.set(key, y)
}

export function recallScroll(key: string): number | undefined {
  return positions.get(key)
}
