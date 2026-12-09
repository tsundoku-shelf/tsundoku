import { useTranslation } from 'react-i18next'
import { ShareIcon } from '../components/icons'
import { Sheet } from '../components/Sheet'
import './install.css'

/** Steps for installing on an iPhone or iPad, where Safari has no install prompt for web apps. */
export function InstallSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  return (
    <Sheet open={open} title={t('install.ios.title')} onClose={onClose} className="install-sheet">
      <p className="muted install-intro">{t('install.ios.intro')}</p>
      <ol className="install-steps">
        <li>
          <span className="install-n" aria-hidden="true">1</span>
          <span className="install-text">
            {t('install.ios.step1')}
            <span className="install-icon" aria-hidden="true">
              <ShareIcon size={20} />
            </span>
          </span>
        </li>
        <li>
          <span className="install-n" aria-hidden="true">2</span>
          <span className="install-text">{t('install.ios.step2')}</span>
        </li>
        <li>
          <span className="install-n" aria-hidden="true">3</span>
          <span className="install-text">{t('install.ios.step3')}</span>
        </li>
      </ol>
      <p className="muted small">{t('install.ios.note')}</p>
    </Sheet>
  )
}
