// Small fetch wrapper for the Tsundoku API. The session lives in an HttpOnly cookie, so there is
// no token to handle here; the browser sends the cookie and Sec-Fetch-Site on its own.

export type Paged<T> = { total: number; items: T[] }

export class ApiError extends Error {
  status: number
  code?: string
  retryAfter?: number
  /** The input the server found wrong (metadata edits), e.g. "year". */
  field?: string
  /** The JSON body of the error, for answers that carry more than a message (author_id of a name conflict). */
  data?: Record<string, unknown>
  constructor(status: number, message: string, code?: string, retryAfter?: number, field?: string, data?: Record<string, unknown>) {
    super(message)
    this.data = data
    this.status = status
    this.code = code
    this.retryAfter = retryAfter
    this.field = field
  }
}

/** Called when the server says the session is gone, so the app can show the login page. */
let onUnauthorized: () => void = () => {}
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn
}

export async function api<T = void>(method: string, path: string, body?: unknown, options?: { signal?: AbortSignal }): Promise<T> {
  return request<T>(method, path, body === undefined ? undefined : { 'Content-Type': 'application/json' }, body === undefined ? undefined : JSON.stringify(body), options?.signal)
}

/** Sends a file as the raw request body (cover upload); the server reads the image type from the bytes. */
export async function apiUpload<T = void>(method: string, path: string, file: File): Promise<T> {
  return request<T>(method, path, { 'Content-Type': file.type || 'application/octet-stream' }, file)
}

/** Sends a multipart form (avatar upload); the browser sets the boundary. */
export async function apiForm<T = void>(method: string, path: string, form: FormData): Promise<T> {
  return request<T>(method, path, undefined, form)
}

/** Sends JSON and takes a file as the answer (the audio of reading aloud). */
export async function apiBlob(path: string, body: unknown, signal?: AbortSignal): Promise<Blob> {
  const res = await fetch(`/api/v1${path}`, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal })
  if (!res.ok) {
    if (res.status === 401) onUnauthorized()
    throw new ApiError(res.status, `HTTP ${res.status}`, undefined, Number(res.headers.get('Retry-After')) || undefined)
  }
  return res.blob()
}

async function request<T>(method: string, path: string, headers: Record<string, string> | undefined, body: BodyInit | undefined, signal?: AbortSignal): Promise<T> {
  const res = await fetch(`/api/v1${path}`, { method, credentials: 'same-origin', headers, body, signal })
  if (!res.ok) {
    let message = `HTTP ${res.status}`
    let code: string | undefined
    let field: string | undefined
    let data: Record<string, unknown> | undefined
    try {
      const body = await res.json()
      message = body.error ?? message
      code = body.code
      field = body.field
      data = body
    } catch {
      // not JSON
    }
    if (res.status === 401 && !path.startsWith('/auth/')) onUnauthorized()
    const retry = Number(res.headers.get('Retry-After')) || undefined
    throw new ApiError(res.status, message, code, retry, field, data)
  }
  if (res.status === 204) return undefined as T
  return res.json()
}
