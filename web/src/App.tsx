import { useTranslation } from 'react-i18next'
import { Navigate, Route, Routes } from 'react-router'
import { useAuth } from './auth'
import Account from './pages/Account'
import Home from './pages/Home'
import Layout from './pages/Layout'
import Login from './pages/Login'
import Setup from './pages/Setup'
import Users from './pages/Users'

export default function App() {
  const { t } = useTranslation()
  const auth = useAuth()

  if (auth.isPending) return <main className="auth-page" aria-busy />
  if (auth.isError) {
    return (
      <main className="auth-page">
        <p className="error">{t('errors.network')}</p>
        <button onClick={() => auth.refetch()}>{t('actions.retry')}</button>
      </main>
    )
  }
  const { setup_required, user, password_min_length: minLength, sso, password_login: passwordLogin } = auth.data
  if (setup_required) return <Setup minLength={minLength} />
  if (!user) return <Login sso={sso?.name ?? null} passwordLogin={passwordLogin} />

  return (
    <Routes>
      <Route element={<Layout user={user} />}>
        <Route index element={<Home user={user} />} />
        <Route path="account" element={<Account user={user} minLength={minLength} sso={sso?.name ?? null} />} />
        {user.role === 'admin' && <Route path="admin/users" element={<Users me={user} minLength={minLength} />} />}
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  )
}
