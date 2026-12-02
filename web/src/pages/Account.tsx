import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { LanguagePicker } from '../components/LanguagePicker'
import { ThemePicker } from '../components/ThemePicker'
import { api, ApiError, type Identity, type Session, type User } from '../api'
import { errorText } from './errors'
import Security, { PasswordDialog } from './Security'

export default function Account({ user, minLength, sso }: { user: User; minLength: number; sso: string | null }) {
  const { t } = useTranslation()
  return (
    <>
      <h1>{t('account.title')}</h1>
      <p className="muted">
        {user.username} · {t(`roles.${user.role}`)}
      </p>
      <Profile user={user} />
      <ThemePicker user={user} />
      <LanguagePicker />
      <Password minLength={minLength} hasPassword={user.has_password} />
      <Security />
      {sso && <LinkedAccounts provider={sso} />}
      <Sessions />
    </>
  )
}

function Profile({ user }: { user: User }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [name, setName] = useState(user.display_name ?? '')
  const save = useMutation({
    mutationFn: () => api('PATCH', '/auth/me', { display_name: name }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['auth'] }),
  })
  return (
    <section className="card">
      <h2>{t('account.profile')}</h2>
      <form
        className="form row"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        <label>
          {t('fields.displayName')}
          <input value={name} onChange={(e) => setName(e.target.value)} autoComplete="name" />
        </label>
        <button disabled={save.isPending}>{t('actions.save')}</button>
        {save.isSuccess && <span className="ok">{t('actions.saved')}</span>}
      </form>
    </section>
  )
}

function Password({ minLength, hasPassword }: { minLength: number; hasPassword: boolean }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const empty = { current: '', next: '', confirm: '' }
  const [f, setF] = useState(empty)
  const [mismatch, setMismatch] = useState(false)
  const change = useMutation({
    mutationFn: () => api('POST', '/auth/password', { current_password: f.current, new_password: f.next }),
    onSuccess: () => {
      setF(empty)
      qc.invalidateQueries({ queryKey: ['sessions'] })
      qc.invalidateQueries({ queryKey: ['auth'] })
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setMismatch(f.next !== f.confirm)
    if (f.next === f.confirm) change.mutate()
  }
  return (
    <section className="card">
      <h2>{t('account.password')}</h2>
      {!hasPassword && <p className="muted small">{t('account.noPassword')}</p>}
      <form className="form" onSubmit={submit}>
        {/* Lets password managers attach the new password to the right account. */}
        <input type="text" name="username" autoComplete="username" hidden readOnly />
        {hasPassword && (
          <label>
            {t('account.currentPassword')}
            <input type="password" autoComplete="current-password" required value={f.current} onChange={(e) => setF({ ...f, current: e.target.value })} />
          </label>
        )}
        <label>
          {t('account.newPassword')}
          <input type="password" autoComplete="new-password" required minLength={minLength} value={f.next} onChange={(e) => setF({ ...f, next: e.target.value })} />
          <small className="muted">{t('fields.passwordHint', { count: minLength })}</small>
        </label>
        <label>
          {t('fields.confirmPassword')}
          <input type="password" autoComplete="new-password" required value={f.confirm} onChange={(e) => setF({ ...f, confirm: e.target.value })} />
        </label>
        {mismatch && <p className="error">{t('errors.passwordMismatch')}</p>}
        {change.isError && (
          <p className="error">
            {change.error instanceof ApiError && change.error.code === 'reauth_required'
              ? t('errors.reauthRequired')
              : change.error instanceof ApiError && change.error.status === 403
                ? t('errors.currentPasswordWrong')
                : errorText(t, change.error)}
          </p>
        )}
        {change.isSuccess && <p className="ok">{t('account.passwordChanged')}</p>}
        <button className="primary" disabled={change.isPending}>
          {hasPassword ? t('account.changePassword') : t('account.setPassword')}
        </button>
      </form>
    </section>
  )
}

function Sessions() {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const sessions = useQuery({ queryKey: ['sessions'], queryFn: () => api<Session[]>('GET', '/auth/sessions') })
  const refresh = () => qc.invalidateQueries({ queryKey: ['sessions'] })
  const revoke = useMutation({ mutationFn: (id: number) => api('DELETE', `/auth/sessions/${id}`), onSuccess: refresh })
  const revokeOthers = useMutation({ mutationFn: () => api('DELETE', '/auth/sessions'), onSuccess: refresh })
  const fmt = (s: string) => new Date(s).toLocaleString(i18n.language)
  const others = sessions.data?.filter((s) => !s.current).length ?? 0

  return (
    <section className="card">
      <h2>{t('account.sessions')}</h2>
      <ul className="list">
        <AnimatePresence initial={false}>
          {sessions.data?.map((s) => (
            <motion.li key={s.id} layout exit={{ opacity: 0, height: 0 }}>
              <div>
                <strong>{describeAgent(s.user_agent) || t('account.unknownDevice')}</strong>
                {s.current && <span className="badge">{t('account.thisDevice')}</span>}
                <div className="muted small">
                  {s.ip} · {t('account.lastSeen', { when: fmt(s.last_seen_at) })}
                </div>
              </div>
              {!s.current && (
                <button onClick={() => revoke.mutate(s.id)} disabled={revoke.isPending}>
                  {t('account.revoke')}
                </button>
              )}
            </motion.li>
          ))}
        </AnimatePresence>
      </ul>
      {others > 0 && (
        <button onClick={() => revokeOthers.mutate()} disabled={revokeOthers.isPending}>
          {t('account.revokeOthers')}
        </button>
      )}
    </section>
  )
}

/** A short "Browser on OS" label from a user agent string. */
function describeAgent(ua: string): string {
  const browser = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : ''
  const os = /Android/.test(ua) ? 'Android' : /iPhone|iPad/.test(ua) ? 'iOS' : /Mac OS X/.test(ua) ? 'macOS' : /Windows/.test(ua) ? 'Windows' : /Linux/.test(ua) ? 'Linux' : ''
  if (browser && os) return `${browser} · ${os}`
  return browser || os || ua.slice(0, 60)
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

  return (
    <section className="card">
      <div className="title-row">
        <h2>{t('sso.linked', { provider })}</h2>
        <button onClick={() => setDialog('link')}>{t('sso.link', { provider })}</button>
      </div>
      <p className="muted small">{t('sso.linkedHint', { provider })}</p>
      {linked && <p className="ok">{t('sso.linkedOk')}</p>}
      {ssoError && <p className="error">{t(`sso.errors.${ssoError}`, { defaultValue: t('sso.errors.server'), provider })}</p>}
      <ul className="list">
        {list.data?.map((i) => (
          <li key={i.id}>
            <div>
              <strong>{i.email ?? provider}</strong>
              <div className="muted small">
                {t('security.added', { when: fmt(i.created_at) })}
                {i.last_login_at && ` · ${t('security.lastUsed', { when: fmt(i.last_login_at) })}`}
              </div>
            </div>
            <button className="danger" onClick={() => setDialog(i)}>
              {t('sso.unlink')}
            </button>
          </li>
        ))}
      </ul>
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
