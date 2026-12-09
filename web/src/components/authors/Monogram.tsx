import { useState, type CSSProperties } from 'react'
import { hueOf, initials } from './authors'

/** The cover of an author: a designed book cover (look from the theme tokens --mono-*, see authors.css) with a round medallion
 * holding the portrait, or the initials where there is none, and the name set below it. The cover keeps its size while the
 * picture loads; the initials stay until it has faded in, and stay if it fails. `years` (optional) is set small under the name. */
export function Monogram({ name, portrait, years, className = '' }: { name: string; portrait?: string | null; years?: string; className?: string }) {
  const ini = initials(name)
  const words = name.trim().split(/\s+/)
  const len = name.length
  return (
    <span className={`mono ${className}`} style={{ '--mh': hueOf(name) } as CSSProperties} aria-hidden="true">
      <span className="mono-frame" />
      <span className="mono-medal">
        <span className="mono-pic">
          <span className="mono-ini" data-len={Array.from(ini).length}>
            {ini}
          </span>
          {portrait && <Photo key={portrait} src={portrait} />}
        </span>
      </span>
      <span className="mono-name" data-len={len <= 11 ? 's' : len <= 17 ? 'm' : len <= 26 ? 'l' : 'xl'}>
        <span className="mono-full">{name}</span>
        <span className="mono-short">{words[words.length - 1]}</span>
      </span>
      {years && <span className="mono-years">{years}</span>}
    </span>
  )
}

function Photo({ src }: { src: string }) {
  const [state, setState] = useState<'loading' | 'ready' | 'failed'>('loading')
  if (state === 'failed') return null
  return (
    <img
      className="mono-img"
      data-ready={state === 'ready'}
      src={src}
      alt=""
      loading="lazy"
      decoding="async"
      draggable={false}
      ref={(el) => {
        if (el?.complete && el.naturalWidth > 0) setState((s) => (s === 'loading' ? 'ready' : s))
      }}
      onLoad={() => setState('ready')}
      onError={() => setState('failed')}
    />
  )
}
