import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../../api/client'
import { relativeTimeByUnit } from '../../lib/relativeTime'
import { formatDuration, formatSpeed, repeatBody, requestsKey, type RequestItem, type RequestStatus } from '../../api/requests'
import { Cover } from '../shelf/Cover'
import { Svg } from './icons'
import { PATH } from './paths'
import { ReleaseSheet } from './ReleaseSheet'
import { CancelSheet, DenySheet, DetailsSheet, RemoveSheet } from './RequestSheets'
import { detailText, requestErrorText } from './requestText'
import { MenuItem, RowMenu } from './RowMenu'

/** Tone of the status chip. */
const TONE: Record<RequestStatus, string> = {
  pending: 'warn',
  approved: 'accent',
  searching: '',
  downloading: 'accent',
  importing: 'accent',
  available: 'ok',
  failed: 'err',
  denied: 'err',
  cancelled: '',
}

function Progress({ value, paused }: { value: number; paused: boolean }) {
  const pct = Math.round(Math.min(Math.max(value, 0), 1) * 100)
  return (
    <span className={`req-bar${paused ? ' paused' : ''}`} role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct}>
      <span className="req-bar-fill" style={{ width: `${pct}%` }} />
    </span>
  )
}

export function RequestRow({ item: r, staff, admin }: { item: RequestItem; staff: boolean; admin: boolean }) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const [denying, setDenying] = useState(false)
  const [details, setDetails] = useState(false)
  const [picking, setPicking] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [cancelling, setCancelling] = useState(false)
  const done = () => qc.invalidateQueries({ queryKey: requestsKey })
  const approve = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/approve`), onSuccess: done })
  const cancel = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/cancel`), onSuccess: done })
  const again = useMutation({ mutationFn: () => api('POST', '/requests', repeatBody(r)), onSuccess: done })
  const dl = r.download
  const paused = dl?.state === 'paused'
  const pause = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/${paused ? 'resume' : 'pause'}`), onSuccess: done })
  const search = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/search`), onSuccess: done })
  const retryImport = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/import`), onSuccess: done })
  const dismiss = useMutation({ mutationFn: () => api('POST', `/requests/${r.id}/dismiss`), onSuccess: done })
  // Cancelling a running download or an import throws work away, so those ask first.
  const askCancel = () => (r.status === 'downloading' || r.status === 'importing' ? setCancelling(true) : cancel.mutate())
  const error = approve.error ?? cancel.error ?? again.error ?? pause.error ?? search.error ?? retryImport.error ?? dismiss.error

  const by = r.mine ? t('req.by.me') : r.requested_by ? t('req.by.name', { name: r.requested_by }) : ''
  const meta = [
    t(`req.kind.${r.media_type}`),
    r.author || null,
    r.series && r.volume != null ? t('req.seriesVolume', { series: r.series, n: r.volume }) : r.volume != null ? t('req.volume', { n: r.volume }) : null,
    by,
    relativeTimeByUnit(r.created_at, i18n.language),
  ]
    .filter(Boolean)
    .join(' · ')

  const percent = dl ? Math.round(dl.progress * 100) : 0
  const running = r.status === 'downloading' && dl
  // "qBittorrent · 4.1 MB/s · 1 min left" for librarians and admins, "1 min left" for the requester.
  const stateLine = running
    ? [
        dl.client,
        paused ? t('req.dl.state.paused') : dl.state === 'downloading' && dl.speed ? formatSpeed(dl.speed, i18n.language) : dl.state !== 'downloading' ? t(`req.dl.state.${dl.state}`, { defaultValue: '' }) : '',
        !paused && dl.state === 'downloading' && dl.eta >= 0 ? t('req.dl.left', { time: formatDuration(dl.eta, i18n.language) }) : '',
      ]
        .filter(Boolean)
        .join(' · ')
    : ''
  const detail = running ? (r.status_detail ? detailText(t, r, i18n.language) : '') : detailText(t, r, i18n.language)

  let main: ReactNode = null
  let side: ReactNode = null
  const detailsBtn = (
    <button type="button" className="btn icon" aria-label={t('req.action.details')} title={t('req.action.details')} onClick={() => setDetails(true)}>
      <Svg d={PATH.more} />
    </button>
  )
  // Finished requests can be taken off the list; the books stay.
  const finished = r.status === 'available' || r.status === 'failed' || r.status === 'denied' || r.status === 'cancelled'
  const dismissItem = (close: () => void) =>
    finished && (
      <MenuItem icon={PATH.trash} onClick={() => {
          close()
          dismiss.mutate()
        }}>
        {t('req.action.dismiss')}
      </MenuItem>
    )
  const finishedBtn = (
    <RowMenu label={t('req.action.more')}>
      {(close) => (
        <>
          <MenuItem icon={PATH.more} onClick={() => {
              close()
              setDetails(true)
            }}>
            {t('req.action.details')}
          </MenuItem>
          {dismissItem(close)}
        </>
      )}
    </RowMenu>
  )
  const mainCancel = r.can_cancel && !r.can_approve && !r.can_control && !r.can_pick
  // The more menu of librarians and admins; readers get the details button.
  const menu = staff && (r.can_pick || r.can_remove || r.can_retry_import || (r.can_cancel && !mainCancel))
  const moreBtn = menu ? (
    <RowMenu label={t('req.action.more')}>
      {(close) => (
        <>
          <MenuItem icon={PATH.more} onClick={() => {
              close()
              setDetails(true)
            }}>
            {t('req.action.details')}
          </MenuItem>
          {r.can_pick && (
            <MenuItem icon={PATH.redo} onClick={() => {
                close()
                search.mutate()
              }}>
              {t('req.action.searchAgain')}
            </MenuItem>
          )}
          {r.can_remove && (
            <MenuItem icon={PATH.trash} danger onClick={() => {
                close()
                setRemoving(true)
              }}>
              {t('req.action.removeDownload')}
            </MenuItem>
          )}
          {r.can_cancel && !mainCancel && (
            <MenuItem icon={PATH.x} danger onClick={() => {
                close()
                askCancel()
              }}>
              {t('req.action.cancelRequest')}
            </MenuItem>
          )}
          {dismissItem(close)}
        </>
      )}
    </RowMenu>
  ) : (
    detailsBtn
  )
  if (r.can_approve) {
    main = (
      <button type="button" className="btn primary" disabled={approve.isPending} onClick={() => approve.mutate()}>
        <Svg d={PATH.check} />
        {t('req.action.approve')}
      </button>
    )
    side = (
      <button type="button" className="btn icon" aria-label={t('req.action.deny')} title={t('req.action.deny')} onClick={() => setDenying(true)}>
        <Svg d={PATH.x} />
      </button>
    )
  } else if (r.can_control) {
    main = (
      <button type="button" className="btn" disabled={pause.isPending} onClick={() => pause.mutate()}>
        <Svg d={paused ? PATH.play : PATH.pause} />
        {t(paused ? 'req.action.resume' : 'req.action.pause')}
      </button>
    )
    side = moreBtn
  } else if (r.status === 'failed' && r.can_retry_import) {
    // A finished download that could not be imported: fixing the settings and retrying beats searching again.
    main = (
      <button type="button" className="btn primary" disabled={retryImport.isPending} onClick={() => retryImport.mutate()}>
        <Svg d={PATH.redo} />
        {t('req.action.retryImport')}
      </button>
    )
    side = moreBtn
  } else if (r.can_pick) {
    main = (
      <button type="button" className="btn primary" onClick={() => setPicking(true)}>
        <Svg d={PATH.list} />
        {t('req.action.pick')}
      </button>
    )
    side = moreBtn
  } else if (r.can_cancel) {
    main = (
      <button type="button" className="btn" disabled={cancel.isPending} onClick={askCancel}>
        <Svg d={PATH.x} />
        {t('req.action.cancel')}
      </button>
    )
    side = moreBtn
  } else if (r.status === 'available') {
    // The series page if the import found one, else the volume itself.
    const to = r.series_id ? `/series/${r.series_id}` : r.book_id ? `/read/${r.book_id}` : '/library'
    main = (
      <Link to={to} className="btn">
        <Svg d={PATH.book} />
        {t(r.series_id || r.book_id ? 'req.action.read' : 'req.action.library')}
      </Link>
    )
    side = finishedBtn
  } else if (r.status === 'failed' || r.status === 'denied' || r.status === 'cancelled') {
    main = (
      <button type="button" className="btn" disabled={again.isPending} onClick={() => again.mutate()}>
        <Svg d={PATH.redo} />
        {t('req.action.again')}
      </button>
    )
    side = finishedBtn
  } else {
    side = moreBtn
  }

  return (
    <article className={`req-row${r.status === 'denied' || r.status === 'cancelled' ? ' off' : ''}`}>
      <span className="thumb req-row-cover">
        <Cover src={r.cover} title={r.title} placeholder />
      </span>
      <div className="req-row-text">
        <h3 className="req-title">{r.title}</h3>
        <span className="req-meta">{meta}</span>
      </div>
      <div className="req-row-state">
        <span className={`chip ${TONE[r.status]}`}>{running ? `${t('req.status.downloading')} · ${percent} %` : t(`req.status.${r.status}`)}</span>
        {running && <Progress value={dl.progress} paused={paused} />}
        {stateLine && <span className="req-meta small">{stateLine}</span>}
        {detail && <span className="req-meta small">{detail}</span>}
        {error && <span className="error small">{requestErrorText(t, error)}</span>}
      </div>
      <div className="req-row-actions">
        <span className="req-main-slot">{main}</span>
        <span className="req-side-slot">{side}</span>
      </div>
      {denying && <DenySheet item={r} onClose={() => setDenying(false)} onDone={done} />}
      {details && <DetailsSheet item={r} onClose={() => setDetails(false)} />}
      {picking && <ReleaseSheet item={r} admin={admin} onClose={() => setPicking(false)} onDone={done} />}
      {removing && <RemoveSheet item={r} onClose={() => setRemoving(false)} onDone={done} />}
      {cancelling && <CancelSheet item={r} onClose={() => setCancelling(false)} onDone={done} />}
    </article>
  )
}
