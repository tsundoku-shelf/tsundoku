// The button of the night light (top bar, or toolbar of the phone layouts) and its panel. Chrome places
// the panel; it is not modal, so that the page changes visibly while the sliders move.
import { motion } from 'motion/react'
import type { CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { IconMoon } from '../icons'
import { Seg, Slider, Switch } from '../ui'
import { MAX_DIM, setNightDim, setNightOn, setNightPanel, setNightSchedule, setNightWarm, useNightOn, useNightPanel, useNightPrefs } from './night'
import './night.css'

export function NightButton({ toolbar }: { toolbar?: boolean }) {
  const { t } = useTranslation()
  const open = useNightPanel()
  const label = t('reader.night.title')
  return (
    <button
      type="button"
      className={toolbar ? 'night-tool' : 'btn icon rd-ib'}
      data-night
      aria-label={label}
      title={toolbar ? undefined : label}
      aria-haspopup="dialog"
      aria-expanded={open}
      data-on={toolbar ? undefined : open}
      onClick={() => setNightPanel(!open)}
    >
      <IconMoon />
      {toolbar && <span>{t('reader.night.short')}</span>}
    </button>
  )
}

const percent = (v: number) => `${v} %`

/** `below`: under the top bar (wide screens), else above the bottom bar. */
export function NightPanel({ below }: { below: boolean }) {
  const { t } = useTranslation()
  const prefs = useNightPrefs()
  const on = useNightOn()
  const y = below ? -8 : 8
  return (
    <motion.section
      className={below ? 'night-panel below' : 'night-panel'}
      role="dialog"
      aria-label={t('reader.night.title')}
      initial={{ opacity: 0, y }}
      animate={{ opacity: 1, y: 0 }}
      exit={{ opacity: 0, y }}
      transition={{ duration: 0.2, ease: [0.2, 0.8, 0.2, 1] }}
    >
      <div className="night-head">
        <Switch label={t('reader.night.title')} checked={on} onChange={setNightOn} />
      </div>
      <Slider label={t('reader.night.darker')} value={prefs.dim} min={0} max={MAX_DIM} onChange={setNightDim} format={percent} />
      <div className="night-warm" style={{ '--accent': '#c4893a' } as CSSProperties}>
        <Slider label={t('reader.night.warmer')} value={prefs.warm} min={0} max={100} onChange={setNightWarm} format={percent} />
      </div>
      <div className="night-auto">
        <Seg
          label={t('reader.night.auto')}
          value={prefs.auto ? 'time' : 'off'}
          options={[
            { value: 'off', label: t('reader.night.off') },
            { value: 'time', label: t('reader.night.byTime') },
          ]}
          onChange={(v) => setNightSchedule({ auto: v === 'time' })}
        />
        {prefs.auto && (
          <div className="night-times">
            {(['from', 'to'] as const).map((key) => (
              <label key={key}>
                <span>{t(`reader.night.${key}`)}</span>
                <input type="time" value={prefs[key]} required onChange={(e) => e.target.value && setNightSchedule({ [key]: e.target.value })} />
              </label>
            ))}
          </div>
        )}
      </div>
    </motion.section>
  )
}
