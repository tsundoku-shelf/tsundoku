import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, ApiError, type Library } from '../api'
import { errorText } from '../pages/errors'

/**
 * Per-library control for writing metadata into the files: the on/off switch (admins) and the
 * "write now" action. Read-only libraries are never written, so they only get a note.
 */
export function LibraryWriteback({ library: lib }: { library: Library }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const toggle = useMutation({
    mutationFn: (on: boolean) => api<Library>('PATCH', `/libraries/${lib.id}`, { writeback: on }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['libraries'] }),
  })
  const now = useMutation({
    mutationFn: () => api<{ queued: number }>('POST', `/libraries/${lib.id}/metadata/writeback`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['metadata', 'jobs'] }),
  })

  if (lib.mode !== 'managed') {
    return <p className="lib-write muted small">{t('metadata.writeReadonly')}</p>
  }
  const err = now.error ?? toggle.error
  return (
    <div className="lib-write">
      <div className="lib-write-text">
        <strong>{t('metadata.writeTitle')}</strong>
        <p className="muted small">{t('metadata.writeHint')}</p>
      </div>
      <div className="lib-write-ctl">
        <label className="switch">
          <input
            type="checkbox"
            role="switch"
            checked={lib.writeback}
            disabled={toggle.isPending}
            aria-label={t('metadata.writeSwitch', { name: lib.name })}
            onChange={(e) => toggle.mutate(e.target.checked)}
          />
          <span className="slider" aria-hidden="true" />
        </label>
        <div className="refresh">
          <button type="button" disabled={now.isPending || !lib.writeback} onClick={() => now.mutate()}>
            {t('metadata.writeNow')}
          </button>
          <span role="status" className="small">
            {!lib.writeback && <span className="muted">{t('metadata.writeOff')}</span>}
            {now.isSuccess && lib.writeback && (
              <span className="ok">{now.data.queued > 0 ? t('metadata.writeQueued', { count: now.data.queued }) : t('metadata.writeNothing')}</span>
            )}
            {err && <span className="error">{err instanceof ApiError && err.status === 409 ? t('metadata.writeOff') : errorText(t, err)}</span>}
          </span>
        </div>
      </div>
    </div>
  )
}
