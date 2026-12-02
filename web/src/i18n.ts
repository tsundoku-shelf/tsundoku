import i18n from 'i18next'
import LanguageDetector from 'i18next-browser-languagedetector'
import { initReactI18next } from 'react-i18next'
import de from './locales/de.json'
import en from './locales/en.json'

// To add a language: create src/locales/<code>.json (copy en.json), add it to `resources` and give it
// an endonym in `languageNames` below. Then run `npm run check:i18n`: it fails on missing or extra keys,
// differing {{variables}}, empty values and keys used in the source but absent from en.json.
export const resources = {
  en: { translation: en },
  de: { translation: de },
} as const

/** Each language's name in that language (endonyms; never translated). The language picker lists these. */
export const languageNames: Record<keyof typeof resources, string> = {
  en: 'English',
  de: 'Deutsch',
}

/** localStorage key under which the language detector remembers an explicit choice. */
export const LANGUAGE_STORAGE_KEY = 'i18nextLng'

i18n
  .use(LanguageDetector)
  .use(initReactI18next)
  .init({
    resources,
    fallbackLng: 'en',
    supportedLngs: Object.keys(resources),
    interpolation: { escapeValue: false }, // React already escapes
    detection: { order: ['localStorage', 'navigator'], caches: ['localStorage'] },
  })

i18n.on('languageChanged', (lng) => {
  document.documentElement.lang = lng
})
document.documentElement.lang = i18n.resolvedLanguage ?? 'en'

export default i18n
