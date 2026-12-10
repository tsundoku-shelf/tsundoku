import { useTranslation } from 'react-i18next'
import { Logo } from './Logo'
import './splash.css'

/** Loading screen: the logo fades in only after a short delay, so fast loads show no flash. */
export function Splash() {
  const { t } = useTranslation()
  return (
    <main className="splash" aria-busy="true">
      <div className="splash-logo">
        <Logo />
      </div>
      <span className="splash-sr">{t('splash.loading')}</span>
    </main>
  )
}
