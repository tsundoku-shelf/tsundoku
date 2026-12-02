import { AnimatePresence, motion } from 'motion/react'
import type { ReactNode } from 'react'
import { IconBack, IconSliders } from './icons'

const EASE = [0.2, 0.8, 0.2, 1] as const

export type ChromeProps = {
  visible: boolean
  title: string
  subtitle?: string
  backText: string
  backLabel: string
  onBack: () => void
  settingsLabel: string
  settingsOpen: boolean
  onSettings: () => void
  /** Phone layouts have their own display settings entry in the bottom bar. */
  hideSettings?: boolean
  /** Engine specific buttons right after the back button (contents). */
  leading?: ReactNode
  /** Engine specific buttons (contents, search, bookmark) shown before the settings button. */
  actions?: ReactNode
  /** Content of the bottom bar (page thumbnails, progress track, ...). */
  bottom: ReactNode
  /** Content of the display settings popover. */
  panel: ReactNode
  /** Keyboard users reach the hidden bars through this button. */
  toggleLabel: string
  onToggle: () => void
}

/**
 * Shared top and bottom bar plus the display settings popover. Shape and type come from the app
 * theme (CSS in reader.css), colours from the paper the engine paints (data-dark on .reader).
 */
export function Chrome(p: ChromeProps) {
  return (
    <>
      <motion.header
        className="rd-bar rd-top"
        initial={false}
        animate={{ y: p.visible ? 0 : '-100%', opacity: p.visible ? 1 : 0 }}
        transition={{ duration: 0.26, ease: EASE }}
        inert={!p.visible}
      >
        <button type="button" className="rd-btn rd-back" onClick={p.onBack} aria-label={p.backLabel}>
          <IconBack />
          <span>{p.backText}</span>
        </button>
        {p.leading}
        <div className="rd-title">
          <span className="rd-title-main">{p.title}</span>
          {p.subtitle && <span className="rd-title-sub">{p.subtitle}</span>}
        </div>
        {p.actions}
        {!p.hideSettings && (
        <button
          type="button"
          className="rd-btn rd-ico"
          aria-label={p.settingsLabel}
          aria-haspopup="dialog"
          aria-expanded={p.settingsOpen}
          data-on={p.settingsOpen}
          onClick={p.onSettings}
        >
          <IconSliders />
        </button>
        )}
      </motion.header>

      <motion.footer
        className="rd-bar rd-bottom"
        initial={false}
        animate={{ y: p.visible ? 0 : '100%', opacity: p.visible ? 1 : 0 }}
        transition={{ duration: 0.26, ease: EASE }}
        inert={!p.visible}
      >
        {p.bottom}
      </motion.footer>

      <AnimatePresence>
        {p.visible && p.settingsOpen && (
          <motion.section
            className="rd-pop"
            role="dialog"
            aria-label={p.settingsLabel}
            initial={{ opacity: 0, y: -8, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -8, scale: 0.98 }}
            transition={{ duration: 0.2, ease: EASE }}
          >
            {p.panel}
          </motion.section>
        )}
      </AnimatePresence>

      <button type="button" className="rd-sr" onClick={p.onToggle}>
        {p.toggleLabel}
      </button>
    </>
  )
}
