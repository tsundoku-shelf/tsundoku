import { type ReactNode } from 'react'
import { InfoIcon, TickIcon } from './icons'
import './notice.css'

/**
 * A small inline status for panels: a tinted rounded strip with an icon and a short text, e.g. "queued"
 * under a button. `ok` is the green confirmation, `error` the red failure (announced as an alert), `busy` a
 * neutral "still working". `icon` replaces the kind's icon.
 */
export function StatusNote({ kind = 'ok', icon, children }: { kind?: 'ok' | 'error' | 'busy'; icon?: ReactNode; children: ReactNode }) {
  return (
    <div className={`status-note ${kind}`} role={kind === 'error' ? 'alert' : 'status'}>
      {icon ?? (kind === 'ok' ? <TickIcon size={15} /> : <InfoIcon />)}
      <span>{children}</span>
    </div>
  )
}
