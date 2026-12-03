import { Link } from 'react-router'

/** Square icon button with a chevron, back to the parent view. The label is its accessible name. */
export function BackButton({ to, label }: { to: string; label: string }) {
  return (
    <Link to={to} className="btn icon back" aria-label={label} title={label}>
      <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <path d="M15 18l-6-6 6-6" />
      </svg>
    </Link>
  )
}
