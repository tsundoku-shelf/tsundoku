import { useMutation } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { NavLink, Outlet } from 'react-router'
import { useTranslation } from 'react-i18next'
import { api, type User } from '../api'
import { useResetSession } from '../auth'

export default function Layout({ user }: { user: User }) {
  const { t } = useTranslation()
  const reset = useResetSession()
  const logout = useMutation({ mutationFn: () => api('POST', '/auth/logout'), onSettled: reset })

  return (
    <div className="layout">
      <header className="topbar">
        <NavLink to="/" className="brand">
          Tsundoku
        </NavLink>
        <nav>
          <NavLink to="/" end>
            {t('nav.home')}
          </NavLink>
          {user.role === 'admin' && <NavLink to="/admin/users">{t('nav.users')}</NavLink>}
          <NavLink to="/account">{user.display_name || user.username}</NavLink>
          <button className="link" onClick={() => logout.mutate()} disabled={logout.isPending}>
            {t('nav.logout')}
          </button>
        </nav>
      </header>
      <motion.main
        className="content"
        initial={{ opacity: 0, y: 8 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.25 }}
      >
        <Outlet />
      </motion.main>
    </div>
  )
}
