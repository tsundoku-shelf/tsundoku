import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError, type MFAStatus, type Passkey } from '../api'
import { useAuth } from '../auth'
import { isCancelled, passkeysAvailable, registerPasskey } from '../passkeys'
import { errorText } from './errors'

/** Account section for passkeys, the authenticator app and recovery codes. */
export default function Security() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const mfa = useQuery({ queryKey: ['mfa'], queryFn: () => api<MFAStatus>('GET', '/auth/mfa') })
  const [codes, setCodes] = useState<string[] | null>(null)
  const refresh = (newCodes?: string[] | null) => {
    qc.invalidateQueries({ queryKey: ['mfa'] })
    qc.invalidateQueries({ queryKey: ['passkeys'] })
    qc.invalidateQueries({ queryKey: ['auth'] })
    if (newCodes?.length) setCodes(newCodes)
  }

  return (
    <section className="card">
      <h2>{t('security.title')}</h2>
      <p className="muted small">{mfa.data && (mfa.data.totp || mfa.data.passkeys > 0) ? t('security.on') : t('security.off')}</p>
      <Passkeys onChange={refresh} />
      <Totp enabled={mfa.data?.totp ?? false} onChange={refresh} />
      {mfa.data && (mfa.data.totp || mfa.data.passkeys > 0) && (
        <Recovery left={mfa.data.recovery_codes_left} onChange={refresh} />
      )}
      <AnimatePresence>{codes && <RecoveryCodes codes={codes} onClose={() => setCodes(null)} />}</AnimatePresence>
    </section>
  )
}

function Passkeys({ onChange }: { onChange: (codes?: string[] | null) => void }) {
  const { t, i18n } = useTranslation()
  const list = useQuery({ queryKey: ['passkeys'], queryFn: () => api<Passkey[]>('GET', '/auth/passkeys') })
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<Passkey | null>(null)
  const fmt = (s: string) => new Date(s.replace(' ', 'T') + 'Z').toLocaleDateString(i18n.language)

  return (
    <div className="subsection">
      <div className="title-row">
        <h3>{t('security.passkeys')}</h3>
        {passkeysAvailable() && <button onClick={() => setAdding(true)}>{t('security.addPasskey')}</button>}
      </div>
      <p className="muted small">{passkeysAvailable() ? t('security.passkeysHint') : t('security.passkeysUnavailable')}</p>
      <ul className="list">
        <AnimatePresence initial={false}>
          {list.data?.map((p) => (
            <motion.li key={p.id} layout exit={{ opacity: 0, height: 0 }}>
              <div>
                <strong>{p.name}</strong>
                {p.synced && <span className="badge">{t('security.synced')}</span>}
                <div className="muted small">
                  {t('security.added', { when: fmt(p.created_at) })}
                  {p.last_used_at && ` · ${t('security.lastUsed', { when: fmt(p.last_used_at) })}`}
                </div>
              </div>
              <button className="danger" onClick={() => setRemoving(p)}>
                {t('actions.remove')}
              </button>
            </motion.li>
          ))}
        </AnimatePresence>
      </ul>
      <AnimatePresence>
        {adding && (
          <AddPasskey
            onClose={() => setAdding(false)}
            onAdded={(codes) => {
              setAdding(false)
              onChange(codes)
            }}
          />
        )}
        {removing && (
          <PasswordDialog
            title={t('security.removePasskey', { name: removing.name })}
            action={t('actions.remove')}
            danger
            run={(pw) => api('DELETE', `/auth/passkeys/${removing.id}`, { current_password: pw })}
            onClose={() => setRemoving(null)}
            onDone={() => {
              setRemoving(null)
              onChange()
            }}
          />
        )}
      </AnimatePresence>
    </div>
  )
}

