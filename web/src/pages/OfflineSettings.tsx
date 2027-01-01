// The settings of "On this device": the same sections in the sidebar (cards) and in the sheet (plain).
import { useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { formatSize } from '../api/requests'
import { ConfirmButton } from '../components/ConfirmButton'
import { setFollowMobile, useConnectionKnown, useFollowMobile } from '../offline/follow'
import type { Follow, OfflineBook } from '../offline/idb'
import { findRead, setRemoveRead, turnOnRemoveRead, useRemoveRead } from '../offline/removeRead'
import { removeAllOffline } from '../offline/store'
import { bytesOf, useHoldText, useStorageText, type Estimate } from './offlineText'

/** A followed series, or one whose switch was turned off on this visit. */
export type FollowRow = { follow: Follow; on: boolean }

export function StorageBar({ estimate }: { estimate: Estimate }) {
  const { t } = useTranslation()
  const share = (estimate.usage / estimate.quota) * 100
  return (
    <span className="bar offline-bar" role="meter" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share)} aria-label={t('offline.storage.title')}>
      <span style={{ width: `${Math.max(1, Math.min(100, share))}%` }} />
    </span>
  )
}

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
    <div className="offline-setting">
      <div className="offline-setting-text">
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

function MobileSetting() {
  const { t } = useTranslation()
  const mobile = useFollowMobile()
  const known = useConnectionKnown()
  const id = useId()
  if (!known) return <span className="muted small">{t('offline.follow.anyConnection')}</span>
  return (
    <div className="offline-setting">
      <div className="offline-setting-text">
        <strong id={`${id}-label`}>{t('offline.follow.mobile')}</strong>
        <span id={`${id}-hint`} className="muted small">
          {t('offline.follow.mobileHint')}
        </span>
      </div>
      <button type="button" className="switch" role="switch" aria-checked={mobile} aria-labelledby={`${id}-label`} aria-describedby={`${id}-hint`} onClick={() => setFollowMobile(!mobile)} />
    </div>
  )
}

function FollowSetting({ row: { follow, on }, shell, onToggle }: { row: FollowRow; shell: boolean; onToggle: (row: FollowRow) => void }) {
  const { t, i18n } = useTranslation()
  const holdText = useHoldText()
  const status =
    on && follow.hold
      ? holdText(follow.hold)
      : follow.checkedAt
        ? t('offline.follow.checked', { date: new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(follow.checkedAt)) })
        : t('offline.follow.never')
  const text = (
    <>
      <strong>{follow.title}</strong>
      <span className="muted small">{status}</span>
    </>
  )
  return (
    <div className="offline-setting">
      {shell ? (
        <div className="offline-setting-text">{text}</div>
      ) : (
        <Link to={`/series/${follow.seriesId}`} className="offline-setting-text">
          {text}
        </Link>
      )}
      <button type="button" className="switch" role="switch" aria-checked={on} aria-label={t('offline.follow.series', { title: follow.title })} onClick={() => onToggle({ follow, on })} />
    </div>
  )
}

export function OfflineSettings({
  sheet,
  books,
  estimate,
  pending,
  online,
  syncing,
  onSync,
  rows,
  followed,
  shell,
  onToggle,
}: {
  sheet: boolean
  books: OfflineBook[]
  estimate: Estimate | null
  pending: number
  online: boolean
  syncing: boolean
  onSync: () => void
  rows: FollowRow[]
  /** Some series is followed right now. */
  followed: boolean
  shell: boolean
  onToggle: (row: FollowRow) => void
}) {
  const { t } = useTranslation()
  const storage = useStorageText(estimate, bytesOf(books))
  const section = sheet ? 'sheet-sec offline-section' : 'card offline-section'
  return (
    <>
      <section className={section}>
        <h3>{t('offline.storage.title')}</h3>
        {estimate && <StorageBar estimate={estimate} />}
        <span className="muted small">{storage}</span>
        <span className="muted small">{t('offline.storage.note')}</span>
        {books.length > 0 && <ConfirmButton label={t('offline.removeAll')} question={t(followed ? 'offline.removeAllAskFollows' : 'offline.removeAllAsk')} onConfirm={() => void removeAllOffline()} />}
      </section>

      {pending > 0 ? (
        <section className={section}>
          <h3>{t('offline.sync.title')}</h3>
          <span className="small" role="status">
            {t('offline.sync.pending', { count: pending })}
          </span>
          <button type="button" className="btn" disabled={!online || syncing} onClick={onSync}>
            {t('offline.sync.now')}
          </button>
        </section>
      ) : (
        <p className="muted small offline-synced" role="status">
          {t('offline.sync.done')}
        </p>
      )}

      <section className={section}>
        <h3>{t('offline.automatic')}</h3>
        <RemoveReadSetting />
        {rows.length > 0 && <MobileSetting />}
      </section>

      {rows.length > 0 && (
        <section className={section}>
          <h3>{t('offline.follow.section')}</h3>
          {rows.map((row) => (
            <FollowSetting key={row.follow.seriesId} row={row} shell={shell} onToggle={onToggle} />
          ))}
          <span className="muted small">{t('offline.follow.hint')}</span>
        </section>
      )}
    </>
  )
}
