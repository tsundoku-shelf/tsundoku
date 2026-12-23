import { useTranslation } from 'react-i18next'
import type { User } from '../api/account'
import { useSetColorMode } from '../auth'
import { colorModes, isColorMode } from '../themes'
import { MonitorIcon, MoonIcon, SunIcon } from './icons'
import { segStyle } from './seg'

const icons = { light: SunIcon, dark: MoonIcon, system: MonitorIcon }

/** Light / dark / system as a segmented control; saved on the account. `menu` marks it as part of a menu. */
export function ColorModeControl({ user, menu = false, labelledBy }: { user: User; menu?: boolean; labelledBy?: string }) {
  const { t } = useTranslation()
  const set = useSetColorMode()
  const active = isColorMode(user.color_mode) ? user.color_mode : 'system'
  return (
    <div className="seg fill" style={segStyle(colorModes.length, colorModes.findIndex((m) => m.id === active))} role={menu ? 'group' : 'radiogroup'} aria-labelledby={labelledBy} aria-label={labelledBy ? undefined : t('colorMode.label')}>
      {colorModes.map((m) => {
        const Icon = icons[m.id]
        return (
          <button
            key={m.id}
            type="button"
            role={menu ? 'menuitemradio' : 'radio'}
            aria-checked={active === m.id}
            tabIndex={menu ? -1 : undefined}
            className={active === m.id ? 'on' : undefined}
            onClick={() => active !== m.id && set.mutate(m.id)}
          >
            <Icon />
            {t(m.labelKey)}
          </button>
        )
      })}
    </div>
  )
}