function AddPasskey({ onClose, onAdded }: { onClose: () => void; onAdded: (codes: string[] | null) => void }) {
  const { t } = useTranslation()
  const [name, setName] = useState(defaultPasskeyName())
  return (
    <PasswordDialog
      title={t('security.addPasskey')}
      action={t('security.createPasskey')}
      extra={
        <label>
          {t('security.passkeyName')}
          <input value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
          <small className="muted">{t('security.passkeyNameHint')}</small>
        </label>
      }
      run={async (pw) => (await registerPasskey(name, pw)).recovery_codes}
      onClose={onClose}
      onDone={onAdded}
    />
  )
}

function defaultPasskeyName() {
  const ua = navigator.userAgent
  if (/iPhone/.test(ua)) return 'iPhone'
  if (/iPad/.test(ua)) return 'iPad'
  if (/Android/.test(ua)) return 'Android'
  if (/Mac OS X/.test(ua)) return 'Mac'
  if (/Windows/.test(ua)) return 'Windows'
  return 'Passkey'
}

function Totp({ enabled, onChange }: { enabled: boolean; onChange: (codes?: string[] | null) => void }) {
  const { t } = useTranslation()
  const [setup, setSetup] = useState<{ qr: string; secret: string } | null>(null)
  const [step, setStep] = useState<'idle' | 'password' | 'disable'>('idle')
  const [code, setCode] = useState('')
  const confirm = useMutation({
    mutationFn: () => api<{ recovery_codes: string[] | null }>('POST', '/auth/totp/confirm', { code }),
    onSuccess: (res) => {
      setSetup(null)
      setCode('')
      onChange(res.recovery_codes)
    },
    onError: () => setCode(''),
  })

  return (
    <div className="subsection">
      <div className="title-row">
        <h3>{t('security.totp')}</h3>
        {enabled ? (
          <button className="danger" onClick={() => setStep('disable')}>
            {t('security.disable')}
          </button>
        ) : (
          !setup && <button onClick={() => setStep('password')}>{t('security.setUp')}</button>
        )}
      </div>
      <p className="muted small">{enabled ? t('security.totpOn') : t('security.totpHint')}</p>
      <AnimatePresence>
        {setup && (
          <motion.form
            className="form totp-setup"
            initial={{ opacity: 0, height: 0 }}
            animate={{ opacity: 1, height: 'auto' }}
            exit={{ opacity: 0, height: 0 }}
            onSubmit={(e: FormEvent) => {
              e.preventDefault()
              confirm.mutate()
            }}
          >
            <img src={setup.qr} alt={t('security.qrAlt')} width={192} height={192} />
            <div className="form">
              <p className="small">{t('security.scan')}</p>
              <code className="secret">{setup.secret.match(/.{1,4}/g)?.join(' ')}</code>
              <label>
                {t('mfa.code')}
                <input
                  className="code"
                  autoComplete="one-time-code"
                  inputMode="numeric"
                  maxLength={7}
                  required
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
                />
              </label>
              {confirm.isError && (
                <p className="error">
                  {confirm.error instanceof ApiError && confirm.error.code === 'invalid_code' ? t('errors.invalidCode') : errorText(t, confirm.error)}
                </p>
              )}
              <div className="buttons">
                <button type="button" onClick={() => setSetup(null)}>
                  {t('actions.cancel')}
                </button>
                <button className="primary" disabled={confirm.isPending}>
                  {t('security.activate')}
                </button>
              </div>
            </div>
          </motion.form>
        )}
        {step === 'password' && (
          <PasswordDialog
            title={t('security.setUpTotp')}
            action={t('actions.continue')}
            run={(pw) => api<{ qr: string; secret: string }>('POST', '/auth/totp', { current_password: pw })}
            onClose={() => setStep('idle')}
            onDone={(res) => {
              setStep('idle')
              setSetup(res)
            }}
          />
        )}
        {step === 'disable' && (
          <PasswordDialog
            title={t('security.disableTotp')}
            action={t('security.disable')}
            danger
            run={(pw) => api('DELETE', '/auth/totp', { current_password: pw })}
            onClose={() => setStep('idle')}
            onDone={() => {
              setStep('idle')
              onChange()
            }}
          />
        )}
      </AnimatePresence>
    </div>
  )
}

