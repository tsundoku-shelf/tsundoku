import { motion } from 'motion/react'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, NavLink, Outlet, useLocation, useNavigationType } from 'react-router'
import { recallScroll } from '../components/shelf/scrollMemory'
import type { User } from '../api/account'
import { AccountMenu } from '../components/AccountMenu'
import { Logo } from '../components/Logo'
import { ReadToast } from '../components/ReadToast'
import { healScrollLock } from '../components/scrollLock'

export default function Layout({ user }: { user: User }) {
  const { t } = useTranslation()
  const { pathname, search } = useLocation()
  const nav = useNavigationType()

  // Block body on purpose: newer browsers return a Promise from scrollTo, and React would call a
  // returned value as the effect's cleanup ("destroy is not a function" on every navigation).
  // Back to a library page: its shelves put the scroll position back themselves.
  useEffect(() => {
    if (nav === 'POP' && recallScroll(pathname) !== undefined) return
    window.scrollTo(0, 0)
    // Only a new page scrolls to the top, not a change of the query string.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pathname])

  // A route change must never leave the page locked by a dialog that is gone.
  useEffect(() => {
    healScrollLock()
  }, [pathname, search])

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
          <NavLink to="/requests">{t('nav.requests')}</NavLink>
        </nav>
        <AccountMenu user={user} />
      </header>
      <motion.div key={pathname} className="page" initial={still ? false : { opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.25 }}>
        <main>
          <Outlet />
        </main>
      </motion.div>
      <ReadToast />
      {/* On a phone the main navigation sits at the bottom, within thumb reach (docs/phone-layout.md). */}
      <nav className="tabbar" aria-label={t('nav.main')}>
        <NavLink to="/" end>
          <TabIcon d="M4 11l8-7 8 7v9h-5v-6h-6v6H4z" />
          {t('nav.home')}
        </NavLink>
        <NavLink to="/library" className={inLibrary ? 'active' : undefined}>
          <TabIcon d="M4 20h16M6 20V5h3v15M11 20V4h3v16M16 20l2-12 3 .5-2 11.5" />
          {t('nav.library')}
        </NavLink>
        <NavLink to="/requests">
          <TabIcon d="M12 4v11M7 10l5 5 5-5M5 20h14" />
          {t('nav.requests')}
        </NavLink>
      </nav>
    </div>
  )
}

function TabIcon({ d }: { d: string }) {
  return (
    <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={d} />
    </svg>
  )
}
