import { useTranslation } from 'react-i18next'
import { Link, Outlet } from 'react-router'
import { WifiOffIcon } from '../components/icons'
import { Logo } from '../components/Logo'

/** The frame of the app when it starts without a connection: the logo, a notice and the offline books. */
export default function OfflineLayout() {
  const { t } = useTranslation()
  return (
    <div className="layout">
      <header className="site-header">
        <Link to="/offline" className="brand" aria-label="Tsundoku">
          <Logo />
        </Link>
      </header>
      <p className="offline-banner" role="status">
        <WifiOffIcon />
        {t('offline.banner')}
      </p>
      <div className="page">
        <main>
          <Outlet />
        </main>
      </div>
    </div>
  )
}
