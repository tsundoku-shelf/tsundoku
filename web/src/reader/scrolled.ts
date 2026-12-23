/**
 * How far a plain scrolled column is read: the bottom edge of the view in its content, 0..1. Exactly 1 only at
 * the end (rounding would show 100 % a little early).
 */
export function scrolledFraction(top: number, height: number, total: number) {
  if (total <= 0) return 0
  if (top + height >= total - 1) return 1
  return Math.min(0.99, Math.max(0, (top + height) / total))
}

/**
 * The visible part of a scrolled section as [start, size] in shares of the section. At the section's end it is
 * [1, 0]: rounding must not leave a finished book just short of 100 %.
 */
export function visibleSpan(start: number, size: number, total: number): [number, number] {
  return start + size >= total - 2 ? [1, 0] : [start / total, size / total]
}
