import { useMutation } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, NavLink, Outlet, useLocation } from 'react-router'
import { api, type User } from '../api'
import { useResetSession } from '../auth'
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
      <motion.div key={pathname} className="page" initial={{ opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.25 }}>
        <main>
          <Outlet />
        </main>
      </motion.div>
    </div>
  )
}

function AccountMenu({ user }: { user: User }) {
  const { t } = useTranslation()
  const reset = useResetSession()
  const logout = useMutation({ mutationFn: () => api('POST', '/auth/logout'), onSettled: reset })
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const name = user.display_name || user.username

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false)
        button.current?.focus()
      }
    }
    const onPointer = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    const onFocus = (e: FocusEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('pointerdown', onPointer)
    document.addEventListener('focusin', onFocus)
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('pointerdown', onPointer)
      document.removeEventListener('focusin', onFocus)
    }
  }, [open])

  return (
    <div className="account-menu" ref={root}>
      <button
        ref={button}
        type="button"
        className="avatar"
        aria-label={t('nav.account')}
        aria-expanded={open}
        aria-controls="account-panel"
        onClick={() => setOpen(!open)}
      >
        {Array.from(name)[0]?.toUpperCase()}
      </button>
      {open && (
        <motion.div id="account-panel" className="menu" initial={{ opacity: 0, y: -6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.15 }}>
          <span className="menu-name">{name}</span>
          <Link to="/account" onClick={() => setOpen(false)}>{t('nav.account')}</Link>
          {user.role === 'admin' && <Link to="/admin/users" onClick={() => setOpen(false)}>{t('nav.users')}</Link>}
          {user.role === 'admin' && <Link to="/admin/metadata" onClick={() => setOpen(false)}>{t('nav.metadata')}</Link>}
          {user.role === 'admin' && <Link to="/admin/downloads" onClick={() => setOpen(false)}>{t('nav.downloads')}</Link>}
          <button type="button" onClick={() => logout.mutate()} disabled={logout.isPending}>
            {t('nav.logout')}
          </button>
        </motion.div>
      )}
    </div>
  )
}
