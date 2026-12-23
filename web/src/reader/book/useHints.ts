import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../api/client'
import { dictionaryUsable, type DictionaryList, type DictionaryStatus } from '../../api/dictionary'
import { hintsReady } from './hints'

/** Languages the offline dictionaries can translate between (see docs/dictionary.md). */
const TRANSLATABLE = ['de', 'en']

/** Two-letter language whose dictionary explains the words of a book: the book's own, or else the interface language. */
export function dictLang(bookLang: string, ui: string) {
  return (bookLang || ui || 'en').toLowerCase().split(/[-_]/)[0]
}

/** Language of the translation in the dictionary card: the interface language, if it differs from the book's and a dictionary can serve it. */
export function targetLang(lang: string, ui: string) {
  const t = (ui || '').toLowerCase().split(/[-_]/)[0]
  return t && t !== lang && TRANSLATABLE.includes(t) && TRANSLATABLE.includes(lang) ? t : ''
}

/** The installed dictionaries (shared by the card, the settings and the hints). */
export function useDictionaries() {
  return useQuery({
    queryKey: ['dictionaries'],
    queryFn: () => api<DictionaryList>('GET', '/dictionaries'),
    select: (r) => r.dictionaries,
    staleTime: 60_000,
  })
}

/** Whether translations into `target` can be served: its dictionary is installed and has them. */
export function translationsReady(list: DictionaryStatus[] | undefined, target: string) {
  const d = list?.find((x) => x.lang === target)
  return dictionaryUsable(d) && !!d?.translations
}

/** What the installed dictionaries allow: `ok`, or why word hints cannot be used for the language. */
export function useHintSupport(bookLang: string): { lang: string; state: 'loading' | 'ok' | 'missing' | 'reinstall' } {
  const { i18n } = useTranslation()
  const lang = dictLang(bookLang, i18n.language)
  const list = useDictionaries()
  if (!list.data) return { lang, state: list.isError ? 'missing' : 'loading' }
  const d = list.data.find((x) => x.lang === lang)
  if (hintsReady(list.data, lang)) return { lang, state: 'ok' }
  return { lang, state: dictionaryUsable(d) ? 'reinstall' : 'missing' }
}
