import { motion } from 'motion/react'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, NavLink, Outlet, useLocation } from 'react-router'
import type { User } from '../api'
import { AccountMenu } from '../components/AccountMenu'
import { Logo } from '../components/Logo'

export default function Layout({ user }: { user: User }) {
  const { t } = useTranslation()
  const { pathname } = useLocation()

  // Block body on purpose: newer browsers return a Promise from scrollTo, and React would call a
  // returned value as the effect's cleanup ("destroy is not a function" on every navigation).
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [pathname])

  // A series belongs to the library, so keep that entry highlighted there too.
  const inLibrary = pathname.startsWith('/library') || pathname.startsWith('/series')
  // Shelves and series pages appear without any fly-in.
  const still = pathname.startsWith('/library') || pathname.startsWith('/series')

  return (
    <div className="layout">
      <header className="site-header">
        <Link to="/" className="brand" aria-label="Tsundoku">
          <Logo />
        </Link>
        <nav aria-label={t('nav.main')}>
          <NavLink to="/" end>
            {t('nav.home')}
          </NavLink>
          <NavLink to="/library" className={inLibrary ? 'active' : undefined}>
            {t('nav.library')}
          </NavLink>
        </nav>
        <AccountMenu user={user} />
      </header>
      <motion.div key={pathname} className="page" initial={still ? false : { opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.25 }}>
        <main>
          <Outlet />
        </main>
      </motion.div>
    </div>
  )
}
