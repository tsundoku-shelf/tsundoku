// Small fetch wrapper for the Tsundoku API. The session lives in an HttpOnly cookie, so there is
// no token to handle here; the browser sends the cookie and Sec-Fetch-Site on its own.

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
}

export type AuthStatus = {
  setup_required: boolean
  user: User | null
  password_min_length: number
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

export type Library = {
  id: number
  name: string
  kind: 'book' | 'manga' | 'comic'
  series_count: number
  book_count: number
}

export class ApiError extends Error {
  status: number
  retryAfter?: number
  constructor(status: number, message: string, retryAfter?: number) {
    super(message)
    this.status = status
    this.retryAfter = retryAfter
  }
}

/** Called when the server says the session is gone, so the app can show the login page. */
let onUnauthorized: () => void = () => {}
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn
}

export async function api<T = void>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api/v1${path}`, {
    method,
    credentials: 'same-origin',
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (!res.ok) {
    let message = `HTTP ${res.status}`
    try {
      message = (await res.json()).error ?? message
    } catch {
      // not JSON
    }
    if (res.status === 401 && !path.startsWith('/auth/')) onUnauthorized()
    const retry = Number(res.headers.get('Retry-After')) || undefined
    throw new ApiError(res.status, message, retry)
  }
  if (res.status === 204) return undefined as T
  return res.json()
}
