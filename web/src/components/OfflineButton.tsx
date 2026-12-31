import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { Book } from '../api/books'
import { useNarration } from '../api/narration'
import { formatSize } from '../api/requests'
import { useAuth } from '../auth'
import { isOutdated } from '../offline/shared'
import { cancelDownload, enqueueDownloads, enqueueNarration, redownload, removeOfflineBook, storageEstimate, useOffline } from '../offline/store'
import { useOnline } from '../offline/useOnline'
import { engineFor } from '../reader/settings'
import { useFailureText } from './useFailureText'
import { CheckIcon, HeadphonesIcon, OfflineIcon, TrashIcon } from './icons'
import { Sheet } from './Sheet'
import './offline.css'

/**
 * Save a book for offline reading, in four states: idle, downloading (shows the percentage; pressing it
 * cancels), saved ("On this device", plus a button to remove it) and outdated (the file on the server changed).
 * A finished narration can be saved with it, added later or renewed (removing it: NarrationButton).
 */
export function OfflineButton({ book, menu = false }: { book: Book; menu?: boolean }) {
  const { t, i18n } = useTranslation()
  const item = menu ? { role: 'menuitem', 'data-keep': true } : {}
  const cls = menu ? 'menuitem' : 'btn'
  const labels = (long: string, short: string) => menu ? long : <><span className="lbl-long">{long}</span><span className="lbl-short">{short}</span></>
  const userId = useAuth().data?.user?.id
  const online = useOnline()
  const { books, jobs } = useOffline()
  const failure = useFailureText()
  const record = books?.find((b) => b.bookId === book.id)
  const job = jobs[book.id]
  const narration = useNarration(book.id, engineFor(book.format) === 'epub').data?.narration
  const done = narration?.status === 'done' ? narration : null
  const saved = record?.narration
  const [choosing, setChoosing] = useState(false)
  const [free, setFree] = useState<number | null>(null)
  useEffect(() => {
    if (done) void storageEstimate().then((e) => setFree(e && e.quota - e.usage))
  }, [done, books])
  if (engineFor(book.format) === 'unsupported' || userId === undefined) return null
  const save = () => enqueueDownloads([book.id], userId)
  const size = (bytes: number) => formatSize(bytes, i18n.language)
  const fits = (bytes: number) => free === null || bytes <= free
  const failed = job?.state === 'failed' && (
    <span role="status" className="small error offline-error">
      {failure(job.failure)}
    </span>
  )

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
  // The file changed on the server since the download (its size; only known from the full book).
  const outdated = !!record && isOutdated(record.marker, book)
  if (record && !outdated) {
    const renew = !!saved && !!done && done.version !== saved.version
    const add = done && (!saved || renew) ? done : null
    // What an older copy of the audio takes is free again.
    const room = !add || fits(add.bytes - (saved?.bytes ?? 0))
    const audio = (
      <>
        {add && (
          <button type="button" {...item} className={cls} aria-label={t(renew ? 'offline.narration.update' : 'offline.narration.add', { size: size(add.bytes) })} disabled={!online || !room} onClick={() => enqueueNarration(book.id, userId)}>
            <HeadphonesIcon />
            {labels(t(renew ? 'offline.narration.update' : 'offline.narration.add', { size: size(add.bytes) }), t(renew ? 'offline.narration.updateShort' : 'offline.narration.addShort'))}
          </button>
        )}
        {!room && (
          <span role="status" className="small error offline-error">
            {t('offline.narration.noRoom')}
          </span>
        )}
        {failed}
      </>
    )
    // In the menu the saved state is one item: it removes the copy.
    if (menu) {
      return (
        <>
          {audio}
          <button type="button" role="menuitem" data-keep className="menuitem" onClick={() => void removeOfflineBook(book.id)}>
            <TrashIcon />
            {t('offline.remove')}
          </button>
        </>
      )
    }
    return (
      <>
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
        {audio}
      </>
    )
  }
  const label = t(outdated ? 'offline.update' : 'offline.save')
  return (
    <>
      <button
        type="button"
        // Opening the choice closes the menu.
        {...(menu && done && !outdated ? { role: 'menuitem' } : item)}
        className={cls}
        aria-label={label}
        disabled={!online}
        onClick={outdated ? () => void redownload(book.id, userId) : done ? () => setChoosing(true) : save}
      >
        <OfflineIcon />
        {labels(label, t(outdated ? 'offline.updateShort' : 'offline.saveShort'))}
      </button>
      {failed}
      {done && (
        <Sheet open={choosing} title={t('offline.save')} subtitle={book.title} onClose={() => setChoosing(false)} className="offline-choice">
          {[true, false].map((audio) => {
            const bytes = (book.size_bytes ?? 0) + (audio ? done.bytes : 0)
            return (
              <button
                key={String(audio)}
                type="button"
                className={audio ? 'btn primary' : 'btn'}
                disabled={!fits(bytes)}
                onClick={() => {
                  setChoosing(false)
                  enqueueDownloads([book.id], userId, audio)
                }}
              >
                {t(audio ? 'offline.narration.withAudio' : 'offline.narration.bookOnly', { size: size(bytes) })}
              </button>
            )
          })}
          {!fits((book.size_bytes ?? 0) + done.bytes) && <p className="error small" role="status">{t('offline.narration.noRoom')}</p>}
        </Sheet>
      )}
    </>
  )
}
