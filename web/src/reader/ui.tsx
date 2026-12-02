import type { ReactNode } from 'react'

/** Labelled group of segmented buttons (one choice). */
export function Seg<T extends string>({ label, value, options, onChange, hint }: { label: string; value: T; options: { value: T; label: string }[]; onChange: (v: T) => void; hint?: string }) {
  return (
    <div className="rd-field" role="group" aria-label={label}>
      <span className="rd-label">{label}</span>
      <div className="rd-seg">
        {options.map((o) => (
          <button key={o.value} type="button" aria-pressed={o.value === value} onClick={() => onChange(o.value)}>
            {o.label}
          </button>
        ))}
      </div>
      {hint && <span className="rd-hint">{hint}</span>}
    </div>
  )
}

export function Switch({ label, checked, onChange }: { label: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <button type="button" role="switch" aria-checked={checked} className="rd-switch" onClick={() => onChange(!checked)}>
      <span>{label}</span>
      <span className="rd-switch-track" aria-hidden="true">
        <span className="rd-switch-knob" />
      </span>
    </button>
  )
}

/** Colour swatches (one choice), e.g. the background. */
export function Swatches<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: { value: T; label: string; bg: string; fg: string }[]; onChange: (v: T) => void }): ReactNode {
  return (
    <div className="rd-field" role="group" aria-label={label}>
      <span className="rd-label">{label}</span>
      <div className="rd-swatches">
        {options.map((o) => (
          <button key={o.value} type="button" aria-pressed={o.value === value} style={{ background: o.bg, color: o.fg }} onClick={() => onChange(o.value)}>
            {o.label}
          </button>
        ))}
      </div>
    </div>
  )
}
