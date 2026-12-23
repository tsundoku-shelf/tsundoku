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
  mfa_enabled: boolean
  has_password: boolean
  sso: boolean
  theme: string
  color_mode: 'system' | 'light' | 'dark'
  /** IDs of the home page sections this user has hidden. */
  home_hidden: string[]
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

export type Library = {
  id: number
  name: string
  kind: 'book' | 'manga' | 'comic'
  /** "managed" libraries get metadata written into their files; "readonly" ones are never changed. */
  mode: 'managed' | 'readonly'
  /** Per-library switch for writing metadata into files (only meaningful in managed libraries). */
  writeback: boolean
  series_count: number
  /** Some series or volume has an author: the authors view has something to show. */
  has_authors?: boolean
  book_count: number
  /** Admins only: the first folder; `paths` lists all of them. */
  root_path?: string
  paths?: string[]
  /** Format files of managed libraries are converted to; null keeps the originals. */
  target_format?: string | null
  /** Convert PDFs into the target format too (managed libraries). */
  convert_pdf?: boolean
  /** Days the original of a converted file is kept: 0 deletes it at once, -1 keeps it for ever. */
  originals_keep_days?: number
  /** Naming templates in canonical form (English tokens); null means standard. */
  naming_template?: string | null
  naming_template_noseries?: string | null
  /** How the author is written in names of a book library: "natural" (First Last, default) or "sorted" (Last, First). */
  naming_author?: AuthorOrder
  /** Present only while an organise of the library runs. */
  organise?: OrganiseStatus
  /** Open conversion jobs of a managed library. */
  conversions?: { failed: number; queued: number; running: number }
  /** Librarians and admins: books with a duplicate cover, and the progress of a running check or cleanup. */
  duplicate_covers?: DupSummary
  last_scan_at?: string | null
  scan?: ScanStatus
}

/** Background check or cleanup of duplicate covers in a library. */
export type DupStatus = { task: 'check' | 'remove' | ''; running: boolean; done: number; total: number; failed: number; error?: string }
export type DupSummary = { flagged: number; same: number; unchecked: number; status: DupStatus }
/** A candidate picture of a finding; `page` is the 1-based position in reading order (0: the current cover). */
export type DupPage = { page: number; name: string; doc?: string }
/** `same`: the pictures are equal; `different`: structurally a second cover, a person chooses. `repoint` (EPUB) points the cover page at the current cover instead of removing a page. */
export type DupFinding = { level: 'same' | 'different'; action: 'remove' | 'repoint'; keep: number; pages: DupPage[] }
export type DupBook = { book_id: number; title: string; series_title: string | null; number: number | null; format: string; file_name: string; cover_url: string; finding: DupFinding }
export type DupList = { items: DupBook[]; counts: { flagged: number; same: number; unchecked: number }; status: DupStatus }

/** Scan state of one library as reported by the server (internal/library Status). */
export type ScanStatus = {
  running: boolean
  progress: { phase: 'walking' | 'reading' | 'cleanup' | 'metadata' | 'waiting' | ''; total: number; done: number }
  started_at?: string
  finished_at?: string
  result?: { added: number; updated: number; moved: number; removed: number; unchanged: number }
  error?: string
}

/** Scan state of one series (GET /series/{id}/scan); 'waiting' while another scan of the library runs. */
export type SeriesScanStatus = ScanStatus & { new_volumes: number }

/** One entry of GET /fs/dirs. `library` is set when the folder is a library root, `inside_library` when it lies strictly below one (locked), `contains_library` when a library folder lies strictly below it (browsable, not choosable). */
export type FsDir = { name: string; path: string; library: { id: number; name: string } | null; inside_library: { id: number; name: string } | null; contains_library: { id: number; name: string } | null }
export type FsListing = { path: string; parent: string | null; dirs: FsDir[]; truncated?: boolean }

export type MediaKind = Library['kind']

/** State of "organise library" (GET /libraries/{id}/organise/status). */
export type OrganiseStatus = {
  running: boolean
  total: number
  done: number
  renamed: number
  converted: number
  queued: number
  failed: number
  skipped: number
  current: string
  error: string
  cancelled: boolean
  phase: '' | 'planning' | 'renaming' | 'queueing' | 'done'
}

export type OrganiseKind = 'rename' | 'convert' | 'conflict'
export type OrganiseItem = {
  book_id: number
  from: string
  to: string
  from_format: string
  to_format: string
  kind: OrganiseKind
  conflict_reason?: 'duplicate_target' | 'target_exists' | 'no_name' | 'outside_library' | 'busy'
}
export type OrganisePage = {
  counts: { rename: number; convert: number; conflict: number; unchanged: number }
  items: OrganiseItem[]
  next_cursor: number | null
}

export type AuthorOrder = 'natural' | 'sorted'
export type TemplateError = { code: string; token?: string; message: string }
export type NamingPreview = {
  examples: { case: 'series' | 'noseries' | 'author' | 'fraction'; number?: number; title: string; series?: string; with_series: boolean; sample: boolean; current?: string; path: string }[]
  errors: { naming_template?: TemplateError; naming_template_noseries?: TemplateError }
}

