import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../../api/client'
import { errorText } from '../../lib/errors'
import { formatSize, requestsKey, type RequestItem } from '../../api/requests'
import { Sheet } from '../Sheet'
import { Cover } from '../shelf/Cover'
import { detailText, requestErrorText } from './requestText'

export function ClearSheet({ count, staff, onClose }: { count: number; staff: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const clear = useMutation({
    mutationFn: () => api('POST', '/requests/dismiss', { filter: 'done' }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: requestsKey })
      onClose()
    },
  })
  return (
    <Sheet
      open
      title={t('req.clear.title')}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="submit" form="clear-form" className="btn primary danger" disabled={clear.isPending}>
            {t('req.clear.confirm')}
          </button>
        </>
      }
    >
      <form
        id="clear-form"
        className="form sheet-sec"
        onSubmit={(e) => {
          e.preventDefault()
          clear.mutate()
        }}
      >
        <p className="req-sheet-detail">{t('req.clear.text', { count })}</p>
        {staff && <small className="muted">{t('req.clear.staff')}</small>}
        {clear.isError && <p className="error">{errorText(t, clear.error)}</p>}
      </form>
    </Sheet>
  )
}

export function DenySheet({ item, onClose, onDone }: { item: RequestItem; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const [reason, setReason] = useState('')
  const deny = useMutation({
    mutationFn: () => api('POST', `/requests/${item.id}/deny`, { reason: reason.trim() }),
    onSuccess: () => {
      onDone()
      onClose()
    },
  })
  return (
    <Sheet
      open
      title={t('req.deny.title')}
      subtitle={item.title}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="submit" form="deny-form" className="btn primary danger" disabled={deny.isPending}>
            {t('req.action.deny')}
          </button>
        </>
      }
    >
      <form
        id="deny-form"
        className="form sheet-sec"
        onSubmit={(e) => {
          e.preventDefault()
          deny.mutate()
        }}
      >
        <label>
          {t('req.deny.reason')}
          <textarea rows={3} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} />
          <small className="muted">{t('req.deny.hint')}</small>
        </label>
        {deny.isError && <p className="error">{errorText(t, deny.error)}</p>}
      </form>
    </Sheet>
  )
}

export function DetailsSheet({ item: r, onClose }: { item: RequestItem; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const dl = r.download
  const when = new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium', timeStyle: 'short' })
  const rows: [string, string][] = [
    [t('req.details.type'), t(`kinds.${r.media_type}`)],
    [t('req.details.author'), r.author],
    [t('req.details.volume'), r.volume != null ? String(r.volume) : ''],
    [t('req.details.year'), r.year ? String(r.year) : ''],
    [t('req.details.isbn'), r.isbn],
    [t('req.details.source'), r.provider],
    [t('req.details.requestedBy'), r.mine ? t('req.by.you') : r.requested_by],
    [t('req.details.requestedAt'), when.format(new Date(r.created_at))],
    [t('req.details.decidedAt'), r.decided_at ? when.format(new Date(r.decided_at)) : ''],
    [t('req.details.release'), dl?.release ?? ''],
    [t('req.details.indexer'), dl?.indexer ?? ''],
    [t('req.details.client'), dl?.client ?? ''],
    [t('req.details.size'), dl?.size ? formatSize(dl.size, i18n.language) : ''],
    [t('req.details.lastSearch'), r.last_search_at ? when.format(new Date(r.last_search_at)) : ''],
  ]
  return (
    <Sheet open title={r.title} subtitle={t(`req.status.${r.status}`)} onClose={onClose}>
      <section className="sheet-sec">
        <div className="req-sheet-top">
          <span className="thumb req-hit-cover">
            <Cover src={r.cover} title={r.title} placeholder />
          </span>
          <p className="req-sheet-detail">{detailText(t, r, i18n.language)}</p>
        </div>
        {r.description && <p className="req-desc">{r.description}</p>}
      </section>
      <section className="sheet-sec">
        <dl className="req-facts">
          {rows
            .filter(([, v]) => v)
            .map(([k, v]) => (
              <div key={k}>
                <dt>{k}</dt>
                <dd>{v}</dd>
              </div>
            ))}
        </dl>
      </section>
    </Sheet>
  )
}

/** Confirm cancelling a request whose download is running or being imported. */
export function CancelSheet({ item, onClose, onDone }: { item: RequestItem; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const cancel = useMutation({
    mutationFn: () => api('POST', `/requests/${item.id}/cancel`),
    onSuccess: () => {
      onDone()
      onClose()
    },
  })
  return (
    <Sheet
      open
      title={t('req.cancel.title')}
      subtitle={item.title}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t('actions.close')}
          </button>
          <button type="submit" form="cancel-form" className="btn primary danger" disabled={cancel.isPending}>
            {t('req.action.cancelRequest')}
          </button>
        </>
      }
    >
      <form
        id="cancel-form"
        className="form sheet-sec"
        onSubmit={(e) => {
          e.preventDefault()
          cancel.mutate()
        }}
      >
        <p className="req-sheet-detail">{t(item.status === 'importing' ? 'req.cancel.importing' : 'req.cancel.downloading')}</p>
        {cancel.isError && <p className="error">{requestErrorText(t, cancel.error)}</p>}
      </form>
    </Sheet>
  )
}

/** Take a download out of its client; the request goes back to the search or is cancelled. */
export function RemoveSheet({ item, onClose, onDone }: { item: RequestItem; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const [deleteFiles, setDeleteFiles] = useState(false)
  const [cancel, setCancel] = useState(false)
  const remove = useMutation({
    mutationFn: () => api('POST', `/requests/${item.id}/remove`, { delete_files: deleteFiles, cancel }),
    onSuccess: () => {
      onDone()
      onClose()
    },
  })
  return (
    <Sheet
      open
      title={t('req.remove.title')}
      subtitle={item.title}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="submit" form="remove-form" className="btn primary danger" disabled={remove.isPending}>
            {t('req.remove.confirm')}
          </button>
        </>
      }
    >
      <form
        id="remove-form"
        className="form sheet-sec"
        onSubmit={(e) => {
          e.preventDefault()
          remove.mutate()
        }}
      >
        <p className="req-sheet-detail">{t('req.remove.hint', { client: item.download?.client || t('req.downloads.title') })}</p>
        <label className="check-row">
          <input type="checkbox" className="chk" checked={deleteFiles} onChange={(e) => setDeleteFiles(e.target.checked)} />
          {t('req.remove.deleteFiles')}
        </label>
        <label className="check-row">
          <input type="checkbox" className="chk" checked={cancel} onChange={(e) => setCancel(e.target.checked)} />
          {t('req.remove.cancel')}
        </label>
        <small className="muted">{t('req.remove.cancelHint')}</small>
        {remove.isError && <p className="error">{requestErrorText(t, remove.error)}</p>}
      </form>
    </Sheet>
  )
}