function Recovery({ left, onChange }: { left: number; onChange: (codes?: string[] | null) => void }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return (
    <div className="subsection">
      <div className="title-row">
        <h3>{t('security.recovery')}</h3>
        <button onClick={() => setOpen(true)}>{t('security.newCodes')}</button>
      </div>
      <p className={left <= 2 ? 'error small' : 'muted small'}>{t('security.codesLeft', { count: left })}</p>
      <AnimatePresence>
        {open && (
          <PasswordDialog
            title={t('security.newCodes')}
            text={t('security.newCodesHint')}
            action={t('security.createCodes')}
            run={async (pw) => (await api<{ recovery_codes: string[] }>('POST', '/auth/recovery-codes', { current_password: pw })).recovery_codes}
            onClose={() => setOpen(false)}
            onDone={(codes) => {
              setOpen(false)
              onChange(codes)
            }}
          />
        )}
      </AnimatePresence>
    </div>
  )
}

/** Shows new recovery codes once, with copy and download. */
function RecoveryCodes({ codes, onClose }: { codes: string[]; onClose: () => void }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const text = codes.join('\n')
  const download = () => {
    const a = document.createElement('a')
    a.href = URL.createObjectURL(new Blob([`Tsundoku recovery codes\n\n${text}\n`], { type: 'text/plain' }))
    a.download = 'tsundoku-recovery-codes.txt'
    a.click()
    URL.revokeObjectURL(a.href)
  }
  return (
    <Dialog onClose={onClose} title={t('security.codesTitle')}>
      <p className="small">{t('security.codesText')}</p>
      <ol className="codes">
        {codes.map((c) => (
          <li key={c}>
            <code>{c}</code>
          </li>
        ))}
      </ol>
      <div className="buttons">
        <button
          onClick={() =>
            navigator.clipboard.writeText(text).then(() => {
              setCopied(true)
            })
          }
        >
          {copied ? t('actions.copied') : t('actions.copy')}
        </button>
        <button onClick={download}>{t('actions.download')}</button>
        <button className="primary" onClick={onClose}>
          {t('security.codesSaved')}
        </button>
      </div>
    </Dialog>
  )
}

function Dialog({ title, children, onClose }: { title: string; children: ReactNode; onClose: () => void }) {
  return (
    <motion.div className="backdrop" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} onClick={onClose}>
      <motion.div
        className="card dialog"
        role="dialog"
        aria-modal
        aria-label={title}
        initial={{ opacity: 0, y: 30, scale: 0.97 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 20, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 300, damping: 28 }}
        onClick={(e) => e.stopPropagation()}
      >
        <h2>{title}</h2>
        {children}
      </motion.div>
    </motion.div>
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
        className="form"
        onSubmit={(e) => {
          e.preventDefault()
          m.mutate()
        }}
      >
        {props.text && <p className="small">{props.text}</p>}
        {props.extra}
        {hasPassword && (
          <>
            <input type="text" name="username" autoComplete="username" hidden readOnly />
            <label>
              {t('account.currentPassword')}
              <input type="password" autoComplete="current-password" required autoFocus value={pw} onChange={(e) => setPw(e.target.value)} />
            </label>
          </>
        )}
        {err != null && !isCancelled(err) && (
          <p className="error">
            {err instanceof ApiError && err.code === 'wrong_password'
              ? t('errors.currentPasswordWrong')
              : err instanceof ApiError && err.code === 'reauth_required'
                ? t('errors.reauthRequired')
              : err instanceof ApiError && err.code === 'invalid_passkey'
                ? t('errors.passkeyRegister')
                : errorText(t, err)}
          </p>
        )}
        <div className="buttons">
          <button type="button" onClick={props.onClose}>
            {t('actions.cancel')}
          </button>
          <button className={props.danger ? 'danger' : 'primary'} disabled={m.isPending}>
            {props.action}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