/** One input of a provider's credentials form. With several fields the credentials are sent as a JSON object keyed by name. */
export type CredentialField = { name: string; label: string; secret: boolean }

/** A choice of a provider (a store, a language), rendered as a select. An empty value means "default". */
export type SettingField = { name: string; default: string; options: { value: string; label: string }[] }

/** GET/PUT /metadata/settings (admin): options of the metadata service as a whole. */
export type MetadataSettings = { prefer_plot_summaries: boolean }

/** An entry of GET /metadata/providers (admin). The key itself is never sent, only whether one is stored. */
export type MetadataProvider = {
  id: string
  name: string
  description: string
  key_url: string
  paid: boolean
  default_enabled: boolean
  media_types: MediaKind[]
  enabled: boolean
  requires_credentials: boolean
  credentials_set: boolean
  /** The inputs of the credentials form; one API key unless the provider needs more (Metron: username and password). */
  credential_fields: CredentialField[]
  /** Reads web pages instead of an API: off by default, may break, may be against the site's terms. */
  scraper: boolean
  /** Options the provider declares; the chosen values are in settings. */
  setting_fields: SettingField[]
  settings: Record<string, unknown>
  /** Position per media type, 0 = asked first. */
  priority: Partial<Record<MediaKind, number>>
}

/** GET /metadata/jobs */
export type MetadataJobs = {
  queue: { queued: number; delayed: number; running: number; failed: number; writeback: number }
  idle: boolean
  refresh_interval_hours: number
}

/** name is the stored name (edit that); display_name is how the library of the book writes author names. */
export type Author = { id: number; name: string; display_name?: string; role: string }

export type Progress = { percent: number; updated_at: string }

export type Series = {
  /** The only volume of a one-shot (see the server's library.IsOneShot); only in shelf lists. The shelf shows it like a standalone volume. */
  one_shot?: Book
  id: number
  library_id: number
  title: string
  author: string | null
  /** The author the series is filed under; the name links to /author/:id. */
  author_id?: number | null
  year: number | null
  status: string | null
  total_volumes: number | null
  summary?: string | null
  publisher?: string | null
  language?: string | null
  genres?: string[]
  tags?: string[]
  book_count: number
  /** Kind of the series' library. */
  library_kind?: 'book' | 'manga' | 'comic'
  cover_url: string
  /** "rtl" for manga; null or absent: the library's default (manga: right to left). */
  reading_direction?: string | null
  /** Cover URLs of every volume (by volume number; the hover fan uses the first FAN_MAX); "" where a volume has no cover. Series lists only. */
  volume_covers?: string[]
  /** Cover colours ("#rrggbb", "" if unknown) of every volume (one spine each). Series lists only. */
  volume_colors?: string[]
  /** Titles of every volume ("" for none); shown on colour spines. Series lists only. */
  volume_titles?: string[]
  /** The user's progress (0..1, 1 when completed) in every volume, in the same order; absent when all are 0. Series lists only. */
  volume_progress?: number[]
  /** Version of the series picture (a wide image, banner.* / fanart.* or AniList), 0 or absent: none. Fetch it from /series/{id}/banner?v=<banner>. */
  banner?: number
  /** Where the picture comes from: "upload", "file", a provider ID, "generated" or "". */
  banner_source?: string
  /** Where the motif of the picture is, [x, y] as fractions (0..1) of its width and height; absent until worked out. The shelf crops around it. */
  banner_focus?: [number, number]
  /** Width / height of the picture (present with banner_focus). */
  banner_aspect?: number
}

export type Book = {
  id: number
  library_id: number
  series_id: number | null
  title: string
  number: number | null
  format: string
  /** Read from the file, not editable. */
  page_count: number | null
  /** page_count is an estimate: the e-book has no fixed pages. */
  page_count_estimated?: boolean
  size_bytes?: number
  year: number | null
  cover_url: string
  /** Dominant colour of the cover ("#rrggbb"), "" if there is no cover or no colour yet. */
  cover_color?: string
  authors: Author[]
  series_title: string | null
  library_kind: Library['kind']
  progress?: Progress
  /** Only set by GET /books/{id}. */
  release_date?: string | null
  publisher?: string | null
  language?: string | null
  isbn?: string | null
  summary?: string | null
  age_rating?: string | null
  genres?: string[]
}

/** GET /books/spotlight; the endpoint answers 204 (no body) when nothing qualifies. */
export type SpotlightBook = Book & { summary?: string | null }
export type Spotlight = { book: SpotlightBook; series: Series | null }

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

