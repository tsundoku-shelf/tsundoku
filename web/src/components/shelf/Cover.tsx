import { useState, type CSSProperties } from 'react'
import { coverSrc } from '../../api/metadata'
import { tiltOf, type ReadState } from './traces'

/** Reading traces of a volume standing frontal: see shelf.css (.tr-*). */
export type Traces = { state: ReadState; /** Right to left (manga): spine, ribbon and dog-ear are on the other side. */ rtl: boolean; /** Seeds the tilt. */ id: number }

/** A book cover standing frontal. Falls back to a themed block with the title when there is no image.
 * With `traces` the volume shows how far it has been read: a ribbon while it is being read, a dog-ear, worn edges and
 * a slight tilt when it is finished, a faint sheen while it is untouched. */
export function Cover({ src, title, badge, className = '', style, placeholder = false, traces }: { src?: string; title: string; badge?: string; className?: string; style?: CSSProperties; placeholder?: boolean; traces?: Traces }) {
  // Remember which URL failed, so a changed src (or a busted cover version) gets a fresh try.
  const [failed, setFailed] = useState<string | null>(null)
  const url = src ? coverSrc(src) : ''
  const broken = !src || failed === url
  const cover = (
    <span className={`cover ${className}`} style={traces ? undefined : style}>
      {broken ? (
        <span className="cover-fallback">{title}</span>
      ) : (
        <>
          {placeholder && <span className="cover-fallback" aria-hidden="true">{title}</span>}
          <img src={url} alt={title} loading="lazy" decoding="async" onError={() => setFailed(url)} />
        </>
      )}
      <span className="cover-fold" aria-hidden="true" />
      {traces && traces.state !== 'started' && <span className={traces.state === 'read' ? 'tr-wear' : 'tr-sheen'} aria-hidden="true" />}
      {badge && <span className="cover-badge">{badge}</span>}
    </span>
  )
  if (!traces) return cover
  const lift: CSSProperties = { ...style, ...(traces.state === 'read' ? ({ '--tilt': `${tiltOf(traces.id).toFixed(2)}deg` } as CSSProperties) : null) }
  return (
    <span className={`cover-lift tr tr-${traces.state}${traces.rtl ? ' tr-rtl' : ''}`} style={lift}>
      {traces.state === 'started' && (
        <>
          <span className="tr-ribbon-top" aria-hidden="true" />
          <span className="tr-ribbon" aria-hidden="true" />
        </>
      )}
      {cover}
      {traces.state === 'read' && <span className="tr-ear" aria-hidden="true" />}
    </span>
  )
}
