import type { CSSProperties } from 'react'

/** Custom properties for the sliding indicator of `.seg` (styles/ui.css). `active` is the index of the selected option, -1 for none. */
export function segStyle(count: number, active: number): CSSProperties {
  return { '--n': count, '--i': Math.max(active, 0), '--seg-on': active < 0 ? 0 : 1 } as CSSProperties
}
