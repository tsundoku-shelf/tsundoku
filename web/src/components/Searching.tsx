import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import './searching.css'

/** Whole seconds since the component appeared; ticks once a second. */
function useElapsed(): number {
  const [s, setS] = useState(0)
  useEffect(() => {
    const start = Date.now()
    const id = window.setInterval(() => setS(Math.floor((Date.now() - start) / 1000)), 1000)
    return () => window.clearInterval(id)
  }, [])
  return s
}

/**
 * Shown while a search runs: a status line with a small animated indicator and an elapsed-seconds
 * counter, above placeholder rows with a shimmer. Without motion (prefers-reduced-motion) the
 * indicator and the placeholders are static. Only the status line is announced.
 */
export function Searching({ label, shape, rows = 4 }: { label: string; shape: 'release' | 'hit'; rows?: number }) {
  const { t } = useTranslation()
  const elapsed = useElapsed()
  return (
    <div className="searching">
      <p className="searching-status">
        <span className="searching-dots" aria-hidden="true">
          <i />
          <i />
          <i />
        </span>
        <span role="status">{label}</span>
        <span className="searching-time" aria-hidden="true">
          {t('searching.elapsed', { count: elapsed })}
        </span>
      </p>
      <ul className={`searching-rows ${shape}`} aria-hidden="true">
        {Array.from({ length: rows }, (_, i) => (
          <li key={i} className="searching-row" style={{ animationDelay: `${i * 90}ms` }}>
            {shape === 'hit' && <span className="skel searching-cover" />}
            <span className="searching-lines">
              <span className="skel searching-line w70" />
              <span className="skel searching-line w45" />
              <span className="skel searching-line w30" />
            </span>
            {shape === 'release' && <span className="skel searching-btn" />}
          </li>
        ))}
      </ul>
    </div>
  )
}
