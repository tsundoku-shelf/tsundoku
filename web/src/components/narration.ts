// Numbers and words around narrations.
import type { BookText } from '../reader/book/speech/bookSentences.ts'

const primary = (lang: string) => lang.split(/[-_]/)[0].toLowerCase()

/**
 * The sentence a voice is tried out with: the first of 60 to 200 characters in the book's language,
 * past the title pages (from 5 % on). Without one, the longest of the first 50.
 */
export function sampleSentence({ lang, sentences }: BookText) {
  const own = (s: { lang: string }) => primary(s.lang) === lang
  const found = sentences.slice(Math.floor(sentences.length * 0.05)).find((s) => own(s) && s.text.length >= 60 && s.text.length <= 200)
  if (found) return found
  const first = sentences.slice(0, 50)
  const inLang = first.filter(own)
  return (inLang.length ? inLang : first).toSorted((a, b) => b.text.length - a.text.length)[0]
}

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
