import { queryOptions } from '@tanstack/react-query'
import { api } from '../../api'
import { isActiveVolume, missingVolumesKey, type MissingVolumes, type RequestKind } from '../../requests'

/** The missing volumes of one library or of all; asked again every 15 s while a requested volume is on the move. */
export const missingVolumesQuery = (scope: { library?: number; kind?: RequestKind }) =>
  queryOptions({
    queryKey: [...missingVolumesKey, scope.library ?? null, scope.kind ?? null],
    queryFn: () => {
      const q = new URLSearchParams()
      if (scope.library !== undefined) q.set('library', String(scope.library))
      if (scope.kind) q.set('kind', scope.kind)
      const qs = q.toString()
      return api<MissingVolumes>('GET', `/missing-volumes${qs ? `?${qs}` : ''}`)
    },
    refetchInterval: (query) => (query.state.data?.items.some((s) => s.requested.some((r) => isActiveVolume(r.status))) ? 15_000 : false),
  })
