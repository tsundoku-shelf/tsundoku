import type { ReactNode } from 'react'
import './head.css'

/**
 * The card on top of the series page: cover, text and the picture behind them, with a toolbar attached at the bottom.
 * It shows the series, or (same shape, same place) the selected volume.
 */
export function HeadCard({
  label,
  banner,
  cover,
  kicker,
  title,
  body,
  bar,
  aside,
  panel,
}: {
  label: string
  banner?: ReactNode
  cover: ReactNode
  kicker: ReactNode
  title: ReactNode
  body: ReactNode
  bar: ReactNode
  /** A third column right of the text (wide screens). */
  aside?: ReactNode
  /** Expandable extra part between the top part and the toolbar. */
  panel?: ReactNode
}) {
  return (
    <section className="head-card" aria-label={label}>
      <div className={aside ? 'head-top has-aside' : 'head-top'}>
        {banner}
        {cover}
        <div className="head-text">
          <div className="head-id">
            <div className="hero-kicker">{kicker}</div>
            {title}
          </div>
          <div className="head-body">{body}</div>
        </div>
        {aside}
      </div>
      {panel}
      <div className="head-bar">{bar}</div>
    </section>
  )
}

/** Progress in the toolbar: a line with a text and a value above a bar. */
export function HeadProgress({ text, value, percent, label }: { text: string; value?: string; percent: number; label: string }) {
  return (
    <div className="head-prog">
      <div className="head-prog-line">
        <span>{text}</span>
        {value && <span>{value}</span>}
      </div>
      <span className="bar" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent} aria-label={label}>
        <span style={{ width: `${percent}%` }} />
      </span>
    </div>
  )
}
