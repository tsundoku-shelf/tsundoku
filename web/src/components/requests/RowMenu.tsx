import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useBackClose } from '../useBackClose'
import { Svg } from './icons'
import { PATH } from './paths'

/** A button with a short list of actions below it. */
export function RowMenu({ label, children }: { label: string; children: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLSpanElement>(null)
  useBackClose(open, () => setOpen(false))
  useEffect(() => {
    if (!open) return
    const away = (e: MouseEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    document.addEventListener('mousedown', away)
    document.addEventListener('keydown', key)
    return () => {
      document.removeEventListener('mousedown', away)
      document.removeEventListener('keydown', key)
    }
  }, [open])
  return (
    <span className="req-menu-wrap" ref={root}>
      <button type="button" className="btn icon" aria-label={label} title={label} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)}>
        <Svg d={PATH.more} />
      </button>
      {open && (
        <div className="req-menu" role="menu" aria-label={label}>
          {children(() => setOpen(false))}
        </div>
      )}
    </span>
  )
}

export function MenuItem({ icon, onClick, children, danger }: { icon: string; onClick: () => void; children: ReactNode; danger?: boolean }) {
  return (
    <button type="button" role="menuitem" className={`req-menu-item${danger ? ' danger' : ''}`} onClick={onClick}>
      <Svg d={icon} />
      {children}
    </button>
  )
}
