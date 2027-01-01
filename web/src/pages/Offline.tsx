import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useAuth } from '../auth'
import { DownloadIcon, OfflineIcon, SlidersIcon, TrashIcon, WifiOffIcon } from '../components/icons'
import { Sheet } from '../components/Sheet'
import { useFailureText } from '../components/useFailureText'
import { Cover } from '../components/shelf/Cover'
import { volumeNumber } from '../components/shelf/entries'
import { shortVolumeTitle } from '../components/shelf/volumeTitle'
import { useMediaQuery } from '../lib/useMediaQuery'
import { readCachedProgress } from '../offline/cache'
import { restoreFollow, unfollow } from '../offline/follow'
import { groupBooks, type SeriesGroup } from '../offline/groups'
import type { Follow, OfflineBook } from '../offline/idb'
import { queuedProgress, flushProgress } from '../offline/progressQueue'
import { cancelDownload, removeOfflineBook, retryDownload, storageEstimate, useOffline } from '../offline/store'
import { useOnline } from '../offline/useOnline'
import { formatSize } from '../api/requests'
import { BackButton } from './BackButton'
import { OfflineSettings, StorageBar, type FollowRow } from './OfflineSettings'
import { bytesOf, useHoldText, useStorageText, type Estimate } from './offlineText'
import '../components/offline.css'

/** One saved book: cover and text open the reader. In a series group the volume number names it. */
function BookRow({ book: b, inSeries, percent }: { book: OfflineBook; inSeries: boolean; percent: number }) {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const number = inSeries ? volumeNumber(b.number) : undefined
  const own = number === undefined ? null : shortVolumeTitle(b.title, b.series, b.number)
  const meta = [b.format.toUpperCase(), formatSize(b.bytes, lang), b.narration && t('offline.narration.size', { size: formatSize(b.narration.bytes, lang) })].filter(Boolean).join(' · ')
  return (
    <li className="offline-row">
      <Link to={`/read/${b.bookId}`} className="offline-open" aria-label={t('library.readVolume', { title: b.title })}>
        <span className="thumb offline-thumb" aria-hidden="true">
          <Cover src={b.cover} title={b.title} />
        </span>
        <span className="offline-text">
          <span className="offline-title">{number === undefined ? b.title : t('book.volume', { n: number })}</span>
          {own && <span className="small">{own}</span>}
          <span className="muted small">{meta}</span>
        </span>
      </Link>
      <span className="offline-progress">
        <span className="bar" aria-hidden="true">
          <span style={{ width: `${Math.round(percent * 100)}%` }} />
        </span>
        <span className="muted small">{new Intl.NumberFormat(lang, { style: 'percent' }).format(percent)}</span>
      </span>
      <button type="button" className="btn icon" aria-label={t('offline.removeBook', { title: b.title })} title={t('offline.remove')} onClick={() => void removeOfflineBook(b.bookId)}>
        <TrashIcon />
      </button>
    </li>
  )
}

