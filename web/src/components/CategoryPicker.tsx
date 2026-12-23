import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { chipsOf, flatten, full, ids, toggleRow } from './categoryTree'
import type { CategoryNode } from '../api/requests'
import './categorypicker.css'
import { useBackClose } from './useBackClose'
import { naturalHeight, POPUP_MARGIN, popupLeft, popupPlacement, usePopupPosition, type PopupPlacement } from '../lib/usePopupPosition'

const MAX_HEIGHT = 340

type Pos = PopupPlacement & { left: number; width: number }

/** As wide as the field but at least 240px, kept inside the viewport. */
function position(r: DOMRect, p: HTMLElement): Pos {
  const vw = document.documentElement.clientWidth
  const placement = popupPlacement(r, naturalHeight(p), window.innerHeight, { minHeight: 120, maxHeight: MAX_HEIGHT })
  const width = Math.min(Math.max(r.width, 240), vw - 2 * POPUP_MARGIN)
  return { ...placement, left: popupLeft(r.left, width, vw), width }
}

/**
 * A multi-select for Newznab categories: the selection shows as removable chips in the field, the
 * popover is a checklist of groups with their children indented below. Following the combobox pattern:
 * focus stays on the trigger, arrows move, Space or Enter toggles, Escape closes.
 */
export function CategoryPicker({ label, value, onChange, tree, placeholder }: { label: string; value: number[]; onChange: (v: number[]) => void; tree: CategoryNode[]; placeholder: string }) {
  const { t } = useTranslation()
  const uid = useId()
  const optId = (i: number) => `${uid}-opt-${i}`
  const field = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(0)
  const [pos, setPos] = useState<Pos | null>(null)
  const rows = flatten(tree)
  const on = new Set(value)
  const chips = chipsOf(tree, value)

  const close = useCallback((refocus = false) => {
    setOpen(false)
    setPos(null)
    if (refocus) trigger.current?.focus()
  }, [])

  useBackClose(open, () => close())

  const place = usePopupPosition(open, field, panel, position, setPos, close)
  useLayoutEffect(() => {
    if (open) place()
  }, [open, place, value, chips.length])

  useEffect(() => {
    if (open && pos) document.getElementById(optId(active))?.scrollIntoView({ block: 'nearest' })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, pos, active])

  const toggle = (i: number) => rows[i] && onChange(toggleRow(rows[i], value))

  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    if (e.ctrlKey || e.metaKey || e.altKey) return
    const last = rows.length - 1
    const swallow = () => {
      e.preventDefault()
      e.stopPropagation()
    }
    switch (e.key) {
      case 'ArrowDown':
        swallow()
        if (open) setActive((a) => Math.min(last, a + 1))
        else setOpen(true)
        return
      case 'ArrowUp':
        swallow()
        if (open) setActive((a) => Math.max(0, a - 1))
        else setOpen(true)
        return
      case 'Home':
      case 'End':
        if (open) {
          swallow()
          setActive(e.key === 'Home' ? 0 : last)
        }
        return
      case 'Enter':
      case ' ':
        swallow()
        if (open) toggle(active)
        else setOpen(true)
        return
      case 'Escape':
        if (open) {
          swallow()
          close(true)
        }
        return
      case 'Backspace':
        if (!open && chips.length > 0) onChange(value.filter((v) => !chips[chips.length - 1].remove.includes(v)))
    }
  }

  return (
    <div className="catpick">
      <div
        ref={field}
        className={`catpick-field${open ? ' open' : ''}`}
        onClick={(e) => {
          if (e.target === e.currentTarget) {
            if (open) close()
            else {
              trigger.current?.focus()
              setOpen(true)
            }
          }
        }}
      >
        {chips.map((c) => (
          <span key={c.key} className="catpick-chip">
            <span className="catpick-chip-label">{c.label}</span>
            <button type="button" className="catpick-x" aria-label={t('catpick.remove', { name: c.label })} onClick={() => onChange(value.filter((v) => !c.remove.includes(v)))}>
              <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" aria-hidden="true">
                <path d="M6 6l12 12M18 6L6 18" />
              </svg>
            </button>
          </span>
        ))}
        <button
          ref={trigger}
          type="button"
          role="combobox"
          aria-haspopup="listbox"
          aria-expanded={open}
          aria-controls={open ? `${uid}-list` : undefined}
          aria-activedescendant={open && pos ? optId(active) : undefined}
          aria-label={label}
          className="catpick-trigger"
          onClick={() => (open ? close() : setOpen(true))}
          onKeyDown={onKeyDown}
          onBlur={() => open && close()}
        >
          <span className="catpick-ph">{chips.length === 0 ? placeholder : t('catpick.add')}</span>
          <svg className="sel-chevron" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M6 9l6 6 6-6" />
          </svg>
        </button>
      </div>
      {open &&
        createPortal(
          <div
            ref={panel}
            id={`${uid}-list`}
            role="listbox"
            aria-multiselectable="true"
            aria-label={label}
            className={`sel-panel catpick-panel${pos?.above ? ' above' : ''}`}
            style={pos ? { left: pos.left, top: pos.top, bottom: pos.bottom, width: pos.width, maxHeight: pos.maxHeight } : { left: 0, top: 0, visibility: 'hidden' }}
            onMouseDown={(e) => e.preventDefault()}
          >
            {rows.map((r, i) => {
              const group = r.parent === null
              const all = group ? full(r.node, on) : on.has(r.node.id)
              const some = group && !all && ids(r.node).some((x) => on.has(x))
              return (
                <div
                  key={r.node.id}
                  id={optId(i)}
                  role="option"
                  aria-selected={all}
                  className={`sel-opt catpick-opt${group ? ' group' : ' child'}${i === active ? ' active' : ''}${all ? ' on' : ''}${some ? ' part' : ''}`}
                  onClick={() => {
                    setActive(i)
                    toggle(i)
                  }}
                >
                  <span className="sel-label">{group ? r.node.name : r.node.name.startsWith(`${r.parent!.name}/`) ? r.node.name.slice(r.parent!.name.length + 1) : r.node.name}</span>
                  <span className="sel-hint">{r.node.id}</span>
                  <svg className="sel-check catpick-mark" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                    <path d={some ? 'M6 12h12' : 'M5 12.5l4.5 4.5L19 7.5'} />
                  </svg>
                </div>
              )
            })}
          </div>,
          document.body,
        )}
    </div>
  )
}
