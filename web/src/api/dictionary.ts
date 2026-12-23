import { api } from './client'

/** GET /dictionaries: one offline dictionary per language. */
export type DictionaryStatus = {
  lang: string
  name: string
  state: 'not_installed' | 'installing' | 'installed' | 'failed'
  bytes_read?: number
  bytes_total?: number
  entries: number
  forms: number
  size_bytes?: number
  source: string
  installed_at?: string
  error?: string
  license: string
  /** While installing: "dictionary", "frequencies" or "hints". */
  step?: 'dictionary' | 'frequencies' | 'hints'
  /** False for a dictionary installed before word hints existed (reinstall it). */
  hints: boolean
  /** True if the hints were built by an older version: they work, but reinstalling improves them. */
  hints_outdated?: boolean
  /** False for a dictionary installed before translations existed (reinstall it). */
  translations?: boolean
  freq_source?: string
  /** True for an installed dictionary that has to be reinstalled to get what this version builds. */
  update_needed?: boolean
  /** True if lookups work: installed, or being reinstalled over an old file that keeps serving. Undefined: use `state`. */
  usable?: boolean
  /** While installing: the installation was started by the automatic update. */
  automatic?: boolean
}

/** Answer of GET /dictionaries. */
export type DictionaryList = { dictionaries: DictionaryStatus[]; auto_update: boolean }

/** Whether the dictionary can be used for lookups (also while an old file is being reinstalled). */
export const dictionaryUsable = (d: DictionaryStatus | undefined) => !!d && (d.usable ?? d.state === 'installed')

/**
 * POST /dictionary/hints: sentences as lists of tokens (words and punctuation, no spaces); the answer is
 * `[sentence index, token index, hint]` for the tokens that get one.
 */
export function dictionaryHints(lang: string, sentences: string[][], level: number, signal?: AbortSignal) {
  return api<{ hints: [number, number, string][] }>('POST', '/dictionary/hints', { lang, sentences, level }, { signal }).then((r) => r.hints)
}

export type DictionarySense = { gloss: string; example?: string; tags?: string[] }
/** `other`: a less likely reading of the word in its sentence (shown below the likely one). */
export type DictionaryEntry = { word: string; pos: string; senses: DictionarySense[]; url: string; other?: boolean }
/** GET /dictionary/lookup. `found` is false for an unknown word. */
export type DictionaryResult = {
  lang: string
  query: string
  found: boolean
  word?: string
  entries: DictionaryEntry[]
  form_of?: { form: string; lemma: string; tags?: string[] }
  compound?: { parts: string[]; head: string }
  attribution?: { source: string; license: string; url: string }
  /** Set when a target language was asked for: the word translated into it. */
  target?: string
  translations?: { pos: string; glosses: string[] }[]
  translation_attribution?: { source: string; license: string; url: string }
}
