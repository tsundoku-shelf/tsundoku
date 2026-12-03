// Own colour picker (instead of the native dialog): a saturation/value square, a hue slider, a hex
// field and the colours picked lately. Pointer and keyboard (arrow keys, Shift for bigger steps).
import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'

type Hsv = { h: number; s: number; v: number }

const clamp = (x: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, x))

function hexToHsv(hex: string): Hsv {
  const n = Number.parseInt(hex.slice(1), 16)
  const r = ((n >> 16) & 255) / 255
  const g = ((n >> 8) & 255) / 255
  const b = (n & 255) / 255
  const max = Math.max(r, g, b)
  const d = max - Math.min(r, g, b)
  let h = 0
  if (d > 0) {
    if (max === r) h = ((g - b) / d + 6) % 6
    else if (max === g) h = (b - r) / d + 2
    else h = (r - g) / d + 4
  }
  return { h: h * 60, s: max === 0 ? 0 : d / max, v: max }
}

function hsvToHex({ h, s, v }: Hsv): string {
  const f = (n: number) => {
    const k = (n + h / 60) % 6
    return v - v * s * Math.max(0, Math.min(k, 4 - k, 1))
  }
  return `#${[f(5), f(3), f(1)].map((c) => Math.round(c * 255).toString(16).padStart(2, '0')).join('')}`
}

const RECENT_KEY = 'tsundoku.reader.recentColors'
const loadRecent = (): string[] => {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(RECENT_KEY) ?? '[]')
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string' && /^#[0-9a-f]{6}$/i.test(x)).slice(0, 6) : []
  } catch {
    return []
  }
}
const remember = (hex: string) => {
  const next = [hex, ...loadRecent().filter((c) => c.toLowerCase() !== hex.toLowerCase())].slice(0, 6)
  try {
    localStorage.setItem(RECENT_KEY, JSON.stringify(next))
  } catch {
    /* storage may be unavailable; the list is a convenience */
  }
  return next
}

/**
 * `value` is #rrggbb. `onChange` fires while dragging; `onDone` (button, Enter in the hex field)
 * closes the picker and stores the colour in the recent list.
 */
export function ColorPicker({ value, onChange, onDone }: { value: string; onChange: (hex: string) => void; onDone: () => void }) {
  const { t } = useTranslation()
  const [hsv, setHsv] = useState<Hsv>(() => hexToHsv(value))
  const [text, setText] = useState(value)
  const [recent, setRecent] = useState<string[]>(loadRecent)
  const last = useRef(value)
  // Follow the outside value (a recent colour, another settings scope) without losing the hue of greys.
  useEffect(() => {
    if (value.toLowerCase() !== last.current.toLowerCase()) {
      last.current = value
      setHsv((h) => {
        const n = hexToHsv(value)
        return n.s === 0 || n.v === 0 ? { ...n, h: h.h } : n
      })
      setText(value)
    }
  }, [value])

  const apply = (n: Hsv) => {
    setHsv(n)
    const hex = hsvToHex(n)
    last.current = hex
    setText(hex)
    onChange(hex)
  }
  const done = () => {
    setRecent(remember(hsvToHex(hsv)))
    onDone()
  }

  const drag = (el: HTMLElement, e: PointerEvent, fn: (x: number, y: number) => void) => {
    el.setPointerCapture(e.pointerId)
    const run = (ev: { clientX: number; clientY: number }) => {
      const r = el.getBoundingClientRect()
      fn(clamp((ev.clientX - r.left) / r.width, 0, 1), clamp((ev.clientY - r.top) / r.height, 0, 1))
    }
    run(e)
    const move = (ev: globalThis.PointerEvent) => run(ev)
    const up = () => {
      el.removeEventListener('pointermove', move)
      el.removeEventListener('pointerup', up)
      el.removeEventListener('pointercancel', up)
    }
    el.addEventListener('pointermove', move)
    el.addEventListener('pointerup', up)
    el.addEventListener('pointercancel', up)
  }

  const svKey = (e: KeyboardEvent) => {
    const step = e.shiftKey ? 0.1 : 0.02
    const d: Record<string, [number, number]> = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, step], ArrowDown: [0, -step] }
    const m = d[e.key]
    if (!m) return
    e.preventDefault()
    apply({ ...hsv, s: clamp(hsv.s + m[0], 0, 1), v: clamp(hsv.v + m[1], 0, 1) })
  }
  const hueKey = (e: KeyboardEvent) => {
    const step = e.shiftKey ? 20 : 4
    const m = e.key === 'ArrowLeft' || e.key === 'ArrowDown' ? -step : e.key === 'ArrowRight' || e.key === 'ArrowUp' ? step : e.key === 'Home' ? -360 : e.key === 'End' ? 360 : 0
    if (!m) return
    e.preventDefault()
    apply({ ...hsv, h: clamp(hsv.h + m, 0, 359.9) })
  }

  const hex = hsvToHex(hsv)
  const hue = hsvToHex({ h: hsv.h, s: 1, v: 1 })
  return (
    <div className="rd-picker">
      <div
        className="rd-sv"
        style={{ backgroundColor: hue }}
        role="slider"
        tabIndex={0}
        aria-label={t('reader.picker.sv')}
        aria-valuetext={hex}
        aria-valuenow={Math.round(hsv.s * 100)}
        aria-valuemin={0}
        aria-valuemax={100}
        onPointerDown={(e) => drag(e.currentTarget, e, (x, y) => apply({ ...hsv, s: x, v: 1 - y }))}
        onKeyDown={svKey}
      >
        <span className="w" />
        <span className="b" />
        <i style={{ left: `${hsv.s * 100}%`, top: `${(1 - hsv.v) * 100}%`, backgroundColor: hex }} />
      </div>
      <div
        className="rd-hue"
        role="slider"
        tabIndex={0}
        aria-label={t('reader.picker.hue')}
        aria-valuemin={0}
        aria-valuemax={360}
        aria-valuenow={Math.round(hsv.h)}
        onPointerDown={(e) => drag(e.currentTarget, e, (x) => apply({ ...hsv, h: x * 359.9 }))}
        onKeyDown={hueKey}
      >
        <i style={{ left: `${(hsv.h / 360) * 100}%`, backgroundColor: hue }} />
      </div>
      <div className="rd-pick-row">
        <span className="rd-pick-prev" style={{ backgroundColor: hex }} />
        <input
          className="rd-hex"
          type="text"
          inputMode="text"
          maxLength={7}
          spellCheck={false}
          aria-label={t('reader.picker.hex')}
          value={text}
          onChange={(e) => {
            const v = e.target.value.startsWith('#') ? e.target.value : `#${e.target.value}`
            setText(v)
            if (/^#[0-9a-f]{6}$/i.test(v)) {
              const n = hexToHsv(v)
              setHsv(n.s === 0 || n.v === 0 ? { ...n, h: hsv.h } : n)
              last.current = v.toLowerCase()
              onChange(v.toLowerCase())
            }
          }}
          onBlur={() => setText(hex)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              done()
            }
          }}
        />
        <button type="button" className="btn primary" onClick={done}>
          {t('reader.picker.done')}
        </button>
      </div>
      {recent.length > 0 && (
        <div className="rd-pick-recent">
          <span className="rd-label">{t('reader.picker.recent')}</span>
          {recent.map((c) => (
            <button key={c} type="button" className="rd-dot" style={{ backgroundColor: c }} aria-label={c} title={c} onClick={() => apply(hexToHsv(c))} />
          ))}
        </div>
      )}
    </div>
  )
}
