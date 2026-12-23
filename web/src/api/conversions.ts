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
