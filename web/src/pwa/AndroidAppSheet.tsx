import { useTranslation } from 'react-i18next'
import { Sheet } from '../components/Sheet'
import { ANDROID_APK_URL, connectAppUrl } from './androidApp'
import { promptInstall, useInstall } from './install'
import './install.css'

/** Offers the Android app on Android phones in a normal browser: download, install, connect to this server. */
export function AndroidAppSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const state = useInstall()
  return (
    <Sheet open={open} title={t('install.android.title')} onClose={onClose} className="install-sheet">
      <p className="muted install-intro">{t('install.android.intro')}</p>
      <ol className="install-steps">
        <li>
          <span className="install-n" aria-hidden="true">1</span>
          <span className="install-text">
            {t('install.android.step1')}
            <a className="btn primary" href={ANDROID_APK_URL}>
              {t('install.android.download')}
            </a>
          </span>
        </li>
        <li>
          <span className="install-n" aria-hidden="true">2</span>
          <span className="install-text">{t('install.android.step2')}</span>
        </li>
        <li>
          <span className="install-n" aria-hidden="true">3</span>
          <span className="install-text">
            {t('install.android.step3')}
            <button type="button" className="btn primary" onClick={() => (window.location.href = connectAppUrl(window.location.origin))}>
              {t('install.android.open')}
            </button>
            <span className="muted small">{t('install.android.openHint')}</span>
          </span>
        </li>
      </ol>
      <p className="muted small">{t('install.android.server', { server: window.location.origin })}</p>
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
