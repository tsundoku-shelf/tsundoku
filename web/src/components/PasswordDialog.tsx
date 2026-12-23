import { useMutation } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../api/client'
import { useAuth } from '../auth'
import { isCancelled } from '../api/passkeys'
import { errorText } from '../lib/errors'
import { StatusNote } from './StatusNote'
import { useModal } from './useModal'
import '../pages/account.css'
import '../pages/auth.css'

export function Dialog({ title, children, onClose }: { title: string; children: ReactNode; onClose: () => void }) {
  const root = useRef<HTMLDivElement>(null)
  useModal(root, onClose)
  // In the body, so the transformed page transition above cannot become the containing block.
  return createPortal(
    <motion.div className="ac-dim" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <motion.div
        ref={root}
        className="ac-dialog ac"
        role="dialog"
        aria-modal="true"
        aria-label={title}
        tabIndex={-1}
        initial={{ opacity: 0, y: 30, scale: 0.97 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 20, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 300, damping: 28 }}
      >
        <h2>{title}</h2>
        {children}
      </motion.div>
    </motion.div>,
    document.body,
  )
}

/**
 * Asks for the current password before a change to sign-in methods, then runs it. Accounts from
 * single sign-on have no password; for them a recent sign-in counts instead.
 */
export function PasswordDialog<T>(props: {
  title: string
  text?: string
  action: string
  danger?: boolean
  extra?: ReactNode
  run: (password: string) => Promise<T>
  onClose: () => void
  onDone: (result: T) => void
}) {
  const { t } = useTranslation()
  const hasPassword = useAuth().data?.user?.has_password ?? true
  const [pw, setPw] = useState('')
  const m = useMutation({ mutationFn: () => props.run(pw), onSuccess: props.onDone })
  const err = m.error
  return (
    <Dialog title={props.title} onClose={props.onClose}>
      <form
        className="ac-dform"
        onSubmit={(e) => {
          e.preventDefault()
          m.mutate()
        }}
      >
        {props.text && <p className="ac-note">{props.text}</p>}
        {props.extra}
        {hasPassword && (
          <>
            <input type="text" name="username" autoComplete="username" hidden readOnly />
            <label className="au-field">
              {t('account.currentPassword')}
              <input className="au-input" type="password" autoComplete="current-password" required autoFocus value={pw} onChange={(e) => setPw(e.target.value)} />
            </label>
          </>
        )}
        {err != null && !isCancelled(err) && (
          <StatusNote kind="error">
            {err instanceof ApiError && err.code === 'wrong_password'
              ? t('errors.currentPasswordWrong')
              : err instanceof ApiError && err.code === 'reauth_required'
                ? t('errors.reauthRequired')
              : err instanceof ApiError && err.code === 'invalid_passkey'
                ? t('errors.passkeyRegister')
                : errorText(t, err)}
          </StatusNote>
        )}
        <div className="ac-dialog-foot">
          <button type="button" className="ac-btn" onClick={props.onClose}>
            {t('actions.cancel')}
          </button>
          <button className={`ac-btn ${props.danger ? 'danger' : 'primary'}`} disabled={m.isPending}>
            {props.action}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
