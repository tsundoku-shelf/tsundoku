import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence } from 'motion/react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { Role, User } from '../api/account'
import type { Library } from '../api/libraries'
import { Avatar } from '../components/Avatar'
import { PasswordDialog } from '../components/PasswordDialog'
import { PencilIcon } from '../components/icons'
import { Sheet } from '../components/Sheet'
import { StatusNote } from '../components/StatusNote'
import { errorText } from '../lib/errors'
import { segStyle } from '../components/seg'

type Draft = {
  username: string
  display_name: string
  password: string
  role: Role
  disabled: boolean
  auto_approve_requests: boolean
  max_age_rating: number | null
  allow_unrated: boolean
  library_ids: number[]
}

const blank: Draft = {
  username: '',
  display_name: '',
  password: '',
  role: 'reader',
  disabled: false,
  auto_approve_requests: false,
  max_age_rating: null,
  allow_unrated: false,
  library_ids: [],
}

/** Admin page: create, edit, disable and delete accounts. */
export default function Users({ me, minLength }: { me: User; minLength: number }) {
  const { t } = useTranslation()
  const users = useQuery({ queryKey: ['users'], queryFn: () => api<User[]>('GET', '/users') })
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  const [editing, setEditing] = useState<User | 'new' | null>(null)
  const disabled = users.data?.filter((u) => u.disabled).length ?? 0

  return (
    <div className="admin-page wide">
      <div className="page-head">
        <div className="page-head-text">
          <h1 className="page-title">{t('users.title')}</h1>
          {users.data && <span className="page-meta">{t('users.summary', { count: users.data.length, disabled })}</span>}
        </div>
        <div className="page-actions">
          <button type="button" className="btn primary" onClick={() => setEditing('new')}>
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M12 5v14M5 12h14" />
            </svg>
            {t('users.add')}
          </button>
        </div>
      </div>
      {users.isError && <StatusNote kind="error">{t('errors.network')}</StatusNote>}
      <section className="card" aria-label={t('users.title')}>
        <div className="user-head" aria-hidden="true">
          <span>{t('fields.username')}</span>
          <span>{t('fields.role')}</span>
          <span>{t('users.lastLogin')}</span>
          <span>{t('users.action')}</span>
        </div>
        {users.data?.map((u) => (
          <div key={u.id} className="row user">
            <Avatar user={u} size={44} className={u.disabled ? 'dim' : ''} />
            <div className={`row-text${u.disabled ? ' dim' : ''}`}>
              <span className="row-title">
                {u.display_name || u.username}
                {u.disabled && <span className="chip warn">{t('users.disabled')}</span>}
                {u.mfa_enabled && <span className="chip">{t('users.mfa')}</span>}
                {u.sso && <span className="chip">SSO</span>}
              </span>
              <span className="row-hint">@{u.username}</span>
            </div>
            <span className="user-role">
              <span className={`chip${u.role === 'admin' ? ' accent' : ''}`}>{t(`roles.${u.role}`)}</span>
            </span>
            <span className="row-hint user-last">{u.last_login_at ? new Date(u.last_login_at.replace(' ', 'T') + 'Z').toLocaleString() : '–'}</span>
            <div className="row-actions">
              <button type="button" className="btn wide" onClick={() => setEditing(u)} aria-label={`${t('actions.edit')}: ${u.username}`}>
                <PencilIcon />
                {t('actions.edit')}
              </button>
            </div>
          </div>
        ))}
      </section>
      {editing && (
        <UserSheet
          key={editing === 'new' ? 'new' : editing.id}
          user={editing === 'new' ? null : editing}
          me={me}
          libraries={libs.data ?? []}
          minLength={minLength}
          onClose={() => setEditing(null)}
        />
      )}
    </div>
  )
}

