import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../api/client'
import type { Library } from '../api/libraries'
import { errorText } from '../lib/errors'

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
    return <p className="lib-write muted">{t('metadata.writeReadonly')}</p>
  }
  const err = now.error ?? toggle.error
  return (
    <div className="lib-write">
      <div className="lib-write-text">
        <strong>{t('metadata.writeTitle')}</strong>
        <p className="muted small">{t('metadata.writeHint')}</p>
      </div>
      <div className="lib-write-ctl">
        <button type="button" className="btn" disabled={now.isPending || !lib.writeback} onClick={() => now.mutate()}>
          {t('metadata.writeNow')}
        </button>
        <button
          type="button"
          className="switch"
          role="switch"
          aria-checked={lib.writeback}
          disabled={toggle.isPending}
          aria-label={t('metadata.writeSwitch', { name: lib.name })}
          onClick={() => toggle.mutate(!lib.writeback)}
        />
        <span role="status">
          {!lib.writeback && <span className="muted">{t('metadata.writeOff')}</span>}
          {now.isSuccess && lib.writeback && (
            <span className="ok">{now.data.queued > 0 ? t('metadata.writeQueued', { count: now.data.queued }) : t('metadata.writeNothing')}</span>
          )}
          {err && <span className="error">{err instanceof ApiError && err.status === 409 ? t('metadata.writeOff') : errorText(t, err)}</span>}
        </span>
      </div>
    </div>
  )
}
