import { dataAttrs } from '../themes/variants'

const SPINE_HEIGHTS = [46, 38, 50, 42, 36]

/** A miniature of the header and shelf, drawn with the tokens of a theme or colour variant. */
export function ThemePreview({ id, scale = 1 }: { id: string; scale?: number }) {
  const { theme, palette } = dataAttrs(id)
  return (
    <span className="ac-tp" data-theme={theme} data-palette={palette} aria-hidden="true">
      <span className="ac-tp-bar">
        <span className="ac-tp-logo">Tsundoku</span>
        <span className="ac-tp-dot" />
      </span>
      <span className="ac-tp-shelf">
        {SPINE_HEIGHTS.map((h, i) => (
          <i key={i} style={{ background: `var(--spine-${i + 1}-bg)`, height: Math.round(h * scale) }} />
        ))}
      </span>
      <span className="ac-tp-board" />
    </span>
  )
}