function UserSheet(props: {
  user: User | null
  me: User
  libraries: Library[]
  minLength: number
  onClose: () => void
}) {
  const { user, me, libraries, minLength, onClose } = props
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [d, setD] = useState<Draft>(user ? { ...blank, ...user, display_name: user.display_name ?? '', password: '' } : blank)
  const [newPassword, setNewPassword] = useState('')
  const [resetDone, setResetDone] = useState(false)
  const done = () => {
    qc.invalidateQueries({ queryKey: ['users'] })
    qc.invalidateQueries({ queryKey: ['auth'] })
    onClose()
  }
  // The action waiting for the admin's own password; the dialog runs it and shows its errors.
  const [confirming, setConfirming] = useState<'save' | 'reset' | 'mfa' | null>(null)
  const save = (pw: string) => {
    const { password, ...rest } = d
    return user ? api('PUT', `/users/${user.id}`, { ...rest, current_password: pw }) : api('POST', '/users', { ...rest, password, current_password: pw })
  }
  // Only a role change needs the password; other edits go straight through.
  const saveDirect = useMutation({ mutationFn: () => save(''), onSuccess: done })
  const remove = useMutation({ mutationFn: () => api('DELETE', `/users/${user!.id}`), onSuccess: done })
  const self = user?.id === me.id

  const toggleLib = (id: number) =>
    setD({ ...d, library_ids: d.library_ids.includes(id) ? d.library_ids.filter((x) => x !== id) : [...d.library_ids, id] })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!user || d.role !== user.role) setConfirming('save')
    else saveDirect.mutate()
  }

  return (
    <>
      <Sheet
        open
        title={user ? user.username : t('users.add')}
        subtitle={user?.display_name ?? undefined}
        onClose={onClose}
        footer={
          <>
            <button type="button" className="btn" onClick={onClose}>
              {t('actions.cancel')}
            </button>
            <button type="submit" form="user-form" className="btn primary" disabled={saveDirect.isPending}>
              {t('actions.save')}
            </button>
          </>
        }
      >
        <form id="user-form" className="form user-form" onSubmit={submit}>
          <section className="sheet-sec">
            <label>
              {t('fields.username')}
              <input required autoCapitalize="none" autoComplete="off" value={d.username} onChange={(e) => setD({ ...d, username: e.target.value })} />
            </label>
            <label>
              {t('fields.displayName')}
              <input value={d.display_name} onChange={(e) => setD({ ...d, display_name: e.target.value })} />
            </label>
            {!user && (
              <label>
                {t('fields.password')}
                <input
                  type="password"
                  autoComplete="new-password"
                  required
                  minLength={minLength}
                  value={d.password}
                  onChange={(e) => setD({ ...d, password: e.target.value })}
                />
                <small className="muted">{t('fields.passwordHint', { count: minLength })}</small>
              </label>
            )}
          </section>
          <section className="sheet-sec">
            <span className="sheet-label" id="user-role">
              {t('fields.role')}
            </span>
            <div className="seg stretch" style={segStyle(3, ['reader', 'librarian', 'admin'].indexOf(d.role))} role="group" aria-labelledby="user-role">
              {(['reader', 'librarian', 'admin'] as const).map((r) => (
                <button key={r} type="button" aria-pressed={d.role === r} onClick={() => setD({ ...d, role: r })}>
                  {t(`roles.${r}`)}
                </button>
              ))}
            </div>
            <small className="muted">{t(`roles.${d.role}Hint`)}</small>
          </section>
          {d.role !== 'admin' && (
            <section className="sheet-sec">
              <span className="sheet-label">{t('users.libraries')}</span>
              {libraries.length === 0 && <p className="muted small">{t('users.noLibraries')}</p>}
              {libraries.map((l) => (
                <label key={l.id} className="check-row">
                  <input type="checkbox" className="chk" checked={d.library_ids.includes(l.id)} onChange={() => toggleLib(l.id)} />
                  {l.name}
                </label>
              ))}
            </section>
          )}
          {d.role !== 'admin' && (
            <section className="sheet-sec">
              <span className="sheet-label">{t('users.ageLimit')}</span>
              <label className="check-row">
                <input type="checkbox" className="chk" checked={d.max_age_rating !== null} onChange={(e) => setD({ ...d, max_age_rating: e.target.checked ? 12 : null })} />
                {t('users.limitAge')}
              </label>
              {d.max_age_rating !== null && (
                <>
                  <label>
                    {t('users.maxAge')}
                    <input type="number" min={0} max={21} value={d.max_age_rating} onChange={(e) => setD({ ...d, max_age_rating: Number(e.target.value) })} />
                  </label>
                  <label className="check-row">
                    <input type="checkbox" className="chk" checked={d.allow_unrated} onChange={(e) => setD({ ...d, allow_unrated: e.target.checked })} />
                    {t('users.allowUnrated')}
                  </label>
                </>
              )}
            </section>
          )}
          <section className="sheet-sec">
            <div className="toggle">
              <span id="user-auto">{t('users.autoApprove')}</span>
              <button
                type="button"
                className="switch"
                role="switch"
                aria-checked={d.auto_approve_requests}
                aria-labelledby="user-auto"
                onClick={() => setD({ ...d, auto_approve_requests: !d.auto_approve_requests })}
              />
            </div>
            {!self && (
              <div className="toggle">
                <span id="user-off">{t('users.disable')}</span>
                <button type="button" className="switch" role="switch" aria-checked={d.disabled} aria-labelledby="user-off" onClick={() => setD({ ...d, disabled: !d.disabled })} />
              </div>
            )}
          </section>
          {saveDirect.isError && <StatusNote kind="error">{errorText(t, saveDirect.error)}</StatusNote>}
        </form>

        {user && (
          <section className="sheet-sec">
            <form
              className="form user-reset"
              onSubmit={(e) => {
                e.preventDefault()
                setConfirming('reset')
              }}
            >
              <label>
                {t('users.resetPassword')}
                <input type="password" autoComplete="new-password" minLength={minLength} required value={newPassword} onChange={(e) => setNewPassword(e.target.value)} />
              </label>
              <button className="btn">
                {t('users.setPassword')}
              </button>
            </form>
            {resetDone && <StatusNote>{t('users.passwordSet')}</StatusNote>}
          </section>
        )}
        {user && !self && (
          <section className="sheet-sec user-danger">
            {user.mfa_enabled && (
              <button
                type="button"
                className="btn danger"
                onClick={() => setConfirming('mfa')}
              >
                {t('users.resetMfa')}
              </button>
            )}
            <button
              type="button"
              className="btn danger"
              disabled={remove.isPending}
              onClick={() => {
                if (window.confirm(t('users.deleteConfirm', { name: user.username }))) remove.mutate()
              }}
            >
              {t('users.delete')}
            </button>
            {remove.isError && <StatusNote kind="error">{errorText(t, remove.error)}</StatusNote>}
          </section>
        )}
      </Sheet>
      <AnimatePresence>
        {confirming && (
          <PasswordDialog
            key={confirming}
            title={confirming === 'mfa' ? t('users.resetMfa') : t('users.confirmTitle')}
            text={confirming === 'mfa' && user ? t('users.resetMfaConfirm', { name: user.username }) : undefined}
            action={confirming === 'save' ? t('actions.save') : confirming === 'reset' ? t('users.setPassword') : t('users.resetMfa')}
            danger={confirming === 'mfa'}
            run={(pw) => {
              if (confirming === 'save') return save(pw)
              if (confirming === 'reset') return api('POST', `/users/${user!.id}/password`, { password: newPassword, current_password: pw })
              return api('DELETE', `/users/${user!.id}/mfa`, { current_password: pw })
            }}
            onClose={() => setConfirming(null)}
            onDone={() => {
              const what = confirming
              setConfirming(null)
              if (what === 'reset') {
                setNewPassword('')
                setResetDone(true)
              } else done()
            }}
          />
        )}
      </AnimatePresence>
    </>
  )
}
