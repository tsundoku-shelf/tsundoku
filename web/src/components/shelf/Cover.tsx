import { useState, type CSSProperties } from 'react'
import { coverSrc } from '../../metadata'

/** A book cover standing frontal. Falls back to a themed block with the title when there is no image. */
export function Cover({ src, title, badge, className = '', style }: { src?: string; title: string; badge?: string; className?: string; style?: CSSProperties }) {
  // Remember which URL failed, so a changed src gets a fresh try.
  const [failed, setFailed] = useState<string | null>(null)
  const broken = !src || failed === src
  return (
    <span className={`cover ${className}`} style={style}>
      {broken ? (
        <span className="cover-fallback">{title}</span>
      ) : (
        <img src={coverSrc(src)} alt={title} loading="lazy" decoding="async" onError={() => setFailed(src)} />
      )}
      <span className="cover-fold" aria-hidden="true" />
      {badge && <span className="cover-badge">{badge}</span>}
    </span>
  )
}
