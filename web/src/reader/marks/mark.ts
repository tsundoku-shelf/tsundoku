// The types of a mark. In a file of their own, without imports, so that the node tests can load them.

export type Mark = {
  id: string
  kind: 'bookmark' | 'note'
  locator: string
  percent: number
  label: string
  quote: string
  text: string
  created_at: string
  updated_at: string
}
export type NewMark = Pick<Mark, 'kind' | 'locator' | 'percent'> & Partial<Pick<Mark, 'label' | 'quote' | 'text'>>
/** A change that waits to be sent: `id` is the mark's UUID, `at` the ISO time of the change. A put carries the whole mark. */
export type QueuedMark = { id: string; bookId: number; op: 'put' | 'delete'; mark?: Mark; at: string }
