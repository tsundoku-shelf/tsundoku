import type { TFunction } from 'i18next'

// Wiktionary names parts of speech and grammatical tags in English (the German Wiktionary dump may use German names).
// These map the raw values to translation keys under `dictionary.pos.*` and `dictionary.tag.*`; unknown values are shown as they are.
const POS: Record<string, string> = {
  noun: 'noun', substantiv: 'noun',
  verb: 'verb',
  adj: 'adj', adjective: 'adj', adjektiv: 'adj',
  adv: 'adv', adverb: 'adv',
  pron: 'pron', pronoun: 'pron', pronomen: 'pron',
  prep: 'prep', preposition: 'prep', präposition: 'prep', postp: 'prep', postposition: 'prep',
  conj: 'conj', conjunction: 'conj', konjunktion: 'conj',
  det: 'det', determiner: 'det', article: 'det', artikel: 'det',
  num: 'num', numeral: 'num', numerale: 'num',
  intj: 'intj', interjection: 'intj', interjektion: 'intj',
  name: 'name', 'proper noun': 'name', eigenname: 'name',
  particle: 'particle', partikel: 'particle',
  prefix: 'prefix', präfix: 'prefix',
  suffix: 'suffix',
  abbrev: 'abbrev', abbreviation: 'abbrev', abkürzung: 'abbrev',
  phrase: 'phrase',
}

const TAGS = new Set([
  'nominative', 'genitive', 'dative', 'accusative', 'singular', 'plural', 'present', 'past', 'preterite', 'participle',
  'first-person', 'second-person', 'third-person', 'comparative', 'superlative', 'masculine', 'feminine', 'neuter',
  'imperative', 'subjunctive', 'infinitive', 'indicative', 'perfect', 'future', 'definite', 'indefinite', 'strong', 'weak', 'mixed',
])

/** A part of speech in the UI language. */
export function posLabel(t: TFunction, raw: string): string {
  const key = POS[raw.trim().toLowerCase()]
  return key ? t(`dictionary.pos.${key}`, { defaultValue: raw }) : raw
}

/** A grammatical tag in the UI language. */
export function tagLabel(t: TFunction, raw: string): string {
  const key = raw.trim().toLowerCase()
  return TAGS.has(key) ? t(`dictionary.tag.${key}`, { defaultValue: raw }) : raw
}
