// Heights of the phone bottom sheets.
const TOP_GAP = 56
const HALF_HEIGHT = 440

/** Visible height of a sheet at each snap, for a viewport of `viewH` px. */
export const sheetHeights = (viewH: number) => {
  const full = Math.max(300, viewH - TOP_GAP)
  return { closed: 0, half: Math.min(HALF_HEIGHT, full), full }
}
