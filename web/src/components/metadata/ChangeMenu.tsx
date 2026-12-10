import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { PencilIcon } from '../icons'

export type ChangeItem = { id: string; icon: ReactNode; label: string; description: string; onSelect: () => void; disabled?: boolean }

/** The "Change" pill on the corner of a picture tile. Without items it is a plain button, with items it opens a menu. */
export function ChangeMenu({ items, onClick, disabled, label }: { items?: ChangeItem[]; onClick?: () => void; disabled?: boolean; label: string }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const menuId = useId()

  const entries = () => [...(panel.current?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? [])]
  const close = (refocus: boolean) => {
    setOpen(false)
    if (refocus) button.current?.focus()
  }

  useEffect(() => {
    if (!open) return
    entries()[0]?.focus()
    const onPointer = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    const onFocus = (e: FocusEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', onPointer)
    document.addEventListener('focusin', onFocus)
    return () => {
      document.removeEventListener('pointerdown', onPointer)
      document.removeEventListener('focusin', onFocus)
    }
  }, [open])

  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape') {
      // The sheet closes on Escape too: only the menu goes.
      e.stopPropagation()
      close(true)
      return
    }
    if (e.key === 'Tab') return close(false)
    const list = entries()
    const at = list.indexOf(document.activeElement as HTMLElement)
    const go = (i: number) => {
      e.preventDefault()
      list[(i + list.length) % list.length]?.focus()
    }
    if (e.key === 'ArrowDown') go(at + 1)
    else if (e.key === 'ArrowUp') go(at - 1)
    else if (e.key === 'Home') go(0)
    else if (e.key === 'End') go(list.length - 1)
  }

  return (
    <div className="change" ref={root}>
      <button
        ref={button}
        type="button"
        className="change-btn"
        disabled={disabled}
        aria-label={label}
        {...(items ? { 'aria-haspopup': 'menu' as const, 'aria-expanded': open, 'aria-controls': open ? menuId : undefined } : {})}
        onClick={items ? () => setOpen(!open) : onClick}
        onKeyDown={(e) => {
          if (items && e.key === 'ArrowDown' && !open) {
            e.preventDefault()
            setOpen(true)
          }
        }}
      >
        <PencilIcon />
        <span>{t('metadata.edit.change')}</span>
      </button>
      {open && items && (
        <div ref={panel} id={menuId} className="change-menu" role="menu" aria-label={label} onKeyDown={onKey}>
          {items.map((it) => (
            <button
              key={it.id}
              type="button"
              role="menuitem"
              className="change-item"
              disabled={it.disabled}
              onClick={() => {
                close(true)
                it.onSelect()
              }}
            >
              <span className="change-item-icon" aria-hidden="true">{it.icon}</span>
              <span className="change-item-text">
                <strong>{it.label}</strong>
                <span className="muted">{it.description}</span>
              </span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
