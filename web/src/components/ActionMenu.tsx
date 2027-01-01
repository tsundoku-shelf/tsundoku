import { createContext, useCallback, useContext, useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import './actionmenu.css'
import { CloseIcon } from './icons'
import { useBackClose } from './useBackClose'

const OpenContext = createContext(false)

const ROLES = '[role="menuitem"], [role="menuitemcheckbox"]'
const ITEMS = `:is(${ROLES}):not([aria-disabled="true"]):not(:disabled)`

/**
 * A "⋯" button with a popover menu for the rare actions of a header. The panel is rendered in the body (the header
 * clips its content) and placed next to the button: below it, or above when there is no room, and kept on screen.
 * It stays mounted while closed (hidden), so sheets opened by an item survive the menu closing.
 * Items are `role="menuitem"` or `"menuitemcheckbox"` elements; choosing one closes the menu unless it has `data-keep`.
 */
export function ActionMenu({ label, children }: { label: string; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null)
  const button = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const id = useId()
  useBackClose(open, () => setOpen(false))

  const place = useCallback(() => {
    const b = button.current
    const p = panel.current
    if (!b || !p) return
    const r = b.getBoundingClientRect()
    const w = p.offsetWidth
    const h = p.offsetHeight
    const vw = document.documentElement.clientWidth
    const left = Math.max(8, Math.min(r.right - w, vw - w - 8))
    const fitsBelow = r.bottom + 6 + h <= window.innerHeight - 8
    const fitsAbove = r.top - 6 - h >= 8
    setPos({ left, top: fitsBelow || !fitsAbove ? r.bottom + 6 : r.top - 6 - h })
  }, [])

  // Placed before the first paint, and again when the page scrolls or resizes under the open menu.
  useLayoutEffect(() => {
    if (!open) return
    place()
    window.addEventListener('resize', place)
    window.addEventListener('scroll', place, true)
    return () => {
      window.removeEventListener('resize', place)
      window.removeEventListener('scroll', place, true)
    }
  }, [open, place])

  useEffect(() => {
    if (!open) return
    panel.current?.querySelector<HTMLElement>(ITEMS)?.focus()
    const onDown = (e: PointerEvent) => {
      const n = e.target as Node
      if (!panel.current?.contains(n) && !button.current?.contains(n)) setOpen(false)
    }
    document.addEventListener('pointerdown', onDown)
    return () => document.removeEventListener('pointerdown', onDown)
  }, [open])

  const onKeyDown = (e: KeyboardEvent) => {
    if (!open) return
    if (e.key === 'Escape') {
      // Not the page's Escape (which would close the volume as well).
      e.preventDefault()
      setOpen(false)
      button.current?.focus()
      return
    }
    if (e.key === 'Tab') {
      setOpen(false)
      return
    }
    const items = [...(panel.current?.querySelectorAll<HTMLElement>(ITEMS) ?? [])]
    if (items.length === 0) return
    const at = items.indexOf(document.activeElement as HTMLElement)
    const go = (i: number) => {
      e.preventDefault()
      items[(i + items.length) % items.length].focus()
    }
    if (e.key === 'ArrowDown') go(at + 1)
    else if (e.key === 'ArrowUp') go(at < 0 ? items.length - 1 : at - 1)
    else if (e.key === 'Home') go(0)
    else if (e.key === 'End') go(items.length - 1)
  }

  const onPanelClick = (e: MouseEvent) => {
    const item = (e.target as Element).closest(ROLES)
    if (item && !item.closest('[data-keep]')) setOpen(false)
  }

  return (
    // The panel is a portal, but its key events still bubble through here in the React tree.
    <span onKeyDown={onKeyDown} className="menu-wrap">
      <button
        ref={button}
        type="button"
        className="btn icon menu-btn"
        aria-label={label}
        title={label}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen(!open)}
      >
        <svg width="18" height="18" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
          <circle cx="5" cy="12" r="1.8" />
          <circle cx="12" cy="12" r="1.8" />
          <circle cx="19" cy="12" r="1.8" />
        </svg>
      </button>
      {createPortal(
        <div
          ref={panel}
          id={id}
          role="menu"
          aria-label={label}
          className="menu-panel"
          hidden={!open}
          style={pos ? { left: pos.left, top: pos.top } : { left: 0, top: 0, visibility: 'hidden' }}
          onClick={onPanelClick}
        >
          <OpenContext.Provider value={open}>{children}</OpenContext.Provider>
        </div>,
        document.body,
      )}
    </span>
  )
}

/** A destructive menu item that asks again in place (question with confirm and cancel), like ConfirmButton. */
export function MenuConfirm({ icon, label, question, onConfirm, disabled }: { icon: ReactNode; label: string; question: string; onConfirm: () => void; disabled?: boolean }) {
  const { t } = useTranslation()
  const open = useContext(OpenContext)
  const [asking, setAsking] = useState(false)
  // A reopened menu starts with the plain item again (state adjusted while rendering, not in an effect).
  const [wasOpen, setWasOpen] = useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (!open) setAsking(false)
  }
  if (!asking) {
    return (
      <button type="button" role="menuitem" className="menuitem bad" data-keep disabled={disabled} onClick={() => setAsking(true)}>
        {icon}
        {label}
      </button>
    )
  }
  return (
    <div className="menu-confirm" role="group" aria-label={question}>
      <span className="menu-confirm-q">{question}</span>
      <button type="button" role="menuitem" className="menuitem bad strong" disabled={disabled} onClick={onConfirm} autoFocus>
        {icon}
        {label}
      </button>
      <button type="button" role="menuitem" className="menuitem" data-keep onClick={() => setAsking(false)}>
        <CloseIcon />
        {t('actions.cancel')}
      </button>
    </div>
  )
}
