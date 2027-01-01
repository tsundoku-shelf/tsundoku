import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { dismissReadMessage, useReadMessage, useUndoRead, type ReadMessage } from './quickRead'
import { RemoveReadAsk } from './RemoveReadAsk'
import './quickRead.css'

const SHOWN_MS = 8_000

/**
 * The messages at the bottom of the screen: after a quick toggle the one with the undo (one at a time), and
 * above it the question about saved copies of books marked as read.
 */
export function ReadToast() {
  const message = useReadMessage()
  // Leaving the app's pages (the reader, sign-out) ends the offer: an undo after reading would lose the new place.
  useEffect(() => dismissReadMessage, [])
  return (
    <div className="read-toast" role="status" aria-atomic="false">
      <RemoveReadAsk />
      {message && <Box key={message.id} message={message} />}
    </div>
  )
}

function Box({ message }: { message: ReadMessage }) {
  const { t } = useTranslation()
  const undo = useUndoRead()
  const [hover, setHover] = useState(false)
  const [focus, setFocus] = useState(false)
  const { busy, failed, title, count, read, kind } = message
  useEffect(() => {
    if (hover || focus || busy) return
    const timer = setTimeout(dismissReadMessage, SHOWN_MS)
    return () => clearTimeout(timer)
  }, [hover, focus, busy, failed])
  const text = failed
    ? t(failed === 'undo' ? 'quickRead.undoFailed' : 'quickRead.failed')
    : kind === 'series'
      ? t(read ? 'quickRead.doneSeries' : 'quickRead.doneSeriesUnread', { title, count })
      : t(read ? 'quickRead.done' : 'quickRead.doneUnread', { title })
  return (
    <div
      className="read-toast-box"
      onPointerEnter={(e) => e.pointerType === 'mouse' && setHover(true)}
      onPointerLeave={() => setHover(false)}
      onFocus={() => setFocus(true)}
      onBlur={(e) => !e.currentTarget.contains(e.relatedTarget) && setFocus(false)}
    >
      <span className={failed ? 'read-toast-failed' : undefined}>{text}</span>
      {failed !== 'mark' && (
        <button type="button" className="read-toast-undo" disabled={busy} onClick={() => undo(message)}>
          {t('quickRead.undo')}
        </button>
      )}
      <button type="button" className="read-toast-x" aria-label={t('actions.close')} onClick={dismissReadMessage}>
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" aria-hidden="true">
          <path d="M6 6l12 12M18 6L6 18" />
        </svg>
      </button>
    </div>
  )
}
