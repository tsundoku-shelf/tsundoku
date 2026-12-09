import { useState } from 'react'
import { initials } from './authors'

/** A plate for an author: their portrait if there is one, else the initials. Looks come from the theme tokens --mono-*
 * (authors.css): a soft rounded plate in Paper, a square inked one with halftone dots in Ink (where a photo turns black and white).
 * The plate keeps its size while the picture loads; the initials stay until it has faded in, and stay if it fails. */
export function Monogram({ name, portrait, className = '' }: { name: string; portrait?: string | null; className?: string }) {
  const ini = initials(name)
  return (
    <span className={`mono ${className}`} aria-hidden="true">
      <span className="mono-ini" data-len={Array.from(ini).length}>
        {ini}
      </span>
      {portrait && <Photo key={portrait} src={portrait} />}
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
