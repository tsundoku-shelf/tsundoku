import { useTranslation } from 'react-i18next'
import type { User } from '../api'
import { useSetTheme } from '../auth'
import { themes } from '../themes'

/** One preview button per theme, each drawn with its own tokens. */
export function ThemePicker({ user }: { user: User }) {
  const { t } = useTranslation()
  const set = useSetTheme()
  const active = themes.some((th) => th.id === user.theme) ? user.theme : themes[0].id
  return (
    <section className="card" aria-labelledby="h-appearance">
      <h2 id="h-appearance">{t('account.appearance')}</h2>
      <div className="swatches">
        {themes.map((th) => (
          <button
            key={th.id}
            type="button"
            className="swatch"
            data-theme={th.id}
            aria-pressed={active === th.id}
            onClick={() => set.mutate(th.id)}
          >
            <span className="swatch-head" aria-hidden="true">
              <span className="swatch-logo">Tsundoku</span>
              <span className="swatch-dot" />
            </span>
            <span className="swatch-body" aria-hidden="true">
              <span className="swatch-spines">
                <i style={{ background: 'var(--spine-1-bg)', height: 38 }} />
                <i style={{ background: 'var(--spine-2-bg)', height: 32 }} />
                <i style={{ background: 'var(--spine-3-bg)', height: 40 }} />
                <i style={{ background: 'var(--spine-4-bg)', height: 34 }} />
              </span>
              <span className="swatch-board" />
            </span>
            <span className="swatch-name">
              {t(th.labelKey)}
              {active === th.id && <span aria-hidden="true"> ✓</span>}
            </span>
          </button>
        ))}
      </div>
      {set.isError && <p className="error" role="alert">{t('errors.network')}</p>}
    </section>
  )
}