/** GET /conversions. `next_cursor` is opaque; `counts` follow the library filter, not the status filter. */
export type ConversionStatus = 'queued' | 'running' | 'done' | 'failed' | 'restored'
export type Conversion = {
  id: number
  book_id: number | null
  book_title: string
  series_title: string | null
  number: number | null
  /** "" if the book has no cover. */
  cover_url: string
  /** "convert" or "cover" (a duplicate cover was removed from the file; the format stays). */
  kind?: 'convert' | 'cover'
  library_id: number
  source_name: string
  source_format: string
  target_format: string
  status: ConversionStatus
  error: string
  created_at: string
  started_at: string | null
  finished_at: string | null
  can_restore: boolean
  /** When the kept original expires; null if it is kept for ever or not kept at all. */
  backup_until: string | null
}
export type ConversionPage = { items: Conversion[]; next_cursor: number | null; counts: Record<ConversionStatus, number> }

/** GET /books/{id}/conversion: the file of a volume and its latest conversion. */
export type BookFile = {
  library_id: number
  format: string
  file_name: string
  managed: boolean
  target_format: string
  needs_conversion: boolean
  /** Days the library keeps the original of a converted file: -1 for ever, 0 not at all. */
  keep_days: number
  job: { id: number; status: ConversionStatus; error_headline?: string } | null
}

/** PUT /books/{id}/read: marks a book as read or unread; answers with the new stored progress (null if unread without any). */
export function markRead(bookId: number, read: boolean) {
  return api<{ percent: number; completed: boolean; locator: string; updated_at: string } | null>('PUT', `/books/${bookId}/read`, { read })
}

/** The stored progress of one book; a book without any has locator "" and percent 0. */
export type ProgressState = { book_id: number; locator: string; percent: number; completed: boolean }

/** PUT /series/{id}/read: the same for every volume of the series the user can see; `changed` is how many volumes were touched,
 * `previous` their state before. */
export function markSeriesRead(seriesId: number, read: boolean) {
  return api<{ changed: number; previous: ProgressState[] }>('PUT', `/series/${seriesId}/read`, { read })
}

/** GET /books/{id}/progress, as a state that can be restored. */
export async function getProgressState(bookId: number): Promise<ProgressState> {
  const p = await api<{ percent: number; completed: boolean; locator: string } | null>('GET', `/books/${bookId}/progress`)
  return { book_id: bookId, locator: p?.locator ?? '', percent: p?.percent ?? 0, completed: p?.completed ?? false }
}

/** PUT /progress/restore: puts earlier states back (the undo of marking read or unread). */
export function restoreProgress(items: ProgressState[]) {
  return api('PUT', '/progress/restore', { items })
}

/** GET /dictionaries: one offline dictionary per language. */
export type DictionaryStatus = {
  lang: string
  name: string
  state: 'not_installed' | 'installing' | 'installed' | 'failed'
  bytes_read?: number
  bytes_total?: number
  entries: number
  forms: number
  size_bytes?: number
  source: string
  installed_at?: string
  error?: string
  license: string
  /** While installing: "dictionary", "frequencies" or "hints". */
  step?: 'dictionary' | 'frequencies' | 'hints'
  /** False for a dictionary installed before word hints existed (reinstall it). */
  hints: boolean
  /** True if the hints were built by an older version: they work, but reinstalling improves them. */
  hints_outdated?: boolean
  /** False for a dictionary installed before translations existed (reinstall it). */
  translations?: boolean
  freq_source?: string
  /** True for an installed dictionary that has to be reinstalled to get what this version builds. */
  update_needed?: boolean
  /** True if lookups work: installed, or being reinstalled over an old file that keeps serving. Undefined: use `state`. */
  usable?: boolean
  /** While installing: the installation was started by the automatic update. */
  automatic?: boolean
}

/** Answer of GET /dictionaries. */
export type DictionaryList = { dictionaries: DictionaryStatus[]; auto_update: boolean }

/** Whether the dictionary can be used for lookups (also while an old file is being reinstalled). */
export const dictionaryUsable = (d: DictionaryStatus | undefined) => !!d && (d.usable ?? d.state === 'installed')

/**
 * POST /dictionary/hints: sentences as lists of tokens (words and punctuation, no spaces); the answer is
 * `[sentence index, token index, hint]` for the tokens that get one.
 */
export function dictionaryHints(lang: string, sentences: string[][], level: number, signal?: AbortSignal) {
  return api<{ hints: [number, number, string][] }>('POST', '/dictionary/hints', { lang, sentences, level }, { signal }).then((r) => r.hints)
}

export type DictionarySense = { gloss: string; example?: string; tags?: string[] }
/** `other`: a less likely reading of the word in its sentence (shown below the likely one). */
export type DictionaryEntry = { word: string; pos: string; senses: DictionarySense[]; url: string; other?: boolean }
/** GET /dictionary/lookup. `found` is false for an unknown word. */
export type DictionaryResult = {
  lang: string
  query: string
  found: boolean
  word?: string
  entries: DictionaryEntry[]
  form_of?: { form: string; lemma: string; tags?: string[] }
  compound?: { parts: string[]; head: string }
  attribution?: { source: string; license: string; url: string }
  /** Set when a target language was asked for: the word translated into it. */
  target?: string
  translations?: { pos: string; glosses: string[] }[]
  translation_attribution?: { source: string; license: string; url: string }
}
