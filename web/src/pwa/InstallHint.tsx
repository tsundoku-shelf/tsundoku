import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CloseIcon, DownloadIcon } from '../components/icons'
import { installable, promptInstall, useInstall } from './install'
import { InstallSheet } from './InstallSheet'
import './install.css'

const KEY = 'tsundoku.installHint'

const dismissed = () => {
  try {
    return localStorage.getItem(KEY) === '1'
  } catch {
    return false
  }
}

/** A quiet card on the home page, on phones only (see install.css), that offers installing the app once. */
export function InstallHint() {
  const { t } = useTranslation()
  const state = useInstall()
  const [hidden, setHidden] = useState(dismissed)
  const [steps, setSteps] = useState(false)
  if (hidden || !installable(state)) return null
  const dismiss = () => {
    try {
      localStorage.setItem(KEY, '1')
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
          <strong>{t('install.hintTitle')}</strong>
          <span className="muted small">{t('install.hintText')}</span>
          <div className="install-hint-actions">
            <button type="button" className="btn primary" onClick={() => (state.canPrompt ? void promptInstall() : setSteps(true))}>
              {t(state.canPrompt ? 'install.action' : 'install.how')}
            </button>
          </div>
        </div>
        <button type="button" className="btn icon sm install-hint-close" aria-label={t('install.dismiss')} onClick={dismiss}>
          <CloseIcon />
        </button>
      </section>
      <InstallSheet open={steps} onClose={() => setSteps(false)} />
    </>
  )
}
