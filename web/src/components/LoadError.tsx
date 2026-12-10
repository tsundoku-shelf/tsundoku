import { type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import './loaderror.css'

/** A page-level failed load: a compact centred block with an icon, the message and (for network errors) a retry button. */
export function LoadError({ kind = 'network', message, onRetry, children }: { kind?: 'network' | 'notFound'; message?: string; onRetry?: () => void; children?: ReactNode }) {
  const { t } = useTranslation()
  const text = message ?? (kind === 'notFound' ? t('loadError.notFound') : t('errors.network'))
  return (
    <div className="le" role={kind === 'network' ? 'alert' : undefined}>
      <svg className="le-icon" width="40" height="40" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        {kind === 'network' ? (
          <path d="M3 3l18 18M9.5 5.6A6 6 0 0 1 17.8 10 4.5 4.5 0 0 1 20 17.5M7 18.5h9M4.6 10.4A4.5 4.5 0 0 0 7 18.5" />
        ) : (
          <>
            <path d="M5 4.5A1.5 1.5 0 0 1 6.5 3H19v15H6.5A1.5 1.5 0 0 0 5 19.5z" />
            <path d="M5 19.5A1.5 1.5 0 0 0 6.5 21H19v-3M10 8.5a2 2 0 1 1 2.6 1.9c-.4.2-.6.5-.6 1v.4M12 14v.1" />
          </>
        )}
      </svg>
      <p className="le-text">{text}</p>
      {kind === 'network' && onRetry && (
        <button type="button" className="btn" onClick={onRetry}>
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M20 11a8 8 0 0 0-14.5-4.4M4 4v3.6h3.6M4 13a8 8 0 0 0 14.5 4.4M20 20v-3.6h-3.6" />
          </svg>
          {t('loadError.retry')}
        </button>
      )}
      {children}
    </div>
  )
}
