import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError, type Session, type User } from '../api'
import { errorText } from './errors'
import Security from './Security'

export default function Account({ user, minLength }: { user: User; minLength: number }) {
  const { t } = useTranslation()
  return (
    <>
      <h1>{t('account.title')}</h1>
      <p className="muted">
        {user.username} · {t(`roles.${user.role}`)}
      </p>
      <Profile user={user} />
      <Password minLength={minLength} />
      <Security />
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

function Password({ minLength }: { minLength: number }) {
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
      <form className="form" onSubmit={submit}>
        {/* Lets password managers attach the new password to the right account. */}
        <input type="text" name="username" autoComplete="username" hidden readOnly />
        <label>
          {t('account.currentPassword')}
          <input type="password" autoComplete="current-password" required value={f.current} onChange={(e) => setF({ ...f, current: e.target.value })} />
        </label>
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
            {change.error instanceof ApiError && change.error.status === 403 ? t('errors.currentPasswordWrong') : errorText(t, change.error)}
          </p>
        )}
        {change.isSuccess && <p className="ok">{t('account.passwordChanged')}</p>}
        <button className="primary" disabled={change.isPending}>
          {t('account.changePassword')}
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
