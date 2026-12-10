import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Logo } from './Logo'
import { Spinner } from './busy'
import './serverdown.css'

/** Seconds between automatic attempts: grows with every failure, then stays at the last value. */
const DELAYS = [5, 10, 20, 30, 60]
const delayFor = (failures: number) => DELAYS[Math.min(failures, DELAYS.length - 1)]

function useOnline() {
  const [online, setOnline] = useState(() => navigator.onLine)
  useEffect(() => {
    const on = () => setOnline(true)
    const off = () => setOnline(false)
    window.addEventListener('online', on)
    window.addEventListener('offline', off)
    return () => {
      window.removeEventListener('online', on)
      window.removeEventListener('offline', off)
    }
  }, [])
  return online
}

function useVisible() {
  const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden')
  useEffect(() => {
    const change = () => setVisible(document.visibilityState !== 'hidden')
    document.addEventListener('visibilitychange', change)
    return () => document.removeEventListener('visibilitychange', change)
  }, [])
  return visible
}

/** Full-screen "server cannot be reached" page with an automatic retry (backoff) and a manual button. */
export function ServerDown({ checking, onRetry }: { checking: boolean; onRetry: () => void }) {
  const { t } = useTranslation()
  const online = useOnline()
  const visible = useVisible()
  const [remaining, setRemaining] = useState(DELAYS[0])
  // Failed attempts so far; the first one (the app start) has already happened.
  const failures = useRef(1)
  const wasChecking = useRef(checking)
  const retryRef = useRef(onRetry)
  useEffect(() => {
    retryRef.current = onRetry
  })

  // A finished (failed) check starts the next countdown.
  useEffect(() => {
    if (wasChecking.current && !checking) {
      setRemaining(delayFor(failures.current))
      failures.current += 1
    }
    wasChecking.current = checking
  }, [checking])

  // Count down while the page is visible and the device is online.
  const running = online && visible && !checking
  useEffect(() => {
    if (!running) return
    const id = window.setInterval(() => setRemaining((r) => Math.max(0, r - 1)), 1000)
    return () => window.clearInterval(id)
  }, [running])
  useEffect(() => {
    if (running && remaining <= 0) retryRef.current()
  }, [running, remaining])

  // Back online or back in the foreground (iOS resumes a PWA this way): try at once.
  useEffect(() => {
    const now = () => {
      if (document.visibilityState !== 'hidden' && navigator.onLine) retryRef.current()
    }
    window.addEventListener('online', now)
    document.addEventListener('visibilitychange', now)
    return () => {
      window.removeEventListener('online', now)
      document.removeEventListener('visibilitychange', now)
    }
  }, [])

  const manual = useCallback(() => {
    failures.current = 0
    onRetry()
  }, [onRetry])

  return (
    <main className="sd">
      <div className="sd-col">
        <div className="sd-logo">
          <Logo />
        </div>
        <div className={`sd-scene${checking ? ' sd-checking' : ''}`} aria-hidden="true">
          <div className="sd-row">
            {[1, 2, 3].map((n) => (
              <span key={n} className={`sd-sp sd-sp-${n}`} />
            ))}
            <span className="sd-gap">
              <span className="sd-fallen" />
            </span>
            {[4, 5, 6].map((n) => (
              <span key={n} className={`sd-sp sd-sp-${n}`} />
            ))}
          </div>
          <div className="sd-board" />
        </div>
        <section className="sd-card">
          <h1 className="sd-title">{t('serverDown.title')}</h1>
          <p className="sd-text">{t('serverDown.body')}</p>
          <p className="sd-status" aria-live="polite">
            <span className={`sd-dot${checking ? ' busy' : !online ? ' off' : ''}`} aria-hidden="true" />
            {checking ? (
              <>
                <Spinner /> {t('serverDown.checking')}
              </>
            ) : !online ? (
              t('serverDown.offline')
            ) : (
              <>
                <span aria-hidden="true">{t('serverDown.countdown', { n: remaining })}</span>
                <span className="sd-sr">{t('serverDown.waiting')}</span>
              </>
            )}
          </p>
          <button type="button" className="btn primary sd-retry" onClick={manual} disabled={checking}>
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M20 11a8 8 0 0 0-14.5-4.4M4 4v3.6h3.6M4 13a8 8 0 0 0 14.5 4.4M20 20v-3.6h-3.6" />
            </svg>
            {t('serverDown.retry')}
          </button>
        </section>
        <p className="sd-hint">{t('serverDown.hint')}</p>
      </div>
    </main>
  )
}
