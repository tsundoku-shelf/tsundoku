import { Link } from 'react-router'

/** Chip-styled link with a chevron, back to the parent view. */
export function BackButton({ to, label }: { to: string; label: string }) {
  return (
    <Link to={to} className="chip back">
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <path d="M15 18l-6-6 6-6" />
      </svg>
      {label}
    </Link>
  )
}
