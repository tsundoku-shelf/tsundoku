import { useTranslation } from 'react-i18next'
import { answerRemoveRead, useAskedBooks } from '../offline/removeRead'
import { useOffline } from '../offline/store'

/** "Remove it from this device too?" after marking saved books as read. Stays until it is answered. */
export function RemoveReadAsk() {
  const { t } = useTranslation()
  const ids = useAskedBooks()
  const { books } = useOffline()
  const asked = books?.filter((b) => ids.includes(b.bookId)) ?? []
  if (asked.length === 0) return null
  return (
    <div className="read-toast-box read-toast-ask">
      <span>{t('offline.removeRead.ask', { count: asked.length, title: asked[0].title })}</span>
      <div className="read-toast-actions">
        <button type="button" className="read-toast-undo" onClick={() => void answerRemoveRead(true)}>
          {t('offline.removeRead.remove')}
        </button>
        <button type="button" className="read-toast-undo" onClick={() => void answerRemoveRead(false)}>
          {t('offline.removeRead.keep')}
        </button>
      </div>
    </div>
  )
}
