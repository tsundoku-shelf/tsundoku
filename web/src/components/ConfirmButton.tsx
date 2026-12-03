import { useState } from 'react'
import { useTranslation } from 'react-i18next'

/** A destructive button that asks again in place instead of opening a browser dialog. */
export function ConfirmButton({ label, question, onConfirm, disabled }: { label: string; question: string; onConfirm: () => void; disabled?: boolean }) {
  const { t } = useTranslation()
  const [asking, setAsking] = useState(false)
  if (!asking) {
    return (
      <button type="button" className="btn danger" disabled={disabled} onClick={() => setAsking(true)}>
        {label}
      </button>
    )
  }
  return (
    <div className="confirm" role="alertdialog" aria-label={question}>
      <span className="confirm-q">{question}</span>
      <button type="button" className="btn primary danger" disabled={disabled} onClick={onConfirm} autoFocus>
        {label}
      </button>
      <button type="button" className="btn" onClick={() => setAsking(false)}>
        {t('actions.cancel')}
      </button>
    </div>
  )
}
