import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Flag, GlobeIcon } from './flags'
import { Select, type SelectOption } from './Select'
import i18n, { LANGUAGE_STORAGE_KEY, languageNames, resources } from '../i18n'

const AUTO = 'auto'

/** Flag shown for each UI language. */
const FLAGS: Record<string, string> = { en: 'gb', de: 'de' }

/** The stored explicit choice, or AUTO when the language follows the browser. */
function storedChoice(): string {
  try {
    const v = localStorage.getItem(LANGUAGE_STORAGE_KEY)
    return v && v in resources ? v : AUTO
  } catch {
    return AUTO
  }
}

function forget() {
  try {
    localStorage.removeItem(LANGUAGE_STORAGE_KEY)
  } catch {
    // Storage unavailable: nothing was cached either.
  }
}

/** Switches the UI language. "Automatic" drops the saved choice and follows the browser again. */
function useLanguageChoice() {
  const [choice, setChoice] = useState(storedChoice)
  const change = (value: string) => {
    if (value === AUTO) {
      forget()
      // changeLanguage() without an argument re-detects, but also caches the result: forget it again.
      void i18n.changeLanguage().finally(forget)
      forget()
    } else {
      void i18n.changeLanguage(value)
    }
    setChoice(value)
  }
  return { choice, change }
}

/** Account page card, or with `compact` a small select for the login and setup screens. */
export function LanguagePicker({ compact = false }: { compact?: boolean }) {
  const { t } = useTranslation()
  const { choice, change } = useLanguageChoice()
  const options: SelectOption[] = [
    { value: AUTO, label: t('account.languageAuto'), icon: <GlobeIcon /> },
    ...(Object.keys(resources) as (keyof typeof resources)[]).map((code) => ({
      value: code,
      label: languageNames[code],
      lang: code,
      icon: FLAGS[code] ? <Flag country={FLAGS[code]} /> : undefined,
    })),
  ]
  if (compact) {
    return (
      <div className="au-lang">
        <Select size="compact" aria-label={t('auth.language')} value={choice} onChange={change} options={options} />
      </div>
    )
  }
  return (
    <section className="ac-card" aria-labelledby="h-language">
      <div className="ac-card-head">
        <h2 id="h-language">{t('account.language')}</h2>
        <p id="language-hint">{t('account.languageHint')}</p>
      </div>
      <Select aria-labelledby="h-language" aria-describedby="language-hint" value={choice} onChange={change} options={options} />
    </section>
  )
}
