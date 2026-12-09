import { lazy, Suspense, useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, Route, Routes } from 'react-router'
import { ApiError } from './api'
import { atLeast, useAuth } from './auth'
import { lastUser, rememberUser } from './offline/session'
import { useOffline } from './offline/store'
import { useProgressSync } from './offline/sync'
import Account from './pages/Account'
import AuthorPage from './pages/AuthorPage'
import Conversions from './pages/Conversions'
import DictionarySettings from './pages/DictionarySettings'
import Home from './pages/Home'
import Layout from './pages/Layout'
import Offline from './pages/Offline'
import OfflineLayout from './pages/OfflineLayout'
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

  const user = auth.data?.user ?? null
  // The user of an earlier session may not see downloads of another user; the downloads of the same user stay.
  useEffect(() => {
    if (user) void rememberUser(user)
  }, [user])
  useProgressSync(!!user)

  // No connection at start (the server cannot be reached, as opposed to refusing): with downloaded
  // books of the last signed-in user the app opens as a small offline shell instead of an error.
  const { books } = useOffline()
  const previous = lastUser()
  const unreachable = auth.isError && !(auth.error instanceof ApiError)
  const offlineUser = unreachable && previous && books?.some((b) => b.userId === previous.id) ? previous : null
  // When the connection is back, the auth state is fetched again and the normal app takes over.
  useEffect(() => {
    if (!unreachable) return
    const retry = () => void auth.refetch()
    window.addEventListener('online', retry)
    return () => window.removeEventListener('online', retry)
  }, [unreachable, auth])

  if (auth.isPending || (unreachable && books === null)) return <main className="auth-page" aria-busy />
  if (auth.isError && !offlineUser) {
    return (
      <main className="auth-page">
        <p className="error">{t('errors.network')}</p>
        <button onClick={() => auth.refetch()}>{t('actions.retry')}</button>
      </main>
    )
  }
  let minLength = 0
  let sso: string | null = null
  if (!offlineUser && auth.data) {
    const { setup_required, password_min_length, password_login: passwordLogin } = auth.data
    minLength = password_min_length
    sso = auth.data.sso?.name ?? null
    if (setup_required) return <Setup minLength={minLength} />
    if (!user) return <Login sso={sso} passwordLogin={passwordLogin} />
  }
  const me = offlineUser ?? user!

  // One route table for both modes, so a book that is open stays open when the connection returns.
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
      {offlineUser ? (
        // Offline shell: the offline books and the reader; everything else leads back to the list.
        <Route element={<OfflineLayout />}>
          <Route path="offline" element={<Offline />} />
          <Route path="*" element={<Navigate to="/offline" replace />} />
        </Route>
      ) : (
        <Route element={<Layout user={me} />}>
          <Route index element={<Home user={me} />} />
          <Route path="library" element={<Library />} />
          <Route path="library/:id" element={<LibraryView />} />
          <Route path="library/:id/review" element={<ReviewQueue />} />
          {atLeast(me.role, 'librarian') && <Route path="conversions" element={<Conversions />} />}
          <Route path="requests" element={<Requests user={me} />} />
          <Route path="offline" element={<Offline />} />
          <Route path="series/:id" element={<SeriesPage />} />
          <Route path="author/:id" element={<AuthorPage />} />
          <Route path="book/:id" element={<BookPage />} />
          <Route path="account" element={<Account user={me} minLength={minLength} sso={sso} />} />
          {me.role === 'admin' && <Route path="admin/users" element={<Users me={me} minLength={minLength} />} />}
          {me.role === 'admin' && <Route path="admin/libraries" element={<Libraries />} />}
          {me.role === 'admin' && <Route path="admin/metadata" element={<MetadataSettings />} />}
          {me.role === 'admin' && <Route path="admin/dictionaries" element={<DictionarySettings />} />}
          {me.role === 'admin' && <Route path="admin/downloads" element={<RequestSettings />} />}
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      )}
    </Routes>
  )
}
