import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, type MouseEvent, type ReactNode } from 'react'
import { canFullscreen, toggleFullscreen, useFullscreen } from './fullscreen'
import { IconBack, IconClose, IconFullscreen, IconFullscreenExit, IconSliders } from './icons'
import { setNightPanel, useNightPanel } from './night/night'
import { NightButton, NightPanel } from './night/NightPanel'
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
  /** The night light panel opens: the engine closes what else is open. */
  onNightOpen?: () => void
  /** Phone layouts have their own display settings entry in the bottom bar (and the night light there). */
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

  // ---- night light: its panel goes above the bottom bar on phones, below the top bar otherwise ----
  const nightOpen = useNightPanel()
  const night = p.visible && nightOpen
  const closeNight = () => setNightPanel(false)
  const onNightOpen = useRef(p.onNightOpen)
  useEffect(() => {
    onNightOpen.current = p.onNightOpen
  })
  useEffect(() => {
    if (nightOpen) onNightOpen.current?.()
  }, [nightOpen])
  // One panel at a time, and none without the bars.
  useEffect(() => {
    if (p.settingsOpen || !p.visible) closeNight()
  }, [p.settingsOpen, p.visible])
  const onBarClick = (e: MouseEvent) => {
    const button = (e.target as Element).closest('button')
    if (button && !button.matches('[data-night]') && !button.closest('.night-panel')) closeNight()
  }
  useBackClose(night, closeNight)
  // Before the engines' own Escape handling, which leaves prevented events alone.
  useEffect(() => {
    if (!night) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return
      e.preventDefault()
      closeNight()
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [night])
  const nightPanel = (below: boolean) => <AnimatePresence>{night && <NightPanel below={below} />}</AnimatePresence>

  return (
    <>
      <header className="rd-bar rd-top" data-hidden={!p.visible} inert={!p.visible} onClickCapture={onBarClick}>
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
        {!p.hideSettings && <NightButton />}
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
        {!p.hideSettings && nightPanel(true)}
      </header>

      <footer className="rd-bar rd-bottom" data-hidden={!p.visible} inert={!p.visible} onClickCapture={onBarClick}>
        {p.bottom}
        {p.hideSettings && nightPanel(false)}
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
