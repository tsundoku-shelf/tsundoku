import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, type KeyboardEvent, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { CloseIcon } from './icons'
import { lockScroll } from './scrollLock'
import { useBackClose } from './useBackClose'

const FOCUSABLE = 'a[href], button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex]:not([tabindex="-1"])'

/**
 * A panel that slides in from the right on wide screens and fills the screen from the bottom on a
 * phone. Escape and the backdrop close it; focus stays inside while it is open and returns afterwards.
 */
export function Sheet({
  open,
  title,
  subtitle,
  headerExtra,
  onClose,
  children,
  footer,
  stacked = false,
  className = '',
}: {
  open: boolean
  title: string
  subtitle?: string
  /** Shown between the title and the close button. */
  headerExtra?: ReactNode
  onClose: () => void
  children: ReactNode
  footer?: ReactNode
  /** Opened on top of another sheet. */
  stacked?: boolean
  className?: string
}) {
  // Taken back as soon as `open` turns false, not only after the exit animation.
  useBackClose(open, onClose)
  // In the body, so a transformed page transition above cannot become the containing block.
  return createPortal(<AnimatePresence>{open && <Panel title={title} subtitle={subtitle} headerExtra={headerExtra} onClose={onClose} footer={footer} stacked={stacked} className={className}>{children}</Panel>}</AnimatePresence>, document.body)
}

function Panel({ title, subtitle, headerExtra, onClose, children, footer, stacked, className }: { title: string; subtitle?: string; headerExtra?: ReactNode; onClose: () => void; children: ReactNode; footer?: ReactNode; stacked: boolean; className: string }) {
  const { t } = useTranslation()
  const root = useRef<HTMLDivElement>(null)
  const phone = typeof window !== 'undefined' && window.matchMedia('(max-width: 720px)').matches

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null
    root.current?.focus()
    const unlock = lockScroll()
    return () => {
      unlock()
      before?.focus?.()
    }
  }, [])

  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.stopPropagation()
      onClose()
      return
    }
    if (e.key !== 'Tab' || !root.current) return
    const items = [...root.current.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((el) => el.offsetParent !== null)
    if (items.length === 0) return
    const first = items[0]
    const last = items[items.length - 1]
    if (e.shiftKey && (document.activeElement === first || document.activeElement === root.current)) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }

  return (
    <motion.div
      className={`sheet-scrim motion${stacked ? ' stacked' : ''}`}
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.18 }}
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <motion.div
        ref={root}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        tabIndex={-1}
        className={`sheet motion ${className}`}
        onKeyDown={onKey}
        initial={phone ? { y: '100%' } : { x: 56, opacity: 0 }}
        animate={phone ? { y: 0 } : { x: 0, opacity: 1 }}
        exit={phone ? { y: '100%' } : { x: 56, opacity: 0 }}
        transition={{ duration: 0.26, ease: [0.22, 1, 0.36, 1] }}
      >
        <header className="sheet-head">
          <div className="sheet-title">
            <h2>{title}</h2>
            {subtitle && <span className="meta">{subtitle}</span>}
          </div>
          {headerExtra}
          <button type="button" className="btn icon" onClick={onClose} aria-label={t('actions.close')}>
            <CloseIcon />
          </button>
        </header>
        <div className="sheet-body">{children}</div>
        {footer && <footer className="sheet-foot">{footer}</footer>}
      </motion.div>
    </motion.div>
  )
}
