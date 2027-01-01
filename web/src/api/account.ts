export type Role = 'admin' | 'librarian' | 'reader'

export type User = {
  id: number
  username: string
  display_name: string | null
  role: Role
  disabled: boolean
  auto_approve_requests: boolean
  max_age_rating: number | null
  allow_unrated: boolean
  library_ids: number[]
  created_at: string
  last_login_at: string | null
  mfa_enabled: boolean
  has_password: boolean
  sso: boolean
  theme: string
  color_mode: 'system' | 'light' | 'dark'
  /** IDs of the home page sections this user has hidden. */
  home_hidden: string[]
  /** All volumes of a book series are equally tall on the shelves. */
  even_spines: boolean
  /** '' = initials, 'm1'..'m11' = a built-in motif, 'upload' = an uploaded picture. */
  avatar: string
  /** Changes with every avatar update; added to the image URL as a cache buster. */
  avatar_version: number
}

export type Identity = { id: number; issuer: string; email: string | null; created_at: string; last_login_at: string | null }

export type MFAStatus = { totp: boolean; passkeys: number; recovery_codes_left: number }

export type Passkey = { id: number; name: string; created_at: string; last_used_at: string | null; synced: boolean }

/** Answer to POST /auth/login: either signed in, or a second factor is needed. */
export type LoginResult =
  | { user: User; mfa_required?: undefined }
  | { mfa_required: true; methods: { totp: boolean; passkey: boolean; recovery: boolean } }

export type AuthStatus = {
  setup_required: boolean
  user: User | null
  password_min_length: number
  password_login: boolean
  sso: { name: string } | null
}

export type Session = {
  id: number
  created_at: string
  last_seen_at: string
  expires_at: string
  persistent: boolean
  user_agent: string
  ip: string
  current: boolean
}

export type AppPassword = {
  id: number
  kind: 'opds' | 'kobo'
  name: string
  /** Last 4 characters of the secret. */
  hint: string
  created_at: string
  last_used_at: string | null
  last_ip: string
  libraries: number[]
}