function Group({ title, meta, to, follow, books, inSeries, percents }: { title: string; meta?: string; to?: string; follow?: SeriesGroup['follow']; books: OfflineBook[]; inSeries: boolean; percents: Record<number, number> }) {
  const { t } = useTranslation()
  const holdText = useHoldText()
  return (
    <section className="offline-group" aria-label={title}>
      <div className="offline-group-head">
        <h2>{to ? <Link to={to}>{title}</Link> : title}</h2>
        {meta && <span className="muted small">{meta}</span>}
        {follow && (
          <span className="offline-group-chip">
            {follow.hold ? (
              <span className="chip warn">
                {follow.hold.reason === 'wifi' && <WifiOffIcon size={14} />}
                {holdText(follow.hold)}
              </span>
            ) : (
              <span className="chip">
                <DownloadIcon size={14} />
                {t('offline.follow.active')}
              </span>
            )}
          </span>
        )}
      </div>
      {books.length > 0 && (
        <ul className="card offline-rows">
          {books.map((b) => (
            <BookRow key={b.bookId} book={b} inSeries={inSeries} percent={percents[b.bookId] ?? 0} />
          ))}
        </ul>
      )}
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
  const [estimate, setEstimate] = useState<Estimate | null>(null)
  const [syncing, setSyncing] = useState(false)
  // With room for it the settings are a sidebar, otherwise a sheet: only one of the two is ever rendered.
  const wide = useMediaQuery('(min-width: 901px)')
  const [settingsOpen, setSettingsOpen] = useState(false)
  // Series switched off on this visit: their rows stay, so that they can be switched on again.
  const [dropped, setDropped] = useState<Follow[]>([])
  const list = books ?? []
  const total = bytesOf(list)
  const running = Object.values(jobs)
  const storage = useStorageText(estimate, total)
  const { series, singles } = groupBooks(list, follows ?? [], lang)
  const rows: FollowRow[] = [
    ...(follows ?? []).map((follow) => ({ follow, on: true })),
    ...dropped.filter((d) => !follows?.some((f) => f.seriesId === d.seriesId)).map((follow) => ({ follow, on: false })),
  ].sort((a, b) => a.follow.title.localeCompare(b.follow.title, lang) || a.follow.seriesId - b.follow.seriesId)
  // A window that grew has the sidebar: the sheet does not come back when it shrinks again.
  if (wide && settingsOpen) setSettingsOpen(false)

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
  const toggleFollow = ({ follow, on }: FollowRow) => {
    if (!on) return void restoreFollow(follow)
    setDropped((old) => [...old.filter((f) => f.seriesId !== follow.seriesId), follow])
    void unfollow(follow.seriesId)
  }
  const pct = new Intl.NumberFormat(lang, { style: 'percent' })
  // "Series · Volume n" of a download; empty for a book without either.
  const seriesLine = (b: { series: string | null; number: number | null }) =>
    [b.series, b.number !== null && volumeNumber(b.number) ? t('book.volume', { n: volumeNumber(b.number) }) : null].filter(Boolean).join(' · ')
  const settings = (sheet: boolean) => (
    <OfflineSettings
      sheet={sheet}
      books={list}
      estimate={estimate}
      pending={pending}
      online={online}
      syncing={syncing}
      onSync={() => void sync()}
      rows={rows}
      followed={!!follows?.length}
      shell={shell}
      onToggle={toggleFollow}
    />
  )

  return (
    <div className="page-wide offline-page">
      <div className="page-head">
        {!shell && <BackButton to="/" label={t('nav.home')} />}
        <div className="page-head-text">
          <h1 className="page-title">{t('offline.title')}</h1>
          <span className="page-meta">{books && t('offline.meta', { count: list.length, size: formatSize(total, lang) })}</span>
        </div>
        {!wide && (
          <div className="page-actions">
            <button type="button" className="btn icon offline-settings" aria-label={t('offline.settings')} aria-haspopup="dialog" onClick={() => setSettingsOpen(true)}>
              <SlidersIcon />
              <span className="offline-settings-label">{t('offline.settings')}</span>
            </button>
          </div>
        )}
      </div>

      {!wide && (
        <div className="offline-storage-line">
          <strong>{t('offline.storage.title')}</strong>
          {estimate ? <StorageBar estimate={estimate} /> : <span />}
          <span className="muted small">{storage}</span>
        </div>
      )}

      <div className={wide ? 'offline-cols' : undefined}>
        <div className="offline-main">
          {running.length > 0 && (
            <section className="offline-group" aria-label={t('offline.downloads')}>
              <div className="offline-group-head">
                <h2>{t('offline.downloads')}</h2>
              </div>
              <ul className="card offline-rows">
                {running.map((j) => (
                  <li key={j.bookId} className="offline-row offline-job">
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
            </section>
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

          {books &&
            series.map((g) => (
              <Group
                key={g.key}
                title={g.title}
                meta={g.books.length > 0 ? t('offline.volumes', { count: g.books.length, size: formatSize(bytesOf(g.books), lang) }) : undefined}
                to={!shell && g.seriesId !== null ? `/series/${g.seriesId}` : undefined}
                follow={g.follow}
                books={g.books}
                inSeries
                percents={percents}
              />
            ))}
          {singles.length > 0 && <Group title={t('offline.singles')} meta={t('offline.meta', { count: singles.length, size: formatSize(bytesOf(singles), lang) })} books={singles} inSeries={false} percents={percents} />}
        </div>
        {wide && (
          <aside className="offline-side" aria-label={t('offline.settings')}>
            {settings(false)}
          </aside>
        )}
      </div>

      <Sheet open={!wide && settingsOpen} title={t('offline.settings')} onClose={() => setSettingsOpen(false)}>
        {settings(true)}
      </Sheet>
    </div>
  )
}
