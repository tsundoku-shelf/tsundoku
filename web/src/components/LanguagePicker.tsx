import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import i18n, { LANGUAGE_STORAGE_KEY, languageNames, resources } from '../i18n'

const AUTO = 'auto'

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
  const options = (
    <>
      <option value={AUTO}>{t('account.languageAuto')}</option>
      {(Object.keys(resources) as (keyof typeof resources)[]).map((code) => (
        <option key={code} value={code} lang={code}>
          {languageNames[code]}
        </option>
      ))}
    </>
  )
  if (compact) {
    return (
      <div className="au-lang">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <circle cx="12" cy="12" r="9" />
          <path d="M3 12h18M12 3c2.5 2.6 3.8 5.6 3.8 9s-1.3 6.4-3.8 9c-2.5-2.6-3.8-5.6-3.8-9S9.5 5.6 12 3z" />
        </svg>
        <select aria-label={t('auth.language')} value={choice} onChange={(e) => change(e.target.value)}>
          {options}
        </select>
      </div>
    )
  }
  return (
    <section className="card" aria-labelledby="h-language">
      <h2 id="h-language">{t('account.language')}</h2>
      <div className="form">
        <select aria-labelledby="h-language" aria-describedby="language-hint" value={choice} onChange={(e) => change(e.target.value)}>
          {options}
        </select>
        <p id="language-hint" className="muted">
          {t('account.languageHint')}
        </p>
      </div>
    </section>
  )
}
