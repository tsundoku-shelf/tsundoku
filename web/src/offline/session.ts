// Who the downloads on this device belong to. After signing out, or when another user signs in on
// the same device, the downloads and the unsent positions are deleted (shared devices).
import type { User } from '../api/account'
import { wipeOffline } from './store'

const KEY = 'tsundoku.lastUser'

export function lastUser(): User | null {
  try {
    const raw = localStorage.getItem(KEY)
    return raw ? (JSON.parse(raw) as User) : null
  } catch {
    return null
  }
}

/** Called with the signed-in user; wipes the offline data of a different previous user. */
export async function rememberUser(user: User) {
  const prev = lastUser()
  if (prev && prev.id !== user.id) await wipeOffline()
  try {
    localStorage.setItem(KEY, JSON.stringify(user))
  } catch {
    // storage full or blocked: the offline start just will not know the user
  }
}

/** Sign-out: forget the user and delete everything stored for offline reading. */
export async function forgetUser() {
  try {
    localStorage.removeItem(KEY)
  } catch {
    // ignore
  }
  await wipeOffline()
}
