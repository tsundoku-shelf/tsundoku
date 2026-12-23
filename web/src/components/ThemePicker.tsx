import { useTranslation } from 'react-i18next'
import type { User } from '../api/account'
import { useSetTheme } from '../auth'
import { themes } from '../themes'
import { ColorModeControl } from './ColorModeControl'
import { TickIcon } from './icons'

/** One preview card per theme, each drawn with its own tokens; picking one is saved on the account. */
export function ThemePicker({ user }: { user: User }) {
  const { t } = useTranslation()
  const set = useSetTheme()
  const active = themes.some((th) => th.id === user.theme) ? user.theme : themes[0].id
  return (
    <section className="ac-card" aria-labelledby="h-appearance">
      <div className="ac-card-head">
        <h2 id="h-appearance">{t('account.appearance')}</h2>
        <p>{t('account.appearanceHint')}</p>
      </div>
      <div className="ac-themes">
        {themes.map((th) => (
          <button key={th.id} type="button" className="ac-theme" aria-pressed={active === th.id} onClick={() => set.mutate(th.id)}>
            <span className="ac-tp" data-theme={th.id} aria-hidden="true">
              <span className="ac-tp-bar">
                <span className="ac-tp-logo">Tsundoku</span>
                <span className="ac-tp-dot" />
              </span>
              <span className="ac-tp-shelf">
                <i style={{ background: 'var(--spine-1-bg)', height: 46 }} />
                <i style={{ background: 'var(--spine-2-bg)', height: 38 }} />
                <i style={{ background: 'var(--spine-3-bg)', height: 50 }} />
                <i style={{ background: 'var(--spine-4-bg)', height: 42 }} />
                <i style={{ background: 'var(--spine-5-bg)', height: 36 }} />
              </span>
              <span className="ac-tp-board" />
            </span>
            <span className="ac-theme-name">
              {t(th.labelKey)}
              {active === th.id && (
                <span className="ac-check" aria-hidden="true">
                  <TickIcon size={13} />
                </span>
              )}
            </span>
          </button>
        ))}
      </div>
      <div className="ac-mode">
        <h3 id="h-colormode">{t('colorMode.label')}</h3>
        <ColorModeControl user={user} labelledBy="h-colormode" />
        <p>{t('colorMode.hint')}</p>
      </div>
      {set.isError && (
        <p className="error" role="alert">
          {t('errors.network')}
        </p>
      )}
    </section>
  )
}
