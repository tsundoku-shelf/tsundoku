import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useBackClose } from './useBackClose'

export type SelectOption = {
  value: string
  label: string
  /** Language of the label when it differs from the page (set on the option element). */
  lang?: string
  /** Muted text on the right, e.g. a raw code. */
  hint?: string
  /** Shown before the label, in the trigger and in the list (a flag, a globe). */
  icon?: ReactNode
}

export type SelectSize = 'field' | 'form' | 'compact'

type Props = {
  value: string
  onChange: (value: string) => void
  options: SelectOption[]
  id?: string
  disabled?: boolean
  /** field: 48px like the account inputs (default), form: 40px for dense forms, compact: borderless text for corners. */
  size?: SelectSize
  className?: string
  'aria-label'?: string
  'aria-labelledby'?: string
  'aria-describedby'?: string
  'aria-invalid'?: boolean
}

const MARGIN = 8
const GAP = 6
const MAX_HEIGHT = 320

type Pos = { left: number; top?: number; bottom?: number; minWidth: number; maxWidth: number; maxHeight: number; above: boolean }

function Chevron() {
  return (
    <svg className="sel-chevron" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M6 9l6 6 6-6" />
    </svg>
  )
}

function Check() {
  return (
    <svg className="sel-check" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M5 12.5l4.5 4.5L19 7.5" />
    </svg>
  )
}

/**
 * A custom select following the WAI-ARIA select-only combobox pattern. The list is a fixed-position
 * popover in a portal (so cards with overflow: hidden do not clip it), below the trigger or above when
 * there is no room. Focus stays on the trigger; the active option is announced via aria-activedescendant.
 */
