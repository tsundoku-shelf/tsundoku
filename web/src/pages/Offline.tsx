import { useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useAuth } from '../auth'
import { ConfirmButton } from '../components/ConfirmButton'
import { OfflineIcon, TrashIcon } from '../components/icons'
import { useFailureText } from '../components/useFailureText'
import { Cover } from '../components/shelf/Cover'
import { volumeNumber } from '../components/shelf/entries'
import { readCachedProgress } from '../offline/cache'
import { setFollowMobile, unfollow, useConnectionKnown, useFollowMobile } from '../offline/follow'
import type { Follow, OfflineBook } from '../offline/idb'
import { queuedProgress, flushProgress } from '../offline/progressQueue'
import { findRead, setRemoveRead, turnOnRemoveRead, useRemoveRead } from '../offline/removeRead'
import { cancelDownload, removeAllOffline, removeOfflineBook, retryDownload, storageEstimate, useOffline } from '../offline/store'
import { useOnline } from '../offline/useOnline'
import { formatSize } from '../api/requests'
import { BackButton } from './BackButton'
import '../components/offline.css'

const bytesOf = (books: OfflineBook[]) => books.reduce((n, b) => n + b.bytes + (b.narration?.bytes ?? 0), 0)

/** The switch "remove read books automatically"; with books that are read already it asks what to do with them. */
function RemoveReadSetting() {
  const { t, i18n } = useTranslation()
  const on = useRemoveRead()
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState<OfflineBook[] | null>(null)
  const toggle = useRef<HTMLButtonElement>(null)
  const refocus = useRef(false)
  const id = useId()

  // The switch is disabled while checking and asking; the focus goes back once it is enabled again.
  useEffect(() => {
    if (!refocus.current || busy || asking) return
    refocus.current = false
    toggle.current?.focus()
  }, [busy, asking])

  const work = async (task: () => Promise<void>) => {
    refocus.current = true
    setBusy(true)
    try {
      await task()
    } finally {
      setBusy(false)
    }
  }
  const click = () => {
    if (on) return setRemoveRead(false)
    void work(async () => {
      const read = await findRead()
      if (read.length > 0) setAsking(read)
      else setRemoveRead(true)
    })
  }
  const answer = (keep: boolean) => {
    const read = asking!
    void work(async () => {
      await turnOnRemoveRead(read, keep)
      setAsking(null)
    })
  }
  const cancel = () => {
    refocus.current = true
    setAsking(null)
  }

  return (
    <div className="offline-auto">
      <div className="offline-auto-text">
        <strong id={`${id}-label`}>{t('offline.removeRead.label')}</strong>
        <span id={`${id}-hint`} className="muted small">
          {t('offline.removeRead.hint')}
        </span>
      </div>
      <button
        ref={toggle}
        type="button"
        className="switch"
        role="switch"
        aria-checked={on}
        aria-busy={busy}
        disabled={busy || !!asking}
        aria-labelledby={`${id}-label`}
        aria-describedby={`${id}-hint`}
        onClick={click}
      />
      {asking && (
        <div className="offline-auto-ask" role="alertdialog" aria-labelledby={`${id}-question`}>
          <span id={`${id}-question`} className="small">
            {t('offline.removeRead.question', { count: asking.length, size: formatSize(bytesOf(asking), i18n.language) })}
          </span>
          <button type="button" className="btn primary danger" disabled={busy} onClick={() => answer(false)}>
            {t('offline.removeRead.remove')}
          </button>
          <button type="button" className="btn" disabled={busy} onClick={() => answer(true)} autoFocus>
            {t('offline.removeRead.keep')}
          </button>
          <button type="button" className="btn" disabled={busy} onClick={cancel}>
            {t('actions.cancel')}
          </button>
        </div>
      )}
    </div>
  )
}

