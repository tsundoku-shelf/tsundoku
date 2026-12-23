import type { User } from '../api/account'

/**
 * The built-in avatar collection: eleven small line drawings (own work, same licence as the app).
 * Their colours are not stored here: motif N takes spine colour pair N (modulo 8) from the theme,
 * so Papier shows coloured circles and Tusche black, white and orange squares.
 */
export const MOTIFS = [
  { id: 'm1', d: 'M3 6c3-1 6-1 9 1 3-2 6-2 9-1v12c-3-1-6-1-9 1-3-2-6-2-9-1z M12 7v12' },
  { id: 'm2', d: 'M4 17h16v3H4z M5 13h14v4H5z M6 9h12v4H6z M7 5h10v4H7z' },
  { id: 'm3', d: 'M2.5 14a3.5 3.5 0 1 0 7 0 3.5 3.5 0 1 0-7 0 M14.5 14a3.5 3.5 0 1 0 7 0 3.5 3.5 0 1 0-7 0 M9.5 14c1.5-1.3 3.5-1.3 5 0 M2.5 14 4 8 M21.5 14 20 8' },
  { id: 'm4', d: 'M4 10h12v4a5 5 0 0 1-5 5H9a5 5 0 0 1-5-5z M16 11h2a2.5 2.5 0 0 1 0 5h-2 M8 3c-1 1.5 1 2.5 0 4 M12 3c-1 1.5 1 2.5 0 4' },
  { id: 'm5', d: 'M7 3h10v18l-5-4-5 4z' },
  { id: 'm6', d: 'M20 14.5A8.5 8.5 0 1 1 9.5 4a7 7 0 0 0 10.5 10.5z' },
  { id: 'm7', d: 'M5 20v-8L4 5l4 3.5h8L20 5l-1 7v8z M9.5 14h.01 M14.5 14h.01 M11 17h2' },
  { id: 'm8', d: 'M7 3h10l3 7H4z M12 10v8 M8 21h8 M12 18v3' },
  { id: 'm9', d: 'M20 4C12 4 6 10 5 19 M20 4c-1 6-5 10-11 11 M5 19l-1.5 2' },
  { id: 'm10', d: 'M4 5h16v10H10l-5 4v-4H4z' },
  { id: 'm11', d: 'M13 2 5 14h6l-1 8 8-12h-6z' },
] as const

export type AvatarFields = Pick<User, 'id' | 'username' | 'display_name' | 'avatar' | 'avatar_version'>

/** The server path of an uploaded picture; the version busts the long-lived cache. */
export const avatarSrc = (u: Pick<User, 'id' | 'avatar_version'>) => `/api/v1/users/${u.id}/avatar?v=${u.avatar_version}`

export const initialOf = (u: Pick<User, 'username' | 'display_name'>) => Array.from(u.display_name || u.username)[0]?.toUpperCase() ?? '?'

