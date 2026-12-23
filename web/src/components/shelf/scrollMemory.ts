/** Scroll position of the library pages, kept while a series page is open so "back" returns to the same shelf. */
const positions = new Map<string, number>()

export function rememberScroll(key: string, y: number) {
  positions.set(key, y)
}

export function recallScroll(key: string): number | undefined {
  return positions.get(key)
}

/** For lists whose row heights are only estimated until rendered: the first row in view and where it stood. */
export type ScrollAnchor = { id: string; top: number }

const anchors = new Map<string, ScrollAnchor>()

export function rememberAnchor(key: string, anchor: ScrollAnchor) {
  anchors.set(key, anchor)
}

export function recallAnchor(key: string): ScrollAnchor | undefined {
  return anchors.get(key)
}
