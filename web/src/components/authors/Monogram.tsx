import { useState, type CSSProperties } from 'react'
import { clothOf, displayName, initials, surnameOf } from './authors'

/** The cover of an author: a designed book cover (look from the theme tokens --mono-*, see authors.css) with a round medallion
 * holding the portrait, or the initials where there is none, and the name set below it. The cover keeps its size while the
 * picture loads; the initials stay until it has faded in, and stay if it fails. `years` (optional) is set small under the name. */
export function Monogram({ name, sortName, portrait, years, className = '' }: { name: string; sortName?: string; portrait?: string | null; years?: string; className?: string }) {
  name = displayName(name)
  const ini = initials(name)
  const short = surnameOf(name, sortName)
  const len = name.length
  return (
    <span className={`mono ${className}`} style={clothOf(name) as CSSProperties} aria-hidden="true">
      <span className="mono-frame" />
      <span className="mono-medal">
        <span className="mono-pic">
          <span className="mono-ini" data-len={Array.from(ini).length}>
            {ini}
          </span>
          {portrait && <Photo key={portrait} src={portrait} />}
        </span>
      </span>
      <span className="mono-name" data-len={len <= 11 ? 's' : len <= 17 ? 'm' : len <= 26 ? 'l' : 'xl'} data-short={short.length <= 8 ? 's' : short.length <= 11 ? 'm' : short.length <= 15 ? 'l' : 'xl'}>
        <span className="mono-full">{name}</span>
        <span className="mono-short">{short}</span>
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
