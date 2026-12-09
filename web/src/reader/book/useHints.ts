import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, type DictionaryStatus } from '../../api'
import { hintsReady } from './hints'

/** Languages the offline dictionaries can translate between (see docs/dictionary.md). */
const TRANSLATABLE = ['de', 'en']

/** Two-letter language whose dictionary explains the words of a book: the book's own, or else the interface language. */
export function dictLang(bookLang: string, ui: string) {
  return (bookLang || ui || 'en').toLowerCase().split(/[-_]/)[0]
}

/** Language to translate into: the interface language, if it differs from the book's and a dictionary can serve it. */
export function targetLang(lang: string, ui: string) {
  const t = (ui || '').toLowerCase().split(/[-_]/)[0]
  return t && t !== lang && TRANSLATABLE.includes(t) && TRANSLATABLE.includes(lang) ? t : ''
}

export type HintMode = 'explain' | 'translate'

/** The installed dictionaries (shared by the card, the settings and the hints). */
export function useDictionaries() {
  return useQuery({
    queryKey: ['dictionaries'],
    queryFn: () => api<{ dictionaries: DictionaryStatus[] }>('GET', '/dictionaries').then((r) => r.dictionaries),
    staleTime: 60_000,
  })
}

/** Whether translations into `target` can be served: its dictionary is installed and has them. */
export function translationsReady(list: DictionaryStatus[] | undefined, target: string) {
  const d = list?.find((x) => x.lang === target)
  return d?.state === 'installed' && !!d.translations
}

export type HintSupport = {
  lang: string
  /** Explanations in the book's language: `ok`, or why not. */
  state: 'loading' | 'ok' | 'missing' | 'reinstall'
  /** Language of the translation hints and card section ("" if the interface language is the book's). */
  target: string
  /** Translations: `ok`, or what is missing (`book` is the dictionary of the book's language, which rates the words). */
  translate: 'loading' | 'ok' | 'none' | 'target-missing' | 'target-reinstall' | 'book-missing' | 'book-reinstall'
}

/** What the installed dictionaries allow: `ok`, or why word hints cannot be used for the language. */
export function useHintSupport(bookLang: string): HintSupport {
  const { i18n } = useTranslation()
  const lang = dictLang(bookLang, i18n.language)
  const target = targetLang(lang, i18n.language)
  const list = useDictionaries()
  if (!list.data) {
    const s = list.isError ? 'missing' : 'loading'
    return { lang, state: s, target, translate: target ? (list.isError ? 'target-missing' : 'loading') : 'none' }
  }
  const d = list.data.find((x) => x.lang === lang)
  const state = hintsReady(list.data, lang) ? 'ok' : d?.state === 'installed' ? 'reinstall' : 'missing'
  let translate: HintSupport['translate'] = 'none'
  if (target) {
    const td = list.data.find((x) => x.lang === target)
    if (td?.state !== 'installed') translate = 'target-missing'
    else if (!td.translations) translate = 'target-reinstall'
    else if (state === 'missing') translate = 'book-missing'
    else if (state === 'reinstall') translate = 'book-reinstall'
    else translate = 'ok'
  }
  return { lang, state, target, translate }
}

/** The mode that is used: translating needs a target language that differs from the book's. */
export function effectiveMode(mode: HintMode, support: HintSupport): HintMode {
  return mode === 'translate' && support.target ? 'translate' : 'explain'
}

/** Whether the hints of the (effective) mode can be made. */
export function modeReady(mode: HintMode, support: HintSupport) {
  return effectiveMode(mode, support) === 'translate' ? support.translate === 'ok' : support.state === 'ok'
}
