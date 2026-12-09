import { Link, useLocation, useNavigate } from 'react-router'

/** Square icon button with a chevron, back to the parent view. The label is its accessible name. With `history` it goes back
 * to where the user came from, if they came from within the app; `to` is where it leads otherwise (and the address of the link). */
export function BackButton({ to, label, history = false }: { to: string; label: string; history?: boolean }) {
  const navigate = useNavigate()
  // "default" is the first entry of the session: there is nothing to go back to inside the app.
  const location = useLocation()
  const canGoBack = history && location.key !== 'default'
  return (
    <Link
      to={to}
      className="btn icon back"
      aria-label={label}
      title={label}
      onClick={(e) => {
        if (canGoBack && !e.metaKey && !e.ctrlKey && !e.shiftKey && e.button === 0) {
          e.preventDefault()
          navigate(-1)
        }
      }}
    >
      <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <path d="M15 18l-6-6 6-6" />
      </svg>
    </Link>
  )
}
