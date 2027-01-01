// Without imports, so that the node tests can load it.

/** Where a volume stands for the reader: untouched, being read (a ribbon), finished (dog-ear, worn edges). */
export type ReadState = 'unread' | 'started' | 'read'

/** readState of a bare percentage (0..1), as in Series.volume_progress. */
export function stateOf(p: number): ReadState {
  return p >= 0.999 ? 'read' : p > 0 ? 'started' : 'unread'
}
