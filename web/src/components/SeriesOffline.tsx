import { useTranslation } from 'react-i18next'
import type { Book } from '../api/books'
import { useAuth } from '../auth'
import { follow, unfollow } from '../offline/follow'
import { cancelDownload, enqueueDownloads, useOffline } from '../offline/store'
import { useOnline } from '../offline/useOnline'
import { engineFor } from '../reader/settings'
import { useFailureText } from './useFailureText'
import { CheckIcon, DownloadIcon, OfflineIcon } from './icons'
import './offline.css'

/** Menu items (for ActionMenu) of a series; they keep the menu open, so the progress can be watched.
 * The first saves every volume that is not finished yet, with the progress of all of them together, and follows
 * the series; the second switches following on and off. */
export function SeriesOffline({ series, books }: { series: { id: number; title: string }; books: Book[] }) {
  const { t } = useTranslation()
  const item = { role: 'menuitem', 'data-keep': true }
  const userId = useAuth().data?.user?.id
  const online = useOnline()
  const { books: saved, jobs, follows } = useOffline()
  const failure = useFailureText()
  const supported = books.filter((b) => engineFor(b.format) !== 'unsupported')
  if (supported.length === 0 || userId === undefined || !saved) return null

  const unread = supported.filter((b) => (b.progress?.percent ?? 0) < 0.999)
  const have = new Set(saved.map((b) => b.bookId))
  const missing = unread.filter((b) => !have.has(b.id))
  const active = missing.filter((b) => jobs[b.id] && jobs[b.id].state !== 'failed')
  const failed = missing.find((b) => jobs[b.id]?.state === 'failed')
  const following = !!follows?.some((f) => f.seriesId === series.id && f.userId === userId)
  const ids = books.map((b) => b.id)

  const save = () => {
    void follow(series, userId, ids, missing.map((b) => b.id))
    enqueueDownloads(missing, userId)
  }

  let first = null
  if (active.length > 0) {
    const done = unread.length - active.length + active.reduce((n, b) => n + jobs[b.id].fraction, 0)
    const percent = Math.min(99, Math.round((done / unread.length) * 100))
    const label = t('offline.series.saving', { percent })
    first = (
      <button type="button" {...item} className="menuitem offline-run" aria-label={`${label}. ${t('offline.cancel')}`} title={t('offline.cancel')} onClick={() => active.forEach((b) => cancelDownload(b.id))}>
        <span className="offline-fill" style={{ width: `${percent}%` }} aria-hidden="true" />
        <span className="offline-run-text">
          <OfflineIcon />
          {label}
        </span>
      </button>
    )
  } else if (unread.length > 0 && missing.length === 0) {
    first = (
      <span className="menuitem offline-saved static" role="menuitem" aria-disabled>
        <CheckIcon />
        {t('offline.series.done')}
      </span>
    )
  } else if (unread.length > 0) {
    first = (
      <>
        <button type="button" {...item} className="menuitem" aria-label={t('offline.series.save')} disabled={!online} onClick={save}>
          <OfflineIcon />
          {t('offline.series.save')}
        </button>
        {failed && (
          <span role="status" className="small error offline-error">
            {failure(jobs[failed.id].failure)}
          </span>
        )}
      </>
    )
  }
  return (
    <>
      {first}
      <button type="button" role="menuitemcheckbox" aria-checked={following} data-keep className="menuitem" onClick={() => void (following ? unfollow(series.id) : follow(series, userId, ids, []))}>
        <DownloadIcon size={16} />
        {t('offline.follow.label')}
        <span className="menu-check" aria-hidden="true">
          <CheckIcon />
        </span>
      </button>
    </>
  )
}
