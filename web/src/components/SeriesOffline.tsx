import { useTranslation } from 'react-i18next'
import type { Book } from '../api'
import { useAuth } from '../auth'
import { cancelDownload, enqueueDownloads, useOffline } from '../offline/store'
import { useOnline } from '../offline/useOnline'
import { engineFor } from '../reader/settings'
import { useFailureText } from './useFailureText'
import { CheckIcon, OfflineIcon } from './icons'
import './offline.css'

/** Saves every volume of the series that is not finished yet, with the progress of all of them together. */
export function SeriesOffline({ books }: { books: Book[] }) {
  const { t } = useTranslation()
  const userId = useAuth().data?.user?.id
  const online = useOnline()
  const { books: saved, jobs } = useOffline()
  const failure = useFailureText()
  const unread = books.filter((b) => (b.progress?.percent ?? 0) < 0.999 && engineFor(b.format) !== 'unsupported')
  if (unread.length === 0 || userId === undefined || !saved) return null

  const have = new Set(saved.map((b) => b.bookId))
  const missing = unread.filter((b) => !have.has(b.id))
  const active = missing.filter((b) => jobs[b.id] && jobs[b.id].state !== 'failed')
  const failed = missing.find((b) => jobs[b.id]?.state === 'failed')

  if (active.length > 0) {
    const done = unread.length - active.length + active.reduce((n, b) => n + jobs[b.id].fraction, 0)
    const percent = Math.min(99, Math.round((done / unread.length) * 100))
    const label = t('offline.series.saving', { percent })
    return (
      <button type="button" className="btn offline-run" aria-label={`${label}. ${t('offline.cancel')}`} title={t('offline.cancel')} onClick={() => active.forEach((b) => cancelDownload(b.id))}>
        <span className="offline-fill" style={{ width: `${percent}%` }} aria-hidden="true" />
        <span className="offline-run-text">
          <OfflineIcon />
          <span className="lbl-long">{label}</span>
          <span className="lbl-short">{`${percent} %`}</span>
        </span>
      </button>
    )
  }
  if (missing.length === 0) {
    return (
      <span className="btn offline-saved static" role="status">
        <CheckIcon />
        <span className="lbl-long">{t('offline.series.done')}</span>
        <span className="lbl-short">{t('offline.savedShort')}</span>
      </span>
    )
  }
  return (
    <>
      <button type="button" className="btn" aria-label={t('offline.series.save')} disabled={!online} onClick={() => enqueueDownloads(missing.map((b) => b.id), userId)}>
        <OfflineIcon />
        <span className="lbl-long">{t('offline.series.save')}</span>
        <span className="lbl-short">{t('offline.saveShort')}</span>
      </button>
      {failed && (
        <span role="status" className="small error offline-error">
          {failure(jobs[failed.id].failure)}
        </span>
      )}
    </>
  )
}
