// Numbers and words around narrations.

/** What a narration of this many characters will take: 15 characters a second, 10000 bytes a second. */
export function estimateNarration(chars: number) {
  const seconds = chars / 15
  return { seconds, bytes: seconds * 10_000 }
}

export const percentOf = (n: { done: number; total: number }) => (n.total > 0 ? Math.min(100, Math.floor((n.done / n.total) * 100)) : 0)

/** "9 hr" or "20 min" in the UI language. */
export function formatDuration(seconds: number, lang: string): string {
  const [unit, size] = seconds >= 3600 ? (['hour', 3600] as const) : (['minute', 60] as const)
  return new Intl.NumberFormat(lang, { style: 'unit', unit, unitDisplay: 'short', maximumFractionDigits: 0 }).format(Math.max(1, seconds / size))
}
