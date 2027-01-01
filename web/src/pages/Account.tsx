import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useState, type CSSProperties, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { api, ApiError } from '../api/client'
import type { Session, User } from '../api/account'
import { Avatar } from '../components/Avatar'
import { AvatarPicker } from '../components/AvatarPicker'
import { DevicesIcon, LaptopIcon, LogoutIcon, PasswordIcon, PencilIcon, PhoneIcon, ShieldIcon, TickIcon, UserIcon } from '../components/icons'
import { LanguagePicker } from '../components/LanguagePicker'
import { ShelfPrefs } from '../components/ShelfPrefs'
import { isAndroidApp } from '../pwa/install'
import { isAndroidViewApp, isLegacyAndroidApp } from '../pwa/userAgent'
import { appActionUrl } from '../themes/appBar'
import { ThemePicker } from '../components/ThemePicker'
import { PasswordInput, StrengthMeter } from './AuthLayout'
import { MiniShelf } from './AuthScene'
import { errorText } from '../lib/errors'
import AppPasswords from './AppPasswords'
import Security from './Security'
import './auth.css'
import './account.css'

// spine: the theme's --spine-N-* colour pair, h: height of the book on phones.
const SECTIONS = [
  { id: 'profile', icon: <UserIcon />, spine: 3, h: 146 },
  { id: 'password', icon: <PasswordIcon />, spine: 1, h: 152 },
  { id: 'security', icon: <ShieldIcon />, spine: 4, h: 160 },
  { id: 'devices', icon: <DevicesIcon />, spine: 5, h: 144 },
  { id: 'app', icon: <PhoneIcon />, spine: 6, h: 134 },
] as const
type Section = (typeof SECTIONS)[number]['id']

export default function Account({ user, minLength, sso }: { user: User; minLength: number; sso: string | null }) {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const [picking, setPicking] = useState(false)
  // The section lives in the URL (?section=), so a reload or the back button keeps it. Returning
  // from single sign-on linking (?sso=...) lands on the security section.
  const asked = params.get('section')
  const sections = SECTIONS.filter((s) => s.id !== 'app' || isAndroidApp())
  const section: Section = sections.find((s) => s.id === asked)?.id ?? (params.has('sso') || params.has('sso_error') ? 'security' : 'profile')
  const go = (id: Section) => setParams({ section: id })
  const name = user.display_name || user.username

  return (
    <div className="ac ac-page">
      <section className="ac-hero">
        <div className="ac-id">
          <div className="ac-avwrap">
            <Avatar user={user} size={76} className="ac-hero-av" />
            <button type="button" className="ac-avedit" aria-label={t('avatar.change')} onClick={() => setPicking(true)}>
              <PencilIcon />
            </button>
          </div>
          <div className="ac-idtext">
            <h1 className="ac-name">{name}</h1>
            <div className="ac-meta">
              <span>@{user.username}</span>
              <span className="ac-pill">{t(`roles.${user.role}`)}</span>
            </div>
          </div>
        </div>
        <div className="ac-hshelf">
          <MiniShelf />
          {/* Phones: the books on this shelf are the section tabs. */}
          <nav className="ac-books" aria-label={t('account.sections')}>
            <div className="ac-bookrow">
              {sections.map((s, i) => (
                <button
                  key={s.id}
                  type="button"
                  className={`ac-book${section === s.id ? ' on' : ''}`}
                  aria-current={section === s.id ? 'page' : undefined}
                  aria-label={s.id === 'app' ? t('account.section.app') : undefined}
                  style={{ '--h': `${s.h}px`, '--ribbon-bg': `var(--account-ribbon-${s.spine}, var(--account-ribbon))`, background: `var(--spine-${s.spine}-bg)`, color: `var(--spine-${s.spine}-fg)`, animationDelay: `${200 + i * 110}ms` } as CSSProperties}
                  onClick={() => go(s.id)}
                >
                  <span className="ac-book-label">{s.id === 'app' ? t('account.sectionShort.app') : t(`account.section.${s.id}`)}</span>
                  {s.icon}
                  <span className="ac-book-ribbon" aria-hidden="true" />
                </button>
              ))}
              <span className="ac-lean" style={{ animationDelay: `${200 + sections.length * 110}ms` }} aria-hidden="true" />
            </div>
            <div className="au-board" />
          </nav>
        </div>
      </section>

      <div className="ac-grid">
        <nav className="ac-side" aria-label={t('account.sections')}>
          {sections.map((s) => (
            <button key={s.id} type="button" className={`ac-tab${section === s.id ? ' on' : ''}`} aria-current={section === s.id ? 'page' : undefined} onClick={() => go(s.id)}>
              {s.icon}
              {t(`account.section.${s.id}`)}
            </button>
          ))}
        </nav>
        <div className="ac-pane" key={section}>
          {section === 'profile' && (
            <>
              <Profile user={user} onPick={() => setPicking(true)} />
              <ThemePicker user={user} />
              <ShelfPrefs user={user} />
              <LanguagePicker />
            </>
          )}
          {section === 'password' && <Password minLength={minLength} hasPassword={user.has_password} />}
          {section === 'security' && <Security sso={sso} />}
          {section === 'devices' && (
            <>
              <Sessions />
              <AppPasswords username={user.username} />
            </>
          )}
          {section === 'app' && <AndroidApp />}
        </div>
      </div>
      <AnimatePresence>{picking && <AvatarPicker user={user} onClose={() => setPicking(false)} />}</AnimatePresence>
    </div>
  )
}