export function Select({ value, onChange, options, id, disabled, size = 'field', className, ...aria }: Props) {
  const uid = useId()
  const listId = `${uid}-list`
  const optId = (i: number) => `${uid}-opt-${i}`
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const typed = useRef({ text: '', at: 0 })
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(0)
  const [pos, setPos] = useState<Pos | null>(null)

  const selected = Math.max(0, options.findIndex((o) => o.value === value))
  const current = options[selected] as SelectOption | undefined

  const show = useCallback(
    (index = selected) => {
      setActive(index)
      setOpen(true)
    },
    [selected],
  )
  const close = useCallback((refocus = false) => {
    setOpen(false)
    setPos(null)
    if (refocus) trigger.current?.focus()
  }, [])
  const choose = (i: number, refocus = false) => {
    const o = options[i]
    if (o && o.value !== value) onChange(o.value)
    close(refocus)
  }

  useBackClose(open, () => close())

  const place = useCallback(() => {
    const t = trigger.current
    const p = panel.current
    if (!t || !p) return
    const r = t.getBoundingClientRect()
    const vw = document.documentElement.clientWidth
    const vh = window.innerHeight
    // Natural height: content plus the border (scrollHeight leaves it out).
    const natural = Math.min(MAX_HEIGHT, p.scrollHeight + (p.offsetHeight - p.clientHeight))
    const below = vh - r.bottom - GAP - MARGIN
    const above = r.top - GAP - MARGIN
    const up = natural > below && above > below
    const room = Math.max(96, Math.min(MAX_HEIGHT, up ? above : below))
    const maxWidth = vw - 2 * MARGIN
    const width = Math.min(Math.max(p.offsetWidth, r.width), maxWidth)
    const left = Math.min(Math.max(r.left, MARGIN), Math.max(MARGIN, vw - MARGIN - width))
    setPos({ left, minWidth: Math.min(r.width, maxWidth), maxWidth, maxHeight: room, above: up, ...(up ? { bottom: vh - r.top + GAP } : { top: r.bottom + GAP }) })
  }, [])

  useLayoutEffect(() => {
    if (open) place()
  }, [open, options, place])

  useEffect(() => {
    if (!open) return
    const onScroll = (e: Event) => {
      if (panel.current && e.target instanceof Node && panel.current.contains(e.target)) return
      place()
    }
    const onDown = (e: PointerEvent) => {
      const n = e.target as Node
      if (!panel.current?.contains(n) && !trigger.current?.contains(n)) close()
    }
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', place)
    document.addEventListener('pointerdown', onDown)
    return () => {
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', place)
      document.removeEventListener('pointerdown', onDown)
    }
  }, [open, place, close])

  // Keep the active option in view.
  useEffect(() => {
    if (open && pos) document.getElementById(optId(active))?.scrollIntoView({ block: 'nearest' })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, pos, active])

  const find = (text: string, from: number) => {
    const q = text.toLowerCase()
    for (let k = 0; k < options.length; k++) {
      const i = (from + k) % options.length
      if (options[i].label.toLowerCase().startsWith(q)) return i
    }
    return -1
  }

  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    if (disabled || e.ctrlKey || e.metaKey) return
    const k = e.key
    const last = options.length - 1
    const swallow = () => {
      e.preventDefault()
      e.stopPropagation()
    }
    if (!open) {
      if (k === 'Enter' || k === ' ' || k === 'ArrowDown' || k === 'ArrowUp' || k === 'Home' || k === 'End') {
        swallow()
        show(k === 'Home' ? 0 : k === 'End' ? last : selected)
        return
      }
    } else {
      switch (k) {
        case 'ArrowDown':
          swallow()
          setActive((a) => Math.min(last, a + 1))
          return
        case 'ArrowUp':
          swallow()
          if (e.altKey) choose(active, true)
          else setActive((a) => Math.max(0, a - 1))
          return
        case 'Home':
          swallow()
          setActive(0)
          return
        case 'End':
          swallow()
          setActive(last)
          return
        case 'PageDown':
          swallow()
          setActive((a) => Math.min(last, a + 8))
          return
        case 'PageUp':
          swallow()
          setActive((a) => Math.max(0, a - 8))
          return
        case 'Enter':
        case ' ':
          if (k === ' ' && typed.current.text && Date.now() - typed.current.at < 500) break
          swallow()
          choose(active, true)
          return
        case 'Escape':
          swallow()
          close(true)
          return
        case 'Tab':
          // Select what is active and let the focus move on.
          choose(active)
          return
      }
    }
    // Type-ahead: a letter jumps to the next option starting with it; a quick run extends the prefix.
    if (k.length === 1 && !e.altKey && options.length > 0) {
      const now = Date.now()
      const t = typed.current
      t.text = now - t.at < 500 ? t.text + k : k
      t.at = now
      const cur = open ? active : selected
      const same = t.text.length > 1 && [...t.text].every((c) => c === t.text[0])
      const hit = find(same ? t.text[0] : t.text, same || t.text.length === 1 ? cur + 1 : cur)
      if (hit >= 0) {
        swallow()
        if (open) setActive(hit)
        else show(hit)
      }
    }
  }

  const compact = size === 'compact'
  return (
    <>
      <button
        ref={trigger}
        type="button"
        id={id}
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        aria-activedescendant={open && pos ? optId(active) : undefined}
        aria-label={aria['aria-label']}
        aria-labelledby={aria['aria-labelledby']}
        aria-describedby={aria['aria-describedby']}
        aria-invalid={aria['aria-invalid'] || undefined}
        disabled={disabled}
        className={`sel sel-${size}${open ? ' open' : ''}${className ? ` ${className}` : ''}`}
        onClick={() => (open ? close() : show())}
        onKeyDown={onKeyDown}
        onBlur={() => open && close()}
      >
        {current?.icon}
        <span className="sel-value" lang={current?.lang}>
          {current?.label}
        </span>
        {!compact && current?.hint && <span className="sel-hint">{current.hint}</span>}
        <Chevron />
      </button>
      {open &&
        createPortal(
          <div
            ref={panel}
            id={listId}
            role="listbox"
            aria-label={aria['aria-label']}
            aria-labelledby={aria['aria-labelledby']}
            className={`sel-panel${pos?.above ? ' above' : ''}`}
            style={pos ? { left: pos.left, top: pos.top, bottom: pos.bottom, minWidth: pos.minWidth, maxWidth: pos.maxWidth, maxHeight: pos.maxHeight } : { left: 0, top: 0, visibility: 'hidden' }}
            // Keep the focus on the trigger when the panel (or its scrollbar) is pressed.
            onMouseDown={(e) => e.preventDefault()}
          >
            {options.map((o, i) => (
              <div
                key={o.value}
                id={optId(i)}
                role="option"
                aria-selected={i === selected}
                lang={o.lang}
                className={`sel-opt${i === active ? ' active' : ''}${i === selected ? ' on' : ''}`}
                onClick={() => choose(i, true)}
              >
                {o.icon}
                <span className="sel-label">{o.label}</span>
                {o.hint && <span className="sel-hint">{o.hint}</span>}
                <Check />
              </div>
            ))}
          </div>,
          document.body,
        )}
    </>
  )
}
