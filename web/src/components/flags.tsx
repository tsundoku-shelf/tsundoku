import type { ReactNode } from 'react'

/**
 * Small hand-drawn flags (3:2), bundled so nothing is fetched and nothing depends on emoji fonts
 * (Windows has none). Only the countries of the metadata stores are here. Styled by `.flag` (select.css).
 */
const FLAGS: Record<string, ReactNode> = {
  de: (
    <>
      <rect width="30" height="7" fill="#000" />
      <rect y="6.67" width="30" height="6.67" fill="#d00" />
      <rect y="13.33" width="30" height="6.67" fill="#ffce00" />
    </>
  ),
  fr: (
    <>
      <rect width="10" height="20" fill="#0055a4" />
      <rect x="10" width="10" height="20" fill="#fff" />
      <rect x="20" width="10" height="20" fill="#ef4135" />
    </>
  ),
  it: (
    <>
      <rect width="10" height="20" fill="#009246" />
      <rect x="10" width="10" height="20" fill="#fff" />
      <rect x="20" width="10" height="20" fill="#ce2b37" />
    </>
  ),
  es: (
    <>
      <rect width="30" height="20" fill="#aa151b" />
      <rect y="5" width="30" height="10" fill="#f1bf00" />
    </>
  ),
  nl: (
    <>
      <rect width="30" height="7" fill="#ae1c28" />
      <rect y="6.67" width="30" height="6.67" fill="#fff" />
      <rect y="13.33" width="30" height="6.67" fill="#21468b" />
    </>
  ),
  jp: (
    <>
      <rect width="30" height="20" fill="#fff" />
      <circle cx="15" cy="10" r="6" fill="#bc002d" />
    </>
  ),
  ca: (
    <>
      <rect width="30" height="20" fill="#fff" />
      <rect width="7.5" height="20" fill="#d52b1e" />
      <rect x="22.5" width="7.5" height="20" fill="#d52b1e" />
      <polygon points="15,3 16.4,6.2 18.6,5.4 18,9.2 20,8.2 19.4,10.4 21.4,11 18.6,13 19.2,14.6 15.8,14 15.8,17 14.2,17 14.2,14 10.8,14.6 11.4,13 8.6,11 10.6,10.4 10,8.2 12,9.2 11.4,5.4 13.6,6.2" fill="#d52b1e" />
    </>
  ),
  us: (
    <>
      <rect width="30" height="20" fill="#fff" />
      {[0, 2, 4, 6, 8, 10, 12].map((i) => (
        <rect key={i} y={(i * 20) / 13} width="30" height={20 / 13} fill="#b22234" />
      ))}
      <rect width="13" height="10.770" fill="#3c3b6e" />
      {[0, 1, 2].map((r) =>
        [0, 1, 2, 3].map((c) => <circle key={`${r}${c}`} cx={2 + c * 3 + (r % 2) * 1.5} cy={2 + r * 3} r=".7" fill="#fff" />),
      )}
    </>
  ),
  gb: (
    <>
      <rect width="30" height="20" fill="#012169" />
      <path d="M0 0l30 20M30 0L0 20" stroke="#fff" strokeWidth="4" />
      <path d="M0 0l30 20M30 0L0 20" stroke="#c8102e" strokeWidth="1.6" />
      <path d="M15 0v20M0 10h30" stroke="#fff" strokeWidth="6.5" />
      <path d="M15 0v20M0 10h30" stroke="#c8102e" strokeWidth="3.6" />
    </>
  ),
  au: (
    <>
      <rect width="30" height="20" fill="#012169" />
      <path d="M0 0l15 10M15 0L0 10" stroke="#fff" strokeWidth="2" />
      <path d="M7.5 0v10M0 5h15" stroke="#fff" strokeWidth="3.2" />
      <path d="M7.5 0v10M0 5h15" stroke="#c8102e" strokeWidth="1.8" />
      <g fill="#fff">
        <circle cx="7.5" cy="15" r="1.8" />
        <circle cx="22" cy="4" r="1" />
        <circle cx="26" cy="9" r="1" />
        <circle cx="22" cy="16" r="1" />
        <circle cx="18" cy="9.5" r="1" />
        <circle cx="23.5" cy="9.5" r=".6" />
      </g>
    </>
  ),
}

/** The flag of an ISO 3166 country code (any case); null when it is not bundled. */
export function Flag({ country }: { country: string }) {
  const art = FLAGS[country.toLowerCase()]
  if (!art) return null
  return (
    <span className="flag" aria-hidden="true">
      <svg viewBox="0 0 30 20" preserveAspectRatio="xMidYMid slice">
        {art}
      </svg>
    </span>
  )
}

/** A globe, for "automatic" language choices. */
export function GlobeIcon() {
  return (
    <svg className="sel-globe" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <circle cx="12" cy="12" r="9" />
      <path d="M3 12h18M12 3c2.5 2.6 3.8 5.6 3.8 9s-1.3 6.4-3.8 9c-2.5-2.6-3.8-5.6-3.8-9S9.5 5.6 12 3z" />
    </svg>
  )
}
