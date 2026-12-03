import { type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { LanguagePicker } from '../components/LanguagePicker'
import { Logo } from '../components/Logo'
import './auth.css'
import { AuthShelf } from './AuthScene'

/**
 * Login and setup shell: an animated shelf on the left (a band on top on phones) and the form
 * column beside it. `added` places one more book on the shelf, each increase of `take` lifts one book out (a visual only).
 */
export function AuthLayout({ added = false, take = 0, children }: { added?: boolean; take?: number; children: ReactNode }) {
  const { t } = useTranslation()
  return (
    <div className="au">
      <section className="au-scene" aria-hidden="true">
        <div className="au-logo">
          <Logo />
        </div>
        <div className="au-shelves">
          <AuthShelf added={added} take={take} />
        </div>
        <div className="au-tagline">
          <p className="au-tag">
            {t('auth.tagBefore')}{' '}
            <span className="au-hl">
              <span className="au-rot">
                <span className="au-rot-in">
                  <span>{t('auth.words.books')}</span>
                  <span>{t('auth.words.manga')}</span>
                  <span>{t('auth.words.comics')}</span>
                  <span>{t('auth.words.books')}</span>
                </span>
              </span>
            </span>
            <br />
            {t('auth.tagAfter')}
          </p>
          <p className="au-caption">
            <b lang="ja">積ん読</b> {t('auth.caption')}
          </p>
        </div>
      </section>
      <main className="au-main">
        <LanguagePicker compact />
        {children}
      </main>
    </div>
  )
}

/** The form column. Give it a new `key` (for example the step) to play the entrance animation again. */
export function AuthForm({ children, ...rest }: { children: ReactNode } & React.FormHTMLAttributes<HTMLFormElement>) {
  return (
    <form className="au-form" {...rest}>
      {children}
    </form>
  )
}

/** Title, subtitle and optional "Step n of 2" progress. */
export function AuthHead({ title, subtitle, step }: { title: string; subtitle?: string; step?: 1 | 2 }) {
  const { t } = useTranslation()
  return (
    <div className="au-head">
      {step && (
        <div className="au-steps">
          <span className="au-bars" aria-hidden="true">
            <span className="au-bar on" />
            <span className={step === 2 ? 'au-bar on' : 'au-bar'} />
          </span>
          {t('setup.step', { n: step })}
        </div>
      )}
      <h1 className="au-title">{title}</h1>
      {subtitle && <p className="au-sub">{subtitle}</p>}
    </div>
  )
}

const icon = { fill: 'none', stroke: 'currentColor', strokeLinecap: 'round', strokeLinejoin: 'round', 'aria-hidden': true } as const

export const ChevronRight = () => (
  <svg className="au-chev-r" width="14" height="14" viewBox="0 0 24 24" strokeWidth="2.6" {...icon}>
    <path d="M9 5l7 7-7 7" />
  </svg>
)
export const ChevronLeft = () => (
  <svg width="12" height="12" viewBox="0 0 24 24" strokeWidth="2.8" {...icon} style={{ display: 'block', flex: 'none' }}>
    <path d="M15 5l-7 7 7 7" />
  </svg>
)
export const KeyIcon = () => (
  <svg width="18" height="18" viewBox="0 0 24 24" strokeWidth="2" {...icon}>
    <circle cx="8" cy="15" r="4" />
    <path d="M10.8 12.2L20 3M16 7l3 3M14 9l2 2" />
  </svg>
)
export const CheckIcon = () => (
  <svg width="15" height="15" viewBox="0 0 24 24" strokeWidth="2.6" {...icon}>
    <path d="M5 12.5l4.5 4.5L19 7.5" />
  </svg>
)
export const PasteIcon = () => (
  <svg width="15" height="15" viewBox="0 0 24 24" strokeWidth="2" {...icon}>
    <rect x="8" y="3" width="8" height="4" rx="1" />
    <path d="M16 5h2a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h2" />
  </svg>
)

/** Password input with a show/hide button. */
export function PasswordInput({ shown, onToggle, ...props }: { shown: boolean; onToggle: () => void } & React.InputHTMLAttributes<HTMLInputElement>) {
  const { t } = useTranslation()
  return (
    <span className="au-box">
      <input {...props} className="au-input has-eye" type={shown ? 'text' : 'password'} />
      <button
        type="button"
        className="au-eye"
        aria-label={shown ? t('auth.hidePassword') : t('auth.showPassword')}
        aria-pressed={shown}
        onClick={onToggle}
      >
        <svg width="20" height="20" viewBox="0 0 24 24" strokeWidth="2" {...icon}>
          {shown ? (
            <>
              <path d="M17.9 17.9A10.1 10.1 0 0 1 12 19c-6.4 0-10-7-10-7a18 18 0 0 1 4.1-5M9.9 5.2A9.7 9.7 0 0 1 12 5c6.4 0 10 7 10 7a18 18 0 0 1-2.2 3.2M14.1 14.1a3 3 0 1 1-4.2-4.2M2 2l20 20" />
            </>
          ) : (
            <>
              <path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z" />
              <circle cx="12" cy="12" r="3" />
            </>
          )}
        </svg>
      </button>
    </span>
  )
}

/** 0 = too short, 4 = very good. A length-based guess, plus a bonus for spaces or non-letters. */
function strength(pw: string, min: number) {
  if (pw.length < min) return 0
  if (pw.length >= min + 10) return 4
  if (pw.length >= min + 4) return /\s|[^a-zA-Z]/.test(pw) ? 3 : 2
  return 1
}
const strengthKeys = ['short', 'weak', 'okay', 'good', 'great'] as const

/** Four-segment strength bar with a word, for a new password. */
export function StrengthMeter({ password, minLength }: { password: string; minLength: number }) {
  const { t } = useTranslation()
  const score = strength(password, minLength)
  const segClass = score <= 1 ? 'weak' : score === 2 ? 'mid' : 'good'
  return (
    <span className="au-meter">
      <span className="au-segs" aria-hidden="true">
        {[0, 1, 2, 3].map((i) => (
          <span key={i} className={`au-seg${password && i < Math.max(score, 1) ? ` ${segClass}` : ''}`} />
        ))}
      </span>
      <span className="au-strength" aria-live="polite">
        {password && t(`setup.strength.${strengthKeys[score]}`)}
      </span>
    </span>
  )
}
