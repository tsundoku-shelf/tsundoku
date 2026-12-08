import { useTranslation } from 'react-i18next'
import type { Book } from '../api'
import { useAuth } from '../auth'
import { marker } from '../offline/download'
import { cancelDownload, enqueueDownloads, removeOfflineBook, useOffline } from '../offline/store'
import { useOnline } from '../offline/useOnline'
import { engineFor } from '../reader/settings'
import { useFailureText } from './useFailureText'
import { CheckIcon, OfflineIcon, TrashIcon } from './icons'
import './offline.css'

/**
 * Save a book for offline reading, in four states: idle, downloading (shows the percentage; pressing it
 * cancels), saved ("On this device", plus a button to remove it) and outdated (the file on the server changed).
 */
export function OfflineButton({ book }: { book: Book }) {
  const { t } = useTranslation()
  const userId = useAuth().data?.user?.id
  const online = useOnline()
  const { books, jobs } = useOffline()
  const failure = useFailureText()
  const record = books?.find((b) => b.bookId === book.id)
  const job = jobs[book.id]
  if (engineFor(book.format) === 'unsupported' || userId === undefined) return null
  const save = () => enqueueDownloads([book.id], userId)

  if (job && job.state !== 'failed') {
    const percent = Math.round(job.fraction * 100)
    const label = job.state === 'queued' ? t('offline.queued') : t('offline.saving', { percent })
    return (
      <button type="button" className="btn offline-run" aria-label={`${label}. ${t('offline.cancel')}`} title={t('offline.cancel')} onClick={() => cancelDownload(book.id)}>
        <span className="offline-fill" style={{ width: `${percent}%` }} aria-hidden="true" />
        <span className="offline-run-text">
          <OfflineIcon />
          <span className="lbl-long">{label}</span>
          <span className="lbl-short">{job.state === 'queued' ? t('offline.queued') : `${percent} %`}</span>
        </span>
      </button>
    )
  }
  // The file changed on the server since the download (size or page count; only known from the full book).
  const outdated = !!record && book.size_bytes !== undefined && record.marker !== marker(book)
  if (record && !outdated) {
    return (
      <span className="btn offline-saved" role="group" aria-label={t('offline.saved')}>
        <span className="offline-saved-label">
          <CheckIcon />
          <span className="lbl-long">{t('offline.saved')}</span>
          <span className="lbl-short">{t('offline.savedShort')}</span>
        </span>
        <button type="button" className="offline-remove" aria-label={t('offline.remove')} title={t('offline.remove')} onClick={() => void removeOfflineBook(book.id)}>
          <TrashIcon />
        </button>
      </span>
    )
  }
  const label = t(outdated ? 'offline.update' : 'offline.save')
  return (
    <>
      <button type="button" className="btn" aria-label={label} disabled={!online} onClick={save}>
        <OfflineIcon />
        <span className="lbl-long">{label}</span>
        <span className="lbl-short">{t(outdated ? 'offline.updateShort' : 'offline.saveShort')}</span>
      </button>
      {job?.state === 'failed' && (
        <span role="status" className="small error offline-error">
          {failure(job.failure)}
        </span>
      )}
    </>
  )
}