/** The followed series, with why new volumes are waiting, and whether mobile data may be used. */
function FollowedSeries({ follows, shell }: { follows: Follow[]; shell: boolean }) {
  const { t, i18n } = useTranslation()
  const mobile = useFollowMobile()
  const known = useConnectionKnown()
  const id = useId()
  const status = ({ hold, checkedAt }: Follow) => {
    if (hold) return t(`offline.follow.${hold.reason}`, { count: hold.count })
    if (!checkedAt) return t('offline.follow.never')
    return t('offline.follow.checked', { date: new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(checkedAt)) })
  }
  return (
    <section className="card offline-follows" aria-labelledby={`${id}-title`}>
      <div className="offline-auto-text">
        <strong id={`${id}-title`}>{t('offline.follow.label')}</strong>
        <span className="muted small">{t('offline.follow.hint')}</span>
      </div>
      {known ? (
        <div className="offline-follow-setting">
          <span id={`${id}-mobile`}>{t('offline.follow.mobile')}</span>
          <button type="button" className="switch" role="switch" aria-checked={mobile} aria-labelledby={`${id}-mobile`} onClick={() => setFollowMobile(!mobile)} />
        </div>
      ) : (
        <span className="muted small">{t('offline.follow.anyConnection')}</span>
      )}
      <ul className="offline-follow-list">
        {follows.map((f) => (
          <li key={f.seriesId}>
            <div className="offline-auto-text">
              {shell ? (
                <span className="offline-title">{f.title}</span>
              ) : (
                <Link to={`/series/${f.seriesId}`} className="offline-title">
                  {f.title}
                </Link>
              )}
              <span className="muted small">{status(f)}</span>
            </div>
            <button type="button" className="btn" aria-label={t('offline.follow.stopSeries', { title: f.title })} onClick={() => void unfollow(f.seriesId)}>
              {t('offline.follow.stop')}
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** "On this device": the books saved for offline reading, the storage they use and the sync state. */
export default function Offline() {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const online = useOnline()
  // Without an auth state the app runs as the offline shell, where there is no home to go back to.
  const shell = !useAuth().data
  const failure = useFailureText()
  const { books, jobs, pending, follows } = useOffline()
  const [percents, setPercents] = useState<Record<number, number>>({})
  const [estimate, setEstimate] = useState<{ usage: number; quota: number } | null>(null)
  const [syncing, setSyncing] = useState(false)
  const list = books ?? []
  const total = bytesOf(list)
  const running = Object.values(jobs)

  // Reading progress of each book: the position stored with it, or a newer one still waiting to be sent.
  useEffect(() => {
    let live = true
    void (async () => {
      const queued = new Map((await queuedProgress()).map((q) => [q.bookId, q.percent]))
      const out: Record<number, number> = {}
      for (const b of list) out[b.bookId] = queued.get(b.bookId) ?? (await readCachedProgress(b.bookId))?.percent ?? 0
      if (live) setPercents(out)
    })()
    return () => {
      live = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [books, pending])

  useEffect(() => {
    void storageEstimate().then(setEstimate)
  }, [total, running.length])

  const sync = async () => {
    setSyncing(true)
    await flushProgress()
    setSyncing(false)
  }
  const pct = new Intl.NumberFormat(lang, { style: 'percent' })
  // "Series · Volume n" of a saved book or a download; empty for a book without either.
  const seriesLine = (b: { series: string | null; number: number | null }) =>
    [b.series, b.number !== null && volumeNumber(b.number) ? t('book.volume', { n: volumeNumber(b.number) }) : null].filter(Boolean).join(' · ')

  return (
    <div className="page-wide offline-page">
      <div className="page-head">
        {!shell && <BackButton to="/" label={t('nav.home')} />}
        <div className="page-head-text">
          <h1 className="page-title">{t('offline.title')}</h1>
          <span className="page-meta">{books && t('offline.meta', { count: list.length, size: formatSize(total, lang) })}</span>
        </div>
        {list.length > 0 && (
          <div className="page-actions pair">
            <ConfirmButton label={t('offline.removeAll')} question={t(follows?.length ? 'offline.removeAllAskFollows' : 'offline.removeAllAsk')} onConfirm={() => void removeAllOffline()} />
          </div>
        )}
      </div>

      <section className="card offline-status" aria-label={t('offline.storage.title')}>
        <div className="offline-stat">
          <div className="offline-stat-head">
            <strong>{t('offline.storage.title')}</strong>
            <span className="muted small">
              {estimate ? t('offline.storage.of', { used: formatSize(estimate.usage, lang), quota: formatSize(estimate.quota, lang) }) : t('offline.storage.books', { size: formatSize(total, lang) })}
            </span>
          </div>
          {estimate && (
            <span className="bar" role="meter" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round((estimate.usage / estimate.quota) * 100)} aria-label={t('offline.storage.title')}>
              <span style={{ width: `${Math.max(1, Math.min(100, (estimate.usage / estimate.quota) * 100))}%` }} />
            </span>
          )}
          <span className="muted small">{t('offline.storage.note')}</span>
        </div>
        <div className="offline-stat offline-sync">
          <div className="offline-stat-head">
            <strong>{t('offline.sync.title')}</strong>
            <span className={pending > 0 ? 'small' : 'muted small'} role="status">
              {pending > 0 ? t('offline.sync.pending', { count: pending }) : t('offline.sync.done')}
            </span>
          </div>
          {pending > 0 && (
            <button type="button" className="btn" disabled={!online || syncing} onClick={() => void sync()}>
              {t('offline.sync.now')}
            </button>
          )}
        </div>
        <RemoveReadSetting />
      </section>

      {follows && follows.length > 0 && <FollowedSeries follows={follows} shell={shell} />}

      {running.length > 0 && (
        <ul className="offline-list" aria-label={t('offline.downloads')}>
          {running.map((j) => (
            <li key={j.bookId} className="offline-item">
              <div className="offline-text">
                <span className="offline-title">{j.title}</span>
                {seriesLine(j) && <span className="muted small">{seriesLine(j)}</span>}
                {j.state === 'failed' ? (
                  <span className="small error">{failure(j.failure)}</span>
                ) : (
                  <span className="offline-progress">
                    <span className="bar" aria-hidden="true">
                      <span style={{ width: `${Math.round(j.fraction * 100)}%` }} />
                    </span>
                    <span className="muted small">{j.state === 'queued' ? t('offline.queued') : pct.format(j.fraction)}</span>
                  </span>
                )}
              </div>
              <div className="offline-actions">
                {j.state === 'failed' && (
                  <button type="button" className="btn" disabled={!online} onClick={() => retryDownload(j)}>
                    {t('actions.retry')}
                  </button>
                )}
                <button type="button" className="btn" onClick={() => cancelDownload(j.bookId)}>
                  {t('actions.cancel')}
                </button>
              </div>
            </li>
          ))}
        </ul>
      )}

      {books && list.length === 0 && running.length === 0 && (
        <section className="card offline-empty">
          <span className="offline-empty-icon" aria-hidden="true">
            <OfflineIcon size={28} />
          </span>
          <h2>{t('offline.empty.title')}</h2>
          <p className="muted">{t('offline.empty.text')}</p>
          <Link to="/library" className="btn primary">
            {t('offline.empty.action')}
          </Link>
        </section>
      )}

      {list.length > 0 && (
        <ul className="offline-list" aria-label={t('offline.title')}>
          {list.map((b) => {
            const p = percents[b.bookId] ?? 0
            return (
              <li key={b.bookId} className="offline-item">
                <Link to={`/read/${b.bookId}`} className="thumb offline-thumb" aria-label={t('library.readVolume', { title: b.title })} tabIndex={-1}>
                  <Cover src={b.cover} title={b.title} />
                </Link>
                <div className="offline-text">
                  <span className="offline-title">{b.title}</span>
                  <span className="muted small">{[seriesLine(b), b.format.toUpperCase(), formatSize(b.bytes, lang), b.narration && t('offline.narration.size', { size: formatSize(b.narration.bytes, lang) })].filter(Boolean).join(' · ')}</span>
                  <span className="offline-progress">
                    <span className="bar" aria-hidden="true">
                      <span style={{ width: `${Math.round(p * 100)}%` }} />
                    </span>
                    <span className="muted small">{t('book.progress', { percent: Math.round(p * 100) })}</span>
                  </span>
                </div>
                <div className="offline-actions">
                  <Link to={`/read/${b.bookId}`} className="btn primary">
                    {t(p >= 0.999 ? 'book.again' : p > 0 ? 'book.resume' : 'book.read')}
                  </Link>
                  <button type="button" className="btn icon" aria-label={t('offline.removeBook', { title: b.title })} title={t('offline.remove')} onClick={() => void removeOfflineBook(b.bookId)}>
                    <TrashIcon />
                  </button>
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
