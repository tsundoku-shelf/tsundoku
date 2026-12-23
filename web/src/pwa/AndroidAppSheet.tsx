import { useTranslation } from 'react-i18next'
import { Sheet } from '../components/Sheet'
import { apkUrl, connectAppUrl } from './androidApp'
import { promptInstall, useInstall } from './install'
import './install.css'
import { isOldAndroid } from './userAgent'

/**
 * Offers the Android app on Android phones in a normal browser: download, install, connect to this server.
 * Before Android 8 it is the legacy app, which cannot be opened from here: the address is typed in.
 */
export function AndroidAppSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const state = useInstall()
  const old = isOldAndroid(navigator.userAgent)
  return (
    <Sheet open={open} title={t('install.android.title')} onClose={onClose} className="install-sheet">
      <p className="muted install-intro">{t(old ? 'install.android.legacyIntro' : 'install.android.intro')}</p>
      <ol className="install-steps">
        <li>
          <span className="install-n" aria-hidden="true">1</span>
          <span className="install-text">
            {t('install.android.step1')}
            <a className="btn primary" href={apkUrl(navigator.userAgent)}>
              {t('install.android.download')}
            </a>
          </span>
        </li>
        <li>
          <span className="install-n" aria-hidden="true">2</span>
          <span className="install-text">{t(old ? 'install.android.legacyStep2' : 'install.android.step2')}</span>
        </li>
        <li>
          <span className="install-n" aria-hidden="true">3</span>
          {old ? (
            <span className="install-text">
              {t('install.android.legacyStep3')}
              <strong className="install-address">{window.location.origin}</strong>
            </span>
          ) : (
            <span className="install-text">
              {t('install.android.step3')}
              <button type="button" className="btn primary" onClick={() => (window.location.href = connectAppUrl(window.location.origin))}>
                {t('install.android.open')}
              </button>
              <span className="muted small">{t('install.android.openHint')}</span>
            </span>
          )}
        </li>
      </ol>
      {!old && <p className="muted small">{t('install.android.server', { server: window.location.origin })}</p>}
      {state.canPrompt && (
        <button
          type="button"
          className="btn"
          onClick={() => {
            onClose()
            void promptInstall()
          }}
        >
          {t('install.android.webApp')}
        </button>
      )}
    </Sheet>
  )
}
