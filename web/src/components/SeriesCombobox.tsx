import { useQuery } from '@tanstack/react-query'
import { useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { errorText } from '../pages/errors'
import { useBackClose } from './useBackClose'

export type PickerSeries = { id: number; title: string; book_count: number; author: string | null; next_number: number }
export type SeriesChoice = { kind: 'existing'; series: PickerSeries } | { kind: 'new'; title: string }

type Row = { key: string; choice: SeriesChoice }

function useDebounced<T>(value: T, ms: number) {
  const [v, setV] = useState(value)
  useEffect(() => {
    const id = setTimeout(() => setV(value), ms)
    return () => clearTimeout(id)
  }, [value, ms])
  return v
}

const MARGIN = 8
const GAP = 6
const MAX_HEIGHT = 300

type Pos = { left: number; width: number; top?: number; bottom?: number; maxHeight: number }

/**
 * One field to choose a series of the library or to create a new one: a combobox with type-to-search
 * (WAI-ARIA editable combobox with list popup). Closed, it shows the chosen series on one line. The list
 * is a fixed popover in a portal below the field (above when there is no room); focus stays in the input.
 * When the typed text matches no series exactly, the last option creates a new series with that name.
 */
export function SeriesCombobox({
  id,
  libraryId,
  value,
  currentId,
  onChange,
}: {
  id: string
  libraryId: number
  value: SeriesChoice | null
  /** Series the book is in right now; marked in the list. */
  currentId: number | null
  onChange: (choice: SeriesChoice) => void
}) {
  const { t } = useTranslation()
  const uid = useId()
  const listId = `${uid}-list`
  const optId = (i: number) => `${uid}-opt-${i}`
  const wrap = useRef<HTMLDivElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  const [typing, setTyping] = useState(false)
  const [text, setText] = useState('')
  const [active, setActive] = useState(0)
  const [pos, setPos] = useState<Pos | null>(null)

  const search = useDebounced(typing ? text.trim() : '', 200)
  const list = useQuery({
    queryKey: ['series', 'picker', libraryId, search],
    queryFn: () => api<{ items: PickerSeries[] }>('GET', `/libraries/${libraryId}/series-picker?limit=30&q=${encodeURIComponent(search)}`),
    placeholderData: (prev) => prev,
  })
  const items = list.data?.items ?? []

  const typed = text.trim()
  const exact = items.some((s) => s.title.toLowerCase() === typed.toLowerCase())
  const rows: Row[] = items.map((s) => ({ key: `s${s.id}`, choice: { kind: 'existing', series: s } }))
  if (typing && typed !== '' && !exact) rows.push({ key: 'new', choice: { kind: 'new', title: typed } })

  const chosenTitle = value === null ? '' : value.kind === 'existing' ? value.series.title : value.title
  const shown = typing ? text : chosenTitle
  // The series the book is in comes with an unknown size until the list has it.
  const count = value?.kind === 'existing' ? (items.find((s) => s.id === value.series.id)?.book_count ?? value.series.book_count) : 0
  const selectedKey = value === null ? null : value.kind === 'existing' ? `s${value.series.id}` : null

  const close = (revert = true) => {
    setOpen(false)
    setPos(null)
    if (revert) setTyping(false)
  }
  const choose = (i: number) => {
    const r = rows[i]
    if (r) onChange(r.choice)
    close()
    setTyping(false)
  }
  const show = () => {
    if (open) return
    setActive(Math.max(0, rows.findIndex((r) => r.key === selectedKey)))
    setOpen(true)
  }

  useBackClose(open, () => close())

  const place = () => {
    const w = wrap.current
    const p = panel.current
    if (!w || !p) return
    const r = w.getBoundingClientRect()
    const vh = window.innerHeight
    const natural = Math.min(MAX_HEIGHT, p.scrollHeight + (p.offsetHeight - p.clientHeight))
    const below = vh - r.bottom - GAP - MARGIN
    const above = r.top - GAP - MARGIN
    const up = natural > below && above > below
    const room = Math.max(96, Math.min(MAX_HEIGHT, up ? above : below))
    setPos({ left: r.left, width: r.width, maxHeight: room, ...(up ? { bottom: vh - r.top + GAP } : { top: r.bottom + GAP }) })
  }
  useLayoutEffect(() => {
    if (open) place()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, rows.length])

  useEffect(() => {
    if (!open) return
    const onScroll = (e: Event) => {
      if (panel.current && e.target instanceof Node && panel.current.contains(e.target)) return
      place()
    }
    const onDown = (e: PointerEvent) => {
      const n = e.target as Node
      if (!panel.current?.contains(n) && !wrap.current?.contains(n)) close()
    }
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', place)
    document.addEventListener('pointerdown', onDown)
    return () => {
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', place)
      document.removeEventListener('pointerdown', onDown)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  useEffect(() => {
    if (open && pos) document.getElementById(optId(active))?.scrollIntoView({ block: 'nearest' })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, pos, active])

  // Keep the active row inside the list when it shrinks while typing.
  const last = rows.length - 1
  const activeRow = Math.min(active, Math.max(0, last))

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.ctrlKey || e.metaKey || e.nativeEvent.isComposing) return
    const swallow = () => {
      e.preventDefault()
      e.stopPropagation()
    }
    switch (e.key) {
      case 'ArrowDown':
        swallow()
        if (!open) show()
        else setActive(Math.min(last, activeRow + 1))
        return
      case 'ArrowUp':
        swallow()
        if (!open) show()
        else setActive(Math.max(0, activeRow - 1))
        return
      case 'PageDown':
        if (open) {
          swallow()
          setActive(Math.min(last, activeRow + 6))
        }
        return
      case 'PageUp':
        if (open) {
          swallow()
          setActive(Math.max(0, activeRow - 6))
        }
        return
      case 'Enter':
        // Never submits the form while the list is open.
        if (open) {
          swallow()
          choose(activeRow)
        }
        return
      case 'Escape':
        if (open) {
          swallow()
          close()
        }
        return
      case 'Tab':
        if (open) close()
        return
    }
  }

  const activeId = open && pos && rows.length > 0 ? optId(activeRow) : undefined
  const unit = value?.kind === 'new' ? t('bookManage.newSeries') : count > 0 ? t('bookManage.volumes', { count }) : ''
  return (
    <>
      <div ref={wrap} className={`bm-combo${open ? ' open' : ''}`} onClick={() => input.current?.focus()}>
        <input
          ref={input}
          id={id}
          className="bm-combo-input"
          type="text"
          role="combobox"
          aria-autocomplete="list"
          aria-haspopup="listbox"
          aria-expanded={open}
          aria-controls={open ? listId : undefined}
          aria-activedescendant={activeId}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          maxLength={200}
          value={shown}
          placeholder={t('bookManage.searchPlaceholder')}
          onFocus={(e) => {
            e.currentTarget.select()
            show()
          }}
          onClick={() => show()}
          onChange={(e) => {
            setText(e.target.value)
            setTyping(true)
            setActive(0)
            setOpen(true)
          }}
          onKeyDown={onKeyDown}
          onBlur={() => close()}
        />
        {!typing && unit && <span className="bm-combo-hint">{unit}</span>}
        <svg className="bm-combo-chev" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" onMouseDown={(e) => { e.preventDefault(); if (open) close(); else { input.current?.focus(); show() } }}>
          <path d="M6 9l6 6 6-6" />
        </svg>
      </div>
      {open &&
        createPortal(
          <div
            ref={panel}
            id={listId}
            role="listbox"
            aria-label={t('bookManage.listLabel')}
            className="sel-panel bm-panel"
            style={pos ? { left: pos.left, top: pos.top, bottom: pos.bottom, width: pos.width, maxHeight: pos.maxHeight } : { left: 0, top: 0, visibility: 'hidden' }}
            // Keep the focus in the input when the list (or its scrollbar) is pressed.
            onMouseDown={(e) => e.preventDefault()}
          >
            {rows.map((r, i) =>
              r.choice.kind === 'existing' ? (
                <div key={r.key} id={optId(i)} role="option" aria-selected={r.key === selectedKey} className={`sel-opt bm-opt${i === activeRow ? ' active' : ''}${r.key === selectedKey ? ' on' : ''}`} onClick={() => choose(i)}>
                  <span className="sel-label">{r.choice.series.title}</span>
                  {r.choice.series.id === currentId && <span className="bm-opt-cur">{t('bookManage.current')}</span>}
                  <span className="sel-hint">{t('bookManage.volumes', { count: r.choice.series.book_count })}</span>
                  <svg className="sel-check" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                    <path d="M5 12.5l4.5 4.5L19 7.5" />
                  </svg>
                </div>
              ) : (
                <div key={r.key} id={optId(i)} role="option" aria-selected={false} className={`sel-opt bm-opt bm-opt-new${i === activeRow ? ' active' : ''}`} onClick={() => choose(i)}>
                  <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                    <path d="M12 5v14M5 12h14" />
                  </svg>
                  <span className="sel-label">{t('bookManage.newOption', { title: r.choice.title })}</span>
                </div>
              ),
            )}
            {rows.length === 0 && <div className="bm-empty">{list.isError ? errorText(t, list.error) : t('bookManage.none')}</div>}
          </div>,
          document.body,
        )}
    </>
  )
}
