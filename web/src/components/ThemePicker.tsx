import { useTranslation } from 'react-i18next'
import type { User } from '../api/account'
import { useSetTheme } from '../auth'
import { themes } from '../themes'
import { baseTheme, normalizeTheme, variantsOf } from '../themes/variants'
import { ColorModeControl } from './ColorModeControl'
import { TickIcon } from './icons'
import { ThemePreview } from './ThemePreview'

/** One preview card per theme, each drawn with its own tokens, and one per colour variant of the active
 * theme; picking one is saved on the account. */
export function ThemePicker({ user }: { user: User }) {
  const { t } = useTranslation()
  const set = useSetTheme()
  const active = normalizeTheme(user.theme)
  const base = baseTheme(active)
  const colours = variantsOf(active)
  const check = (
    <span className="ac-check" aria-hidden="true">
      <TickIcon size={13} />
    </span>
  )
  return (
    <section className="ac-card" aria-labelledby="h-appearance">
      <div className="ac-card-head">
        <h2 id="h-appearance">{t('account.appearance')}</h2>
        <p>{t('account.appearanceHint')}</p>
      </div>
      <div className="ac-themes">
        {themes.map((th) => (
          // The card of the active theme keeps the chosen colour variant.
          <button key={th.id} type="button" className="ac-theme" aria-pressed={base === th.id} onClick={() => base !== th.id && set.mutate(th.id)}>
            <ThemePreview id={base === th.id ? active : th.id} />
            <span className="ac-theme-name">
              {t(th.labelKey)}
              {base === th.id && check}
            </span>
          </button>
        ))}
      </div>
      {colours.length > 0 && (
        <div className="ac-colours" role="group" aria-labelledby="h-colours">
          <h3 id="h-colours">{t('themes.colours')}</h3>
          <div className="ac-themes ac-variants">
            {colours.map((v) => (
              <button key={v.id} type="button" className="ac-theme" aria-pressed={active === v.id} onClick={() => active !== v.id && set.mutate(v.id)}>
                <ThemePreview id={v.id} scale={0.6} />
                <span className="ac-theme-name">
                  {t(v.labelKey)}
                  {active === v.id && check}
                </span>
              </button>
            ))}
          </div>
        </div>
      )}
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
