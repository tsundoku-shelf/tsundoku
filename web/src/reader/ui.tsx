import type { CSSProperties, ReactNode } from 'react'
import { segStyle } from '../components/seg'

/** A labelled section of a settings panel; `value` shows the current choice on the right. */
export function Section({ label, value, children }: { label: string; value?: string; children: ReactNode }) {
  return (
    <div className="rd-sec" role="group" aria-label={label}>
      <div className="rd-sec-head">
        <span className="rd-label">{label}</span>
        {value && <span className="rd-val">{value}</span>}
      </div>
      {children}
    </div>
  )
}

/** Labelled group of segmented buttons (one choice). */
export function Seg<T extends string>({ label, value, options, onChange, hint }: { label: string; value: T; options: { value: T; label: string; disabled?: boolean }[]; onChange: (v: T) => void; hint?: string }) {
  return (
    <Section label={label}>
      <div className="seg fill scope-seg" style={segStyle(options.length, options.findIndex((o) => o.value === value))}>
        {options.map((o) => (
          <button key={o.value} type="button" aria-pressed={o.value === value} disabled={o.disabled && o.value !== value} onClick={() => onChange(o.value)}>
            {o.label}
          </button>
        ))}
      </div>
      {hint && <span className="rd-hint">{hint}</span>}
    </Section>
  )
}

export function Switch({ label, checked, onChange, hint, disabled }: { label: string; checked: boolean; onChange: (v: boolean) => void; hint?: string; disabled?: boolean }) {
  return (
    <button type="button" role="switch" aria-checked={checked} aria-disabled={disabled || undefined} disabled={disabled} className="rd-switch" onClick={() => onChange(!checked)}>
      <span className="rd-switch-text">
        <span>{label}</span>
        {hint && <span className="rd-hint">{hint}</span>}
      </span>
      <span className={checked ? 'switch on' : 'switch'} aria-hidden="true" />
    </button>
  )
}

/** Icon tiles (one choice): a drawing above the label. */
export function Tiles<T extends string>({ label, value, options, onChange, hint }: { label: string; value: T; options: { value: T; label: string; icon: string }[]; onChange: (v: T) => void; hint?: string }) {
  return (
    <Section label={label}>
      <div className="tiles rd-tiles" style={{ gridTemplateColumns: `repeat(${options.length > 3 ? 2 : options.length}, minmax(0, 1fr))` }}>
        {options.map((o) => (
          <button key={o.value} type="button" className="tile" aria-pressed={o.value === value} onClick={() => onChange(o.value)}>
            <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d={o.icon} />
            </svg>
            {o.label}
          </button>
        ))}
      </div>
      {hint && <span className="rd-hint">{hint}</span>}
    </Section>
  )
}

/** Colour swatches (one choice), e.g. the background. The selected one shows a check mark. */
export function Swatches<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: { value: T; label: string; bg: string; fg: string }[]; onChange: (v: T) => void }): ReactNode {
  return (
    <Section label={label}>
      <div className="rd-bgs">
        {options.map((o) => (
          <button key={o.value} type="button" aria-pressed={o.value === value} style={{ background: o.bg, color: o.fg } as CSSProperties} onClick={() => onChange(o.value)}>
            {o.label}
          </button>
        ))}
      </div>
    </Section>
  )
}

/** Slider with a labelled value; `steps` are the discrete positions. */
export function Slider({ label, value, min, max, onChange, format, ends }: { label: string; value: number; min: number; max: number; onChange: (v: number) => void; format: (v: number) => string; ends?: [ReactNode, ReactNode] }) {
  return (
    <Section label={label} value={format(value)}>
      <div className="rd-slider">
        {ends?.[0]}
        <input
          type="range"
          className="rd-range"
          min={min}
          max={max}
          step={1}
          value={value}
          aria-label={label}
          aria-valuetext={format(value)}
          style={{ '--fill': `${((value - min) / (max - min)) * 100}%` } as CSSProperties}
          onChange={(e) => onChange(Number(e.target.value))}
        />
        {ends?.[1]}
      </div>
    </Section>
  )
}

/** The "applies to" choice at the top of a settings panel. */
export function ScopeSeg<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: { value: T; label: string }[]; onChange: (v: T) => void }) {
  return (
    <div className="seg fill scope-seg" role="group" aria-label={label} style={segStyle(options.length, options.findIndex((o) => o.value === value))}>
      {options.map((o) => (
        <button key={o.value} type="button" aria-pressed={o.value === value} onClick={() => onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  )
}
