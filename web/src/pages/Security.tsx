import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useRef, useState, type FormEvent, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { api, ApiError, type Identity, type MFAStatus, type Passkey } from '../api'
import { useAuth } from '../auth'
import { KeyIcon, LinkIcon, ListIcon, PhoneIcon, ShieldAlertIcon, ShieldIcon } from '../components/icons'
import { useModal } from '../components/useModal'
import { isCancelled, passkeysAvailable, registerPasskey } from '../passkeys'
import { errorText } from './errors'
import './account.css'
import './auth.css'

/** Account section for passkeys, the authenticator app, recovery codes and linked sign-on accounts. */
export default function Security({ sso }: { sso: string | null }) {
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
  const protectedNow = !!mfa.data && (mfa.data.totp || mfa.data.passkeys > 0)

  return (
    <>
      <section className="ac-card">
        <div className="ac-card-head">
          <h2>{t('security.title')}</h2>
          <p>{t('security.hint')}</p>
        </div>
        {mfa.data && (
          <div className={`ac-banner${protectedNow ? '' : ' warn'}`} role="status">
            {protectedNow ? <ShieldIcon size={26} /> : <ShieldAlertIcon size={26} />}
            <div>
              <b>{protectedNow ? t('security.protectedTitle') : t('security.unprotectedTitle')}</b>
              {protectedNow ? t('security.on') : t('security.off')}
            </div>
          </div>
        )}
        <Passkeys onChange={refresh} />
        <Totp enabled={mfa.data?.totp ?? false} onChange={refresh} />
        {protectedNow && mfa.data && <Recovery left={mfa.data.recovery_codes_left} onChange={refresh} />}
        <AnimatePresence>{codes && <RecoveryCodes codes={codes} onClose={() => setCodes(null)} />}</AnimatePresence>
      </section>
      {sso && <LinkedAccounts provider={sso} />}
    </>
  )
}