function Card({ title, hint, children }: { title: string; hint?: string; children: ReactNode }) {
  return (
    <section className="ac-card">
      <div className="ac-card-head">
        <h2>{title}</h2>
        {hint && <p>{hint}</p>}
      </div>
      {children}
    </section>
  )
}

function AndroidApp() {
  const { t } = useTranslation()
  const open = (action: 'server' | 'update') => () => {
    window.location.href = appActionUrl(action)
  }
  return (
    <Card title={t('account.app.title')} hint={t('account.app.hint')}>
      <div className="ac-row">
        <div className="ac-actions">
          <button type="button" className="ac-btn" onClick={open('server')}>
            {t('account.app.server')}
          </button>
          <button type="button" className="ac-btn" onClick={open('update')}>
            {t('account.app.update')}
          </button>
        </div>
      </div>
    </Card>
  )
}

function Profile({ user, onPick }: { user: User; onPick: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [name, setName] = useState(user.display_name ?? '')
  const save = useMutation({
    mutationFn: () => api('PATCH', '/auth/me', { display_name: name }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['auth'] }),
  })
  return (
    <Card title={t('account.profile')} hint={t('account.profileHint')}>
      <div className="ac-row ic">
        <Avatar user={user} size={44} />
        <div className="ac-row-text">
          <span className="ac-row-title">{t('avatar.label')}</span>
          <span className="ac-row-hint">{t('avatar.hint')}</span>
        </div>
        <div className="ac-actions">
          <button type="button" className="ac-btn" onClick={onPick}>
            {t('avatar.change')}
          </button>
        </div>
      </div>
      <form
        className="ac-row"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        <div className="au-field ac-wide">
          <label htmlFor="ac-display-name">{t('fields.displayName')}</label>
          <span className="ac-inline">
            <input
              id="ac-display-name"
              className="au-input"
              value={name}
              autoComplete="name"
              maxLength={128}
              onChange={(e) => {
                setName(e.target.value)
                save.reset()
              }}
            />
            <button className="ac-btn primary tall" disabled={save.isPending}>
              {t('actions.save')}
            </button>
          </span>
          {save.isSuccess && (
            <span className="ac-saved" role="status">
              <TickIcon />
              {t('actions.saved')}
            </span>
          )}
          {save.isError && <span className="error">{errorText(t, save.error)}</span>}
        </div>
      </form>
      <div className="ac-row">
        <div className="ac-row-text">
          <span className="ac-row-title">{t('fields.username')}</span>
          <span className="ac-row-hint">{t('account.usernameHint', { username: user.username })}</span>
        </div>
        <span className="ac-pill">{t(`roles.${user.role}`)}</span>
      </div>
    </Card>
  )
}

