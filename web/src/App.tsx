import { lazy, Suspense, useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, Route, Routes } from 'react-router'
import { atLeast, useAuth } from './auth'
import Account from './pages/Account'
import Conversions from './pages/Conversions'
import DictionarySettings from './pages/DictionarySettings'
import Home from './pages/Home'
import Layout from './pages/Layout'
import Libraries from './pages/Libraries'
import Library from './pages/Library'
import LibraryView from './pages/LibraryView'
import Login from './pages/Login'
import MetadataSettings from './pages/MetadataSettings'
import RequestSettings from './pages/RequestSettings'
import Requests from './pages/Requests'
import ReviewQueue from './pages/ReviewQueue'
import SeriesPage from './pages/SeriesPage'
import BookPage from './pages/BookPage'
import Setup from './pages/Setup'
import { applyColorMode, applyTheme } from './themes'
import Users from './pages/Users'

// The reader and its engines are only fetched when a book is opened.
const ReaderPage = lazy(() => import('./reader/ReaderPage'))

export default function App() {
  const { t } = useTranslation()
  const auth = useAuth()
  // The signed-in user's theme wins over the one cached on this device.
  const theme = auth.data?.user?.theme
  useEffect(() => {
    if (theme) applyTheme(theme)
  }, [theme])
  const colorMode = auth.data?.user?.color_mode
  useEffect(() => {
    if (colorMode) applyColorMode(colorMode)
  }, [colorMode])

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
      {/* Full-bleed reader without the app chrome. */}
      <Route
        path="read/:bookId"
        element={
          <Suspense fallback={<main className="auth-page" aria-busy />}>
            <ReaderPage />
          </Suspense>
        }
      />
      <Route element={<Layout user={user} />}>
        <Route index element={<Home user={user} />} />
        <Route path="library" element={<Library />} />
        <Route path="library/:id" element={<LibraryView />} />
        <Route path="library/:id/review" element={<ReviewQueue />} />
        {atLeast(user.role, 'librarian') && <Route path="conversions" element={<Conversions />} />}
        <Route path="requests" element={<Requests user={user} />} />
        <Route path="series/:id" element={<SeriesPage />} />
        <Route path="book/:id" element={<BookPage />} />
        <Route path="account" element={<Account user={user} minLength={minLength} sso={sso?.name ?? null} />} />
        {user.role === 'admin' && <Route path="admin/users" element={<Users me={user} minLength={minLength} />} />}
        {user.role === 'admin' && <Route path="admin/libraries" element={<Libraries />} />}
        {user.role === 'admin' && <Route path="admin/metadata" element={<MetadataSettings />} />}
        {user.role === 'admin' && <Route path="admin/dictionaries" element={<DictionarySettings />} />}
        {user.role === 'admin' && <Route path="admin/downloads" element={<RequestSettings />} />}
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  )
}
