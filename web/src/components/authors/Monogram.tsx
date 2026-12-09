import { initials } from './authors'

/** A plate with the initials of an author, standing in for a portrait (there are no author pictures). Looks come from the
 * theme tokens --mono-* (authors.css): a soft rounded plate in Paper, a square inked one with halftone dots in Ink. */
export function Monogram({ name, className = '' }: { name: string; className?: string }) {
  const ini = initials(name)
  return (
    <span className={`mono ${className}`} aria-hidden="true">
      <span className="mono-ini" data-len={Array.from(ini).length}>
        {ini}
      </span>
    </span>
  )
}
