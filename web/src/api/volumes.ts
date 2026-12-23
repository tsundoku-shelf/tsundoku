// Types and helpers of the volume editor: the hand-kept volume list of a series (librarians and admins).

/** What a provider (or the series itself) says about a volume; empty strings are "not set". */
export type VolumeValues = { title: string; author: string; release_date: string }

/** A volume of the series that is in the library. Edits change the book itself. */
export type OwnedVolume = {
  id: number
  title: string
  authors: string[]
  release_date: string
  /** Title, author or date was edited by hand (manual and locked). */
  edited: boolean
}

/** One row of GET /series/{id}/volumes-edit. */
export type VolumeEditRow = {
  number: number
  /** Empty for a hidden volume. */
  status: 'owned' | 'missing' | 'announced' | 'extra' | ''
  owned: OwnedVolume | null
  provider: VolumeValues & { sources: string[] }
  /** Overrides entered by hand; empty means "take the provider's value". */
  manual: VolumeValues
  hidden: boolean
  added: boolean
}

/** GET /series/{id}/volumes-edit, and the answer of the save. */
export type VolumesEdit = {
  series_id: number
  /** 0: unknown. */
  total: number
  total_manual: boolean
  total_locked: boolean
  series_author: string
  /** What a provider says; only known while the total is not set by hand. */
  provider_total?: { value: number; provider: string }
  rows: VolumeEditRow[]
  /** Known volumes the plan does not count (undated ones outside the total, number 0), so they have no row. */
  unlisted: { number: number; title: string; release_date: string }[]
}

/** A row of the save. For an owned volume (`book_id`) the values are those of the book. */
export type VolumeSaveRow = {
  number: number
  title: string
  author: string
  release_date: string
  hidden: boolean
  added: boolean
  book_id?: number
  new_number?: number
}

/** Body of PUT /series/{id}/volumes. `total` absent: unchanged; null: unknown. */
export type VolumesSave = {
  total?: number | null
  reset_total?: boolean
  volumes: VolumeSaveRow[]
  removed: number[]
}

export const volumesEditKey = (seriesId: number) => ['series', seriesId, 'volumes-edit'] as const

/** YYYY, YYYY-MM or YYYY-MM-DD, as the server takes it. */
export const isReleaseDate = (s: string) => /^\d{4}(-\d{2}(-\d{2})?)?$/.test(s)