function Passkeys({ onChange }: { onChange: (codes?: string[] | null) => void }) {
  const { t, i18n } = useTranslation()
  const list = useQuery({ queryKey: ['passkeys'], queryFn: () => api<Passkey[]>('GET', '/auth/passkeys') })
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<Passkey | null>(null)
  const fmt = (s: string) => new Date(s.replace(' ', 'T') + 'Z').toLocaleDateString(i18n.language)
  const count = list.data?.length ?? 0

  return (
    <div className="ac-row ic top">
      <span className="ac-ic">
        <KeyIcon size={20} />
      </span>
      <div className="ac-row-text">
        <span className="ac-row-title">
          {t('security.passkeys')}
          {list.data && <span className={`ac-status ${count > 0 ? 'on' : 'off'}`}>{count > 0 ? t('security.passkeyCount', { count }) : t('security.notSetUp')}</span>}
        </span>
        <span className="ac-row-hint">{passkeysAvailable() ? t('security.passkeysHint') : t('security.passkeysUnavailable')}</span>
      </div>
      <div className="ac-actions">
        {passkeysAvailable() && (
          <button type="button" className="ac-btn" onClick={() => setAdding(true)}>
            {t('security.add')}
          </button>
        )}
      </div>
      {count > 0 && (
        <div className="ac-sub">
          <AnimatePresence initial={false}>
            {list.data?.map((p) => (
              <motion.div key={p.id} className="ac-sub-item" layout exit={{ opacity: 0, height: 0 }}>
                <div>
                  <div className="ac-sub-name">
                    {p.name}
                    {p.synced && <span className="ac-status here">{t('security.synced')}</span>}
                  </div>
                  <div className="ac-sub-meta">
                    {t('security.added', { when: fmt(p.created_at) })}
                    {p.last_used_at && ` · ${t('security.lastUsed', { when: fmt(p.last_used_at) })}`}
                  </div>
                </div>
                <button type="button" className="ac-link danger" onClick={() => setRemoving(p)}>
                  {t('actions.remove')}
                </button>
              </motion.div>
            ))}
          </AnimatePresence>
        </div>
      )}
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
        <label className="au-field">
          {t('security.passkeyName')}
          <input className="au-input" value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
          <span className="au-hint">{t('security.passkeyNameHint')}</span>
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
    <div className="ac-row ic">
      <span className="ac-ic">
        <PhoneIcon size={20} />
      </span>
      <div className="ac-row-text">
        <span className="ac-row-title">
          {t('security.totp')}
          <span className={`ac-status ${enabled ? 'on' : 'off'}`}>{enabled ? t('security.statusOn') : t('security.notSetUp')}</span>
        </span>
        <span className="ac-row-hint">{enabled ? t('security.totpOn') : t('security.totpHint')}</span>
      </div>
      <div className="ac-actions">
        {enabled ? (
          <button type="button" className="ac-btn" onClick={() => setStep('disable')}>
            {t('security.disable')}
          </button>
        ) : (
          !setup && (
            <button type="button" className="ac-btn" onClick={() => setStep('password')}>
              {t('security.setUp')}
            </button>
          )
        )}
      </div>
      <AnimatePresence>
        {setup && (
          <motion.form
            className="ac-setup"
            initial={{ opacity: 0, height: 0 }}
            animate={{ opacity: 1, height: 'auto' }}
            exit={{ opacity: 0, height: 0 }}
            onSubmit={(e: FormEvent) => {
              e.preventDefault()
              confirm.mutate()
            }}
          >
            <img src={setup.qr} alt={t('security.qrAlt')} width={192} height={192} />
            <div className="ac-setup-body">
              <p className="small">{t('security.scan')}</p>
              <code className="secret">{setup.secret.match(/.{1,4}/g)?.join(' ')}</code>
              <label className="au-field">
                {t('mfa.code')}
                <input
                  className="au-input center"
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
              <div className="ac-form-foot">
                <button type="button" className="ac-btn" onClick={() => setSetup(null)}>
                  {t('actions.cancel')}
                </button>
                <button className="ac-btn primary" disabled={confirm.isPending}>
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
    <div className="ac-row ic">
      <span className="ac-ic">
        <ListIcon size={20} />
      </span>
      <div className="ac-row-text">
        <span className="ac-row-title">{t('security.recovery')}</span>
        <span className={`ac-row-hint${left <= 2 ? ' warn' : ''}`}>
          {t('security.codesLeft', { count: left })} {t('security.recoveryHint')}
        </span>
      </div>
      <div className="ac-actions">
        <button type="button" className="ac-btn" onClick={() => setOpen(true)}>
          {t('security.renew')}
        </button>
      </div>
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
      <div className="ac-dialog-foot">
        <button
          type="button"
          className="ac-btn"
          onClick={() =>
            navigator.clipboard.writeText(text).then(() => {
              setCopied(true)
            })
          }
        >
          {copied ? t('actions.copied') : t('actions.copy')}
        </button>
        <button type="button" className="ac-btn" onClick={download}>
          {t('actions.download')}
        </button>
        <button type="button" className="ac-btn primary" onClick={onClose}>
          {t('security.codesSaved')}
        </button>
      </div>
    </Dialog>
  )
}

function Dialog({ title, children, onClose }: { title: string; children: ReactNode; onClose: () => void }) {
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

/** Accounts at the single sign-on provider linked to this user. */
function LinkedAccounts({ provider }: { provider: string }) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const list = useQuery({ queryKey: ['identities'], queryFn: () => api<Identity[]>('GET', '/auth/identities') })
  const [dialog, setDialog] = useState<'link' | Identity | null>(null)
  const params = new URLSearchParams(window.location.search)
  const linked = params.get('sso') === 'linked'
  const ssoError = params.get('sso_error')
  const fmt = (s: string) => new Date(s.replace(' ', 'T') + 'Z').toLocaleDateString(i18n.language)
  const count = list.data?.length ?? 0

  return (
    <section className="ac-card">
      <div className="ac-card-head">
        <h2>{t('sso.title')}</h2>
        <p>{t('sso.linkedHint', { provider })}</p>
      </div>
      {linked && <p className="ok ac-msg">{t('sso.linkedOk')}</p>}
      {ssoError && <p className="error ac-msg">{t(`sso.errors.${ssoError}`, { defaultValue: t('sso.errors.server'), provider })}</p>}
      <div className="ac-row ic top">
        <span className="ac-ic">
          <LinkIcon size={20} />
        </span>
        <div className="ac-row-text">
          <span className="ac-row-title">{provider}</span>
          <span className="ac-row-hint">{list.data && count === 0 ? t('sso.notLinked') : t('sso.linkedCount', { count })}</span>
        </div>
        <div className="ac-actions">
          <button type="button" className="ac-btn" onClick={() => setDialog('link')}>
            {t('sso.linkShort')}
          </button>
        </div>
        {count > 0 && (
          <div className="ac-sub">
            {list.data?.map((i) => (
              <div key={i.id} className="ac-sub-item">
                <div>
                  <div className="ac-sub-name">{i.email ?? provider}</div>
                  <div className="ac-sub-meta">
                    {t('security.added', { when: fmt(i.created_at) })}
                    {i.last_login_at && ` · ${t('security.lastUsed', { when: fmt(i.last_login_at) })}`}
                  </div>
                </div>
                <button type="button" className="ac-link danger" onClick={() => setDialog(i)}>
                  {t('sso.unlink')}
                </button>
              </div>
            ))}
          </div>
        )}
      </div>
      <AnimatePresence>
        {dialog === 'link' && (
          <PasswordDialog
            title={t('sso.link', { provider })}
            text={t('sso.linkText', { provider })}
            action={t('actions.continue')}
            run={(pw) => api<{ url: string }>('POST', '/auth/oidc/link', { current_password: pw })}
            onClose={() => setDialog(null)}
            onDone={(res) => window.location.assign(res.url)}
          />
        )}
        {dialog && dialog !== 'link' && (
          <PasswordDialog
            title={t('sso.unlinkTitle', { provider })}
            action={t('sso.unlink')}
            danger
            run={(pw) => api('DELETE', `/auth/identities/${dialog.id}`, { current_password: pw })}
            onClose={() => setDialog(null)}
            onDone={() => {
              setDialog(null)
              qc.invalidateQueries({ queryKey: ['identities'] })
              qc.invalidateQueries({ queryKey: ['auth'] })
            }}
          />
        )}
      </AnimatePresence>
    </section>
  )
}
