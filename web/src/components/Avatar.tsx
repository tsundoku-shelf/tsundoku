import { useState, type CSSProperties } from 'react'
import { avatarSrc, initialOf, MOTIFS, type AvatarFields } from './avatarData'
import './avatar.css'

/** Only relative URLs, http(s) and blob: may be used as an image source (no javascript:, no data: SVG). */
function isSafeImageUrl(u: string): boolean {
  try {
    const { protocol } = new URL(u, window.location.href)
    return protocol === 'http:' || protocol === 'https:' || protocol === 'blob:'
  } catch {
    return false
  }
}

/**
 * A user's picture: initials, a motif or the uploaded image.
 * `value` and `src` show something else than what is saved (the picker's preview).
 */
export function Avatar({
  user,
  size = 44,
  value,
  src,
  className = '',
}: {
  user: AvatarFields
  size?: number
  value?: string
  src?: string
  className?: string
}) {
  const kind = value ?? user.avatar
  const [broken, setBroken] = useState<string | null>(null)
  const url = src ?? (kind === 'upload' ? avatarSrc(user) : null)
  const style: CSSProperties & Record<string, string | number> = { '--av-size': `${size}px` }
  const motif = MOTIFS.findIndex((m) => m.id === kind)

  let inner
  if (url && isSafeImageUrl(url) && broken !== url) {
    inner = <img src={url} alt="" draggable={false} onError={() => setBroken(url)} />
  } else if (motif >= 0) {
    const n = (motif % 8) + 1
    style.background = `var(--spine-${n}-bg)`
    style.color = `var(--spine-${n}-fg)`
    inner = (
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <path d={MOTIFS[motif].d} />
      </svg>
    )
  } else {
    inner = <span className="avatar-initial">{initialOf(user)}</span>
  }
  return (
    <span className={`avatar-pic${url && isSafeImageUrl(url) && broken !== url ? ' is-img' : ''} ${className}`.trim()} style={style} aria-hidden="true">
      {inner}
    </span>
  )
}
