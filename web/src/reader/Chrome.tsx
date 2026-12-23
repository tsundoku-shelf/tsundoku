import { AnimatePresence, motion } from 'motion/react'
import type { ReactNode } from 'react'
import { canFullscreen, toggleFullscreen, useFullscreen } from './fullscreen'
import { IconBack, IconClose, IconFullscreen, IconFullscreenExit, IconSliders } from './icons'
import { useBackClose } from '../components/useBackClose'
import { useTranslation } from 'react-i18next'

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
  /** Label of the close button of the settings panel. */
  closeLabel: string
  onToggle: () => void
}

/**
 * Shared top and bottom bar plus the display settings popover. Shape and type come from the app
 * theme (CSS in reader.css), colours from the paper the engine paints (data-dark on .reader).
 */
export function Chrome(p: ChromeProps) {
  const { t } = useTranslation()
  const full = useFullscreen()
  const fullLabel = t(full ? 'reader.fullscreenExit' : 'reader.fullscreen')
  useBackClose(!!(p.visible && p.settingsOpen && p.panel), p.onSettings)
  return (
    <>
      <header className="rd-bar rd-top" data-hidden={!p.visible} inert={!p.visible}>
        <button type="button" className="btn rd-ib rd-back" onClick={p.onBack} aria-label={p.backLabel}>
          <IconBack />
          <span>{p.backText}</span>
        </button>
        {p.leading}
        <div className="rd-title">
          <span className="rd-title-main">{p.title}</span>
          {p.subtitle && <span className="rd-title-sub">{p.subtitle}</span>}
        </div>
        {p.actions}
        {canFullscreen() && (
          // No aria-pressed: the label already says what the button does.
          <button type="button" className="btn icon rd-ib" aria-label={fullLabel} title={fullLabel} data-on={full} onClick={toggleFullscreen}>
            {full ? <IconFullscreenExit /> : <IconFullscreen />}
          </button>
        )}
        {!p.hideSettings && (
          <button
            type="button"
            className="btn icon rd-ib"
            aria-label={p.settingsLabel}
            aria-haspopup="dialog"
            aria-expanded={p.settingsOpen}
            data-on={p.settingsOpen}
            onClick={p.onSettings}
          >
            <IconSliders />
          </button>
        )}
      </header>

      <footer className="rd-bar rd-bottom" data-hidden={!p.visible} inert={!p.visible}>
        {p.bottom}
      </footer>

      <AnimatePresence>
        {p.visible && p.settingsOpen && p.panel && (
          <>
            <motion.div className="rd-dim" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.2 }} onClick={p.onSettings} aria-hidden="true" />
            <motion.section
              className="rd-side right"
              role="dialog"
              aria-label={p.settingsLabel}
              initial={{ opacity: 0, x: 40 }}
              animate={{ opacity: 1, x: 0 }}
              exit={{ opacity: 0, x: 40 }}
              transition={{ duration: 0.26, ease: EASE }}
            >
              <div className="rd-side-head">
                <h2>{p.settingsLabel}</h2>
                <button type="button" className="btn icon sm" aria-label={p.closeLabel} onClick={p.onSettings}>
                  <IconClose width={16} height={16} />
                </button>
              </div>
              <div className="rd-side-body">{p.panel}</div>
            </motion.section>
          </>
        )}
      </AnimatePresence>

      <button type="button" className="rd-sr" onClick={p.onToggle}>
        {p.toggleLabel}
      </button>
    </>
  )
}
