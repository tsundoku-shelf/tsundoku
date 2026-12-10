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
export function OfflineButton({ book, menu = false }: { book: Book; menu?: boolean }) {
  const { t } = useTranslation()
  const item = menu ? { role: 'menuitem', 'data-keep': true } : {}
  const cls = menu ? 'menuitem' : 'btn'
  const labels = (long: string, short: string) => menu ? long : <><span className="lbl-long">{long}</span><span className="lbl-short">{short}</span></>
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
      <button type="button" {...item} className={`${cls} offline-run`} aria-label={`${label}. ${t('offline.cancel')}`} title={t('offline.cancel')} onClick={() => cancelDownload(book.id)}>
        <span className="offline-fill" style={{ width: `${percent}%` }} aria-hidden="true" />
        <span className="offline-run-text">
          <OfflineIcon />
          {labels(label, job.state === 'queued' ? t('offline.queued') : `${percent} %`)}
        </span>
      </button>
    )
  }
  // The file changed on the server since the download (size or page count; only known from the full book).
  const outdated = !!record && book.size_bytes !== undefined && record.marker !== marker(book)
  if (record && !outdated) {
    // In the menu the saved state is one item: it removes the copy.
    if (menu) {
      return (
        <button type="button" role="menuitem" data-keep className="menuitem" onClick={() => void removeOfflineBook(book.id)}>
          <TrashIcon />
          {t('offline.remove')}
        </button>
      )
    }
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
      <button type="button" {...item} className={cls} aria-label={label} disabled={!online} onClick={save}>
        <OfflineIcon />
        {labels(label, t(outdated ? 'offline.updateShort' : 'offline.saveShort'))}
      </button>
      {job?.state === 'failed' && (
        <span role="status" className="small error offline-error">
          {failure(job.failure)}
        </span>
      )}
    </>
  )
}
