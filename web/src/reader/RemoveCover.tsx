// Deleting a second cover on page 2 from inside the reader, for librarians: the button under the top
// bar, the confirmation sheet, and the line with the undo after the book was reloaded.
import { useMutation, useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { Book } from '../api/books'
import { atLeast, useAuth } from '../auth'
import { keepLine } from '../components/DuplicateCovers'
import { Sheet } from '../components/Sheet'
import { useOnline } from '../offline/useOnline'
import { errorText } from '../lib/errors'
import { IconClose, IconTrash } from './icons'
import type { FileJob } from './types'
import './RemoveCover.css'

/** A picture of a page: an address, or a file read out of the book. */
type Picture = string | (() => Promise<Blob | null>)

const DONE_MS = 12_000

type Props = {
  book: Book
  /** Page 2 is in view and can be a second cover. */
  offered: boolean
  /** The bars are shown and nothing else is open. */
  visible: boolean
  /** Page 1, if it has a picture of its own, and page 2. */
  keep: Picture | null
  drop: Picture
  /** What the server needs to know which page goes. */
  body: () => object
  /** The place in view, to return to after an undo. */
  locator: () => string
  holdPosition: (on: boolean) => Promise<void>
  onFileChanged: (job: FileJob, locator: string) => void
}

export function RemoveCover(p: Props) {
  const { t } = useTranslation()
  const allowed = atLeast(useAuth().data?.user?.role, 'librarian')
  const online = useOnline()
  const [open, setOpen] = useState(false)
  const remove = useMutation({
    mutationFn: async () => {
      const locator = p.locator()
      await p.holdPosition(true)
      try {
        return { job: await api<FileJob>('POST', `/books/${p.book.id}/cover-page/remove`, p.body()), locator }
      } catch (e) {
        void p.holdPosition(false)
        throw e
      }
    },
    onSuccess: ({ job, locator }) => p.onFileChanged(job, locator),
  })
  // Stays open until the answer is there (and the reader reloads).
  const busy = remove.isPending || remove.isSuccess
  const shown = open || busy
  const close = () => {
    if (!busy) setOpen(false)
  }

  // The reader's keys leave prevented events alone: nothing turns behind the sheet, even when the
  // focus got lost (the sheet handles the keys inside it itself).
  useEffect(() => {
    if (!shown) return
    const onKey = (e: KeyboardEvent) => {
      if ((e.target as Element).closest?.('[role="dialog"]')) return
      e.preventDefault()
      if (e.key === 'Escape' && !busy) setOpen(false)
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [shown, busy])

  if (!allowed) return null
  return (
    <>
      {online && p.offered && (
        <div className="rc-offer" data-hidden={!p.visible || shown} inert={!p.visible || shown}>
          <button
            type="button"
            className="btn rc-pill"
            aria-haspopup="dialog"
            onClick={() => {
              remove.reset()
              setOpen(true)
            }}
          >
            <IconTrash width={18} height={18} />
            <span>{t('reader.removeCover.button')}</span>
          </button>
        </div>
      )}
      <Confirm {...p} open={shown} busy={busy} error={remove.error} onConfirm={() => remove.mutate()} onClose={close} />
    </>
  )
}

function Confirm({ book, keep, drop, open, busy, error, onConfirm, onClose }: Props & { open: boolean; busy: boolean; error: Error | null; onConfirm: () => void; onClose: () => void }) {
  const { t } = useTranslation()
  const rewritable = book.format !== 'cbr' && book.format !== 'cb7'
  const info = useQuery({
    queryKey: ['book-dup', book.id],
    queryFn: () => api<{ managed: boolean; keep_days: number }>('GET', `/books/${book.id}/duplicate-cover`),
    enabled: open && rewritable,
  })
  const blocked = !rewritable ? t('reader.removeCover.format') : info.data && !info.data.managed ? t('reader.removeCover.readonly') : null
  const failed = error ?? info.error
  return (
    <Sheet
      open={open}
      className="rc-sheet"
      title={t('reader.removeCover.title')}
      subtitle={book.title}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" disabled={busy} onClick={onClose}>
            {t(blocked ? 'actions.close' : 'actions.cancel')}
          </button>
          {!blocked && (
            <button type="button" className="btn primary danger" disabled={busy || !info.data} onClick={onConfirm}>
              {t('reader.removeCover.confirm')}
            </button>
          )}
        </>
      }
    >
      <div className="dc-cands">
        {keep !== null && <Candidate picture={keep} page={1} state={blocked ? '' : t('reader.removeCover.stays')} />}
        <Candidate picture={drop} page={2} state={blocked ? '' : t('reader.removeCover.goes')} />
      </div>
      {blocked ? (
        <p>{blocked}</p>
      ) : (
        <>
          <p>{t('reader.removeCover.text')}</p>
          {info.data && (info.data.keep_days === 0 ? <p className="rc-warn">{t('reader.removeCover.noUndo')}</p> : <p>{keepLine(t, info.data.keep_days)}</p>)}
        </>
      )}
      {failed && (
        <p className="error" role="alert">
          {errorText(t, failed)}
        </p>
      )}
    </Sheet>
  )
}

function Candidate({ picture, page, state }: { picture: Picture; page: number; state: string }) {
  const { t } = useTranslation()
  const [url, setUrl] = useState(typeof picture === 'string' ? picture : undefined)
  // Read once: the picture of an open sheet does not change.
  const [load] = useState(() => (typeof picture === 'string' ? null : picture))
  useEffect(() => {
    if (!load) return
    let dead = false
    let made: string | undefined
    void load().then(
      (blob) => {
        if (!blob || dead) return
        made = URL.createObjectURL(blob)
        setUrl(made)
      },
      () => {}, // the label says which page it is
    )
    return () => {
      dead = true
      if (made) URL.revokeObjectURL(made)
    }
  }, [load])
  return (
    <div className="dc-cand static">
      <span className="dc-thumb">{url && <img src={url} alt="" draggable={false} />}</span>
      <span className="dc-cand-label">
        <span>
          <b>{t('dupcover.page', { page })}</b>
          {state && <small>{state}</small>}
        </span>
      </span>
    </div>
  )
}

/** After the reload: what happened, with the undo. Goes away by itself unless it is in use. */
export function CoverRemoved({ job, holdPosition, onUndone, onDismiss }: { job: FileJob; holdPosition: (on: boolean) => Promise<void>; onUndone: () => Promise<void>; onDismiss: () => void }) {
  const { t } = useTranslation()
  const [hover, setHover] = useState(false)
  const [focus, setFocus] = useState(false)
  const undo = useMutation({
    mutationFn: async () => {
      await holdPosition(true)
      try {
        await api('POST', `/conversions/${job.id}/restore`)
      } catch (e) {
        void holdPosition(false)
        throw e
      }
      await onUndone()
    },
  })
  const busy = undo.isPending
  useEffect(() => {
    if (hover || focus || busy) return
    const timer = setTimeout(onDismiss, DONE_MS)
    return () => clearTimeout(timer)
  }, [hover, focus, busy, onDismiss])

  return (
    <div className="rc-done">
      <div
        className="rc-done-box"
        role="status"
        onPointerEnter={(e) => e.pointerType === 'mouse' && setHover(true)}
        onPointerLeave={() => setHover(false)}
        onFocus={() => setFocus(true)}
        onBlur={(e) => !e.currentTarget.contains(e.relatedTarget) && setFocus(false)}
      >
        <span>{undo.isError ? errorText(t, undo.error) : t('reader.removeCover.done')}</span>
        {job.can_restore && (
          <button type="button" className="rc-undo" disabled={busy} onClick={() => undo.mutate()}>
            {t('reader.removeCover.undo')}
          </button>
        )}
        <button type="button" className="rc-x" disabled={busy} aria-label={t('actions.close')} onClick={onDismiss}>
          <IconClose width={16} height={16} />
        </button>
      </div>
    </div>
  )
}
