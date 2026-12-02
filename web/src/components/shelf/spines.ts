import type { Series } from '../../api'

/** Number of colour pairs a theme defines as --spine-N-bg / --spine-N-fg. */
export const SPINE_PALETTE = 8
const MAX_SPINES = 5

/** Spines shown for a series, at most five. */
export function spineCount(series: Series) {
  return Math.max(1, Math.min(MAX_SPINES, series.book_count))
}
