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
      <button type="button" className="btn" aria-label={t('metadata.refresh')} title={t('metadata.refresh')} disabled={refresh.isPending} onClick={() => refresh.mutate()}>
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M20 11a8 8 0 0 0-14.5-4.5L4 8M4 4v4h4M4 13a8 8 0 0 0 14.5 4.5L20 16M20 20v-4h-4" />
        </svg>
        <span className="btn-label">
          <span className="lbl-long">{t('metadata.refresh')}</span>
          <span className="lbl-short">{t('metadata.refreshShort')}</span>
        </span>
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