function Password({ minLength, hasPassword }: { minLength: number; hasPassword: boolean }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const empty = { current: '', next: '', confirm: '' }
  const [f, setF] = useState(empty)
  const [mismatch, setMismatch] = useState(false)
  const [shown, setShown] = useState(false)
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
    <Card title={t('account.password')} hint={t('account.passwordHint')}>
      {!hasPassword && <p className="ac-note">{t('account.noPassword')}</p>}
      <form className="ac-form" onSubmit={submit}>
        {/* Lets password managers attach the new password to the right account. */}
        <input type="text" name="username" autoComplete="username" hidden readOnly />
        {hasPassword && (
          <label className="au-field">
            {t('account.currentPassword')}
            <PasswordInput shown={shown} onToggle={() => setShown(!shown)} autoComplete="current-password" required value={f.current} onChange={(e) => setF({ ...f, current: e.target.value })} />
          </label>
        )}
        <label className="au-field">
          {t('account.newPassword')}
          <PasswordInput shown={shown} onToggle={() => setShown(!shown)} autoComplete="new-password" required minLength={minLength} value={f.next} onChange={(e) => setF({ ...f, next: e.target.value })} />
          <StrengthMeter password={f.next} minLength={minLength} />
          <span className="au-hint">{t('fields.passwordHint', { count: minLength })}</span>
        </label>
        <label className="au-field">
          {t('fields.confirmPassword')}
          <input className="au-input" type={shown ? 'text' : 'password'} autoComplete="new-password" required value={f.confirm} onChange={(e) => setF({ ...f, confirm: e.target.value })} />
          {f.confirm && f.confirm === f.next && (
            <span className="au-match">
              <TickIcon />
              {t('setup.matches')}
            </span>
          )}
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
        <div className="ac-form-foot">
          <button className="ac-btn primary" disabled={change.isPending}>
            {hasPassword ? t('account.changePassword') : t('account.setPassword')}
          </button>
        </div>
      </form>
    </Card>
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
    <Card title={t('account.sessions')} hint={t('account.sessionsHint')}>
      <AnimatePresence initial={false}>
        {sessions.data?.map((s) => (
          <motion.div key={s.id} className="ac-row ic" layout exit={{ opacity: 0, height: 0 }}>
            <span className="ac-ic">{isPhone(s.user_agent) ? <PhoneIcon size={20} /> : <LaptopIcon size={20} />}</span>
            <div className="ac-row-text">
              <span className="ac-row-title">
                {describeAgent(s.user_agent) || t('account.unknownDevice')}
                {s.current && <span className="ac-status here">{t('account.thisDevice')}</span>}
              </span>
              <span className="ac-row-hint">{s.current ? `${s.ip} · ${t('account.activeNow')}` : `${s.ip} · ${t('account.lastSeen', { when: fmt(s.last_seen_at) })}`}</span>
            </div>
            <div className="ac-actions">
              {!s.current && (
                <button type="button" className="ac-link" onClick={() => revoke.mutate(s.id)} disabled={revoke.isPending}>
                  {t('account.revoke')}
                </button>
              )}
            </div>
          </motion.div>
        ))}
      </AnimatePresence>
      {others > 0 && (
        <div className="ac-row">
          <span className="ac-row-hint">{t('account.revokeOthersHint')}</span>
          <div className="ac-actions">
            <button type="button" className="ac-btn" onClick={() => revokeOthers.mutate()} disabled={revokeOthers.isPending}>
              <LogoutIcon size={16} />
              {t('account.revokeOthers')}
            </button>
          </div>
        </div>
      )}
    </Card>
  )
}

const isPhone = (ua: string) => /Mobi|Android|iPhone|iPad/.test(ua)

/** A short "Browser on OS" label from a user agent string. */
function describeAgent(ua: string): string {
  const browser = isLegacyAndroidApp(ua) ? 'Tsundoku Legacy' : isAndroidViewApp(ua) ? 'Tsundoku' : /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : ''
  const os = /Android/.test(ua) ? 'Android' : /iPhone|iPad/.test(ua) ? 'iOS' : /Mac OS X/.test(ua) ? 'macOS' : /Windows/.test(ua) ? 'Windows' : /Linux/.test(ua) ? 'Linux' : ''
  if (browser && os) return `${browser} · ${os}`
  return browser || os || ua.slice(0, 60)
}
