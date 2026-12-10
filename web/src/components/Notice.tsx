import { type ReactNode } from 'react'
import './notice.css'

const ICONS = {
  plug: 'M9 3v5M15 3v5M6 8h12v3a6 6 0 0 1-12 0zM12 17v4',
  search: 'M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM20 20l-4-4M8.5 11h5',
  offline: 'M3 3l18 18M9.5 5.6A6 6 0 0 1 17.8 10 4.5 4.5 0 0 1 20 17.5M7 18.5h9M4.6 10.4A4.5 4.5 0 0 0 7 18.5',
  warn: 'M12 4 2.5 20h19zM12 10v4.5M12 17.5v.1',
  info: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 11v5M12 7.5v.1',
} as const

export type NoticeIcon = keyof typeof ICONS

/**
 * A calm state block for sheets and panels: a tinted round icon, a short bold title, muted text and
 * optional actions. Inside a sheet body it takes the remaining height and centres itself.
 */
export function Notice({ icon = 'info', title, children, actions, alert = false }: { icon?: NoticeIcon; title: string; children?: ReactNode; actions?: ReactNode; alert?: boolean }) {
  return (
    <div className="notice-wrap">
      <div className="notice" role={alert ? 'alert' : 'status'}>
        <span className="notice-badge" aria-hidden="true">
          <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round">
            <path d={ICONS[icon]} />
          </svg>
        </span>
        <strong className="notice-title">{title}</strong>
        {children && <p className="notice-body">{children}</p>}
        {actions && <div className="notice-actions">{actions}</div>}
      </div>
    </div>
  )
}
