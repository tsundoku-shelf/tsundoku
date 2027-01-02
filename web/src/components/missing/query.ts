import { queryOptions } from '@tanstack/react-query'
import { api } from '../../api/client'
import { isMoving, missingVolumesKey, type MissingVolumes, type RequestKind } from '../../api/requests'

export type MissingScope = { library?: number; kind?: RequestKind }

/** "?library=…&kind=…" of the scope, or "" for all. */
export function scopeSearch(scope: MissingScope) {
  const q = new URLSearchParams()
  if (scope.library !== undefined) q.set('library', String(scope.library))
  if (scope.kind) q.set('kind', scope.kind)
  const qs = q.toString()
  return qs ? `?${qs}` : ''
}

/** The missing volumes of one library or of all; asked again every 15 s while a requested volume is on the move. */
export const missingVolumesQuery = (scope: MissingScope) =>
  queryOptions({
    queryKey: [...missingVolumesKey, scope.library ?? null, scope.kind ?? null],
    queryFn: () => api<MissingVolumes>('GET', `/missing-volumes${scopeSearch(scope)}`),
    refetchInterval: (query) => (query.state.data?.items.some((s) => s.requested.some((r) => isMoving(r.status))) ? 15_000 : false),
  })
