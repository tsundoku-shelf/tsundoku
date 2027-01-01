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
  result?: { added: number; updated: number; moved: number; removed: number; unchanged: number; unreadable: number }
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
