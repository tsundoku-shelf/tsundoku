import { useState, type CSSProperties } from 'react'
import { coverSrc } from '../../metadata'

/** A book cover standing frontal. Falls back to a themed block with the title when there is no image. */
export function Cover({ src, title, badge, className = '', style, placeholder = false }: { src?: string; title: string; badge?: string; className?: string; style?: CSSProperties; placeholder?: boolean }) {
  // Remember which URL failed, so a changed src (or a busted cover version) gets a fresh try.
  const [failed, setFailed] = useState<string | null>(null)
  const url = src ? coverSrc(src) : ''
  const broken = !src || failed === url
  return (
    <span className={`cover ${className}`} style={style}>
      {broken ? (
        <span className="cover-fallback">{title}</span>
      ) : (
        <>
          {placeholder && <span className="cover-fallback" aria-hidden="true">{title}</span>}
          <img src={url} alt={title} loading="lazy" decoding="async" onError={() => setFailed(url)} />
        </>
      )}
      <span className="cover-fold" aria-hidden="true" />
      {badge && <span className="cover-badge">{badge}</span>}
    </span>
  )
}
