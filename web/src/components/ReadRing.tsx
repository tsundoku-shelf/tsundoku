import './quickRead.css'

/** The glyph of the quick toggle: an empty ring, filled with a check mark when read. Same size in both states. */
export function ReadRing({ read }: { read: boolean }) {
  return (
    <svg className={read ? 'read-ring on' : 'read-ring'} viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
      <circle cx="6" cy="6" r="5.25" />
      <path d="M3.2 6.2l2 2 3.6-4" pathLength="1" />
    </svg>
  )
}
