// First, so that the browser's install prompt event is caught before the app has started.
import './pwa/install'
// Also early: its popstate listener must be registered before the router's.
import './components/useBackClose'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MotionConfig } from 'motion/react'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import '@fontsource-variable/inter'
import '@fontsource-variable/newsreader'
import '@fontsource-variable/space-grotesk'
import './logo-font.css'
import { ApiError } from './api/client'
import App from './App.tsx'
import './i18n'
import './index.css'
import './styles/ui.css'
import './components/select.css'
import './components/shelf/shelf.css'
import './components/authors/authors.css'
import './pages/library.css'
import './pages/series-list.css'
import './pages/home.css'
import './pages/admin.css'
import './pages/review.css'
import './pages/requests.css'
import './pages/libraries.css'
import { reloadOnceForStaleChunk } from './lib/lazyWithReload'
import { installTouchMenuGuard } from './lib/touchMenu'
import { applyColorMode, applyTheme, cachedColorMode, cachedTheme } from './themes'

// Before the first render, so the login page already wears the last used theme.
applyTheme(cachedTheme())
applyColorMode(cachedColorMode())

// A long press on touch devices must not open the browser's menu for links and pictures.
installTouchMenuGuard(document)

// Vite fires this when the preload of a dynamic import fails (stale chunk after a deploy).
window.addEventListener('vite:preloadError', (event) => {
  if (reloadOnceForStaleChunk()) event.preventDefault()
})

const queryClient = new QueryClient({
  defaultOptions: {
    // Do not retry requests the server refused; only network hiccups and server errors.
    queries: { retry: (n, err) => n < 2 && !(err instanceof ApiError && err.status < 500) },
  },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        {/* Animations follow the system's "reduce motion" setting. */}
        <MotionConfig reducedMotion="user">
          <App />
        </MotionConfig>
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
)
