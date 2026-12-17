import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CloseIcon, DownloadIcon } from '../components/icons'
import { AndroidAppSheet } from './AndroidAppSheet'
import { installable, offersAndroidApp, promptInstall, useInstall } from './install'
import { InstallSheet } from './InstallSheet'
import './install.css'

const KEY = 'tsundoku.installHint'
// Separate, so that dismissing the web-app card earlier still shows the Android app once.
const ANDROID_KEY = 'tsundoku.androidAppHint'

const dismissed = (key: string) => {
  try {
    return localStorage.getItem(key) === '1'
  } catch {
    return false
  }
}

/** A quiet card on the home page, on phones only (see install.css), that offers installing the app once. */
export function InstallHint() {
  const { t } = useTranslation()
  const state = useInstall()
  const android = offersAndroidApp(state)
  const key = android ? ANDROID_KEY : KEY
  const [hidden, setHidden] = useState(() => dismissed(key))
  const [steps, setSteps] = useState(false)
  const [androidSheet, setAndroidSheet] = useState(false)
  if (hidden || !installable(state)) return null
  const dismiss = () => {
    try {
      localStorage.setItem(key, '1')
    } catch {
      // the hint just comes back next time
    }
    setHidden(true)
  }
  return (
    <>
      <section className="install-hint" aria-label={t('install.hintTitle')}>
        <span className="install-hint-icon" aria-hidden="true">
          <DownloadIcon size={22} />
        </span>
        <div className="install-hint-text">
          <strong>{t(android ? 'install.android.hintTitle' : 'install.hintTitle')}</strong>
          <span className="muted small">{t(android ? 'install.android.hintText' : 'install.hintText')}</span>
          <div className="install-hint-actions">
            <button type="button" className="btn primary" onClick={() => (android ? setAndroidSheet(true) : state.canPrompt ? void promptInstall() : setSteps(true))}>
              {t(android ? 'install.android.hintAction' : state.canPrompt ? 'install.action' : 'install.how')}
            </button>
          </div>
        </div>
        <button type="button" className="btn icon sm install-hint-close" aria-label={t('install.dismiss')} onClick={dismiss}>
          <CloseIcon />
        </button>
      </section>
      <InstallSheet open={steps} onClose={() => setSteps(false)} />
      <AndroidAppSheet open={androidSheet} onClose={() => setAndroidSheet(false)} />
    </>
  )
}
