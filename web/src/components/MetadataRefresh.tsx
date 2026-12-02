import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../api'
import { errorText } from '../pages/errors'

/** Queues a metadata lookup for every series and book of a library (librarians and admins). */
export function MetadataRefresh({ libraryId }: { libraryId: number }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const refresh = useMutation({
    mutationFn: () => api<{ queued: number }>('POST', `/libraries/${libraryId}/metadata/refresh`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['metadata', 'jobs'] }),
  })
  const err = refresh.error
  return (
    <div className="refresh">
      <button type="button" disabled={refresh.isPending} onClick={() => refresh.mutate()}>
        {t('metadata.refresh')}
      </button>
      <span role="status" className="small">
        {refresh.isSuccess && (
          <span className="ok">{refresh.data.queued > 0 ? t('metadata.refreshQueued', { count: refresh.data.queued }) : t('metadata.refreshNothing')}</span>
        )}
        {err && <span className="error">{err instanceof ApiError && err.status === 409 ? t('metadata.noProvider') : errorText(t, err)}</span>}
      </span>
    </div>
  )
}
