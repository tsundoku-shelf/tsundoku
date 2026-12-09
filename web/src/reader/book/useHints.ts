import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, type DictionaryStatus } from '../../api'
import { hintsReady } from './hints'

/** Two-letter language whose dictionary explains the words of a book: the book's own, or else the interface language. */
export function dictLang(bookLang: string, ui: string) {
  return (bookLang || ui || 'en').toLowerCase().split(/[-_]/)[0]
}

/** What the installed dictionaries allow: `ok`, or why word hints cannot be used for the language. */
export function useHintSupport(bookLang: string): { lang: string; state: 'loading' | 'ok' | 'missing' | 'reinstall' } {
  const { i18n } = useTranslation()
  const lang = dictLang(bookLang, i18n.language)
  const list = useQuery({
    queryKey: ['dictionaries'],
    queryFn: () => api<{ dictionaries: DictionaryStatus[] }>('GET', '/dictionaries').then((r) => r.dictionaries),
    staleTime: 60_000,
  })
  if (!list.data) return { lang, state: list.isError ? 'missing' : 'loading' }
  const d = list.data.find((x) => x.lang === lang)
  if (hintsReady(list.data, lang)) return { lang, state: 'ok' }
  return { lang, state: d?.state === 'installed' ? 'reinstall' : 'missing' }
}
