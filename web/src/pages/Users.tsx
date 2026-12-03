import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type Library, type Role, type User } from '../api'
import { Avatar } from '../components/Avatar'
import { errorText } from './errors'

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

  return (
    <>
      <div className="title-row">
        <h1>{t('users.title')}</h1>
        <button className="primary" onClick={() => setEditing('new')}>
          {t('users.add')}
        </button>
      </div>
      <div className="card table-wrap">
        <table>
          <thead>
            <tr>
              <th>{t('fields.username')}</th>
              <th>{t('fields.role')}</th>
              <th>{t('users.lastLogin')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {users.data?.map((u) => (
              <tr key={u.id} className={u.disabled ? 'disabled' : undefined}>
                <td>
                  <div className="user-cell">
                    <Avatar user={u} size={36} />
                    <div>
                      <strong>{u.username}</strong>
                      {u.display_name && <div className="muted small">{u.display_name}</div>}
                    </div>
                  </div>
                </td>
                <td>
                  {t(`roles.${u.role}`)}
                  {u.disabled && <span className="badge">{t('users.disabled')}</span>}
                  {u.mfa_enabled && <span className="badge">{t('users.mfa')}</span>}
                  {u.sso && <span className="badge">SSO</span>}
                </td>
                <td className="muted small">{u.last_login_at ? new Date(u.last_login_at.replace(' ', 'T') + 'Z').toLocaleString() : '–'}</td>
                <td className="actions">
                  <button onClick={() => setEditing(u)}>{t('actions.edit')}</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <AnimatePresence>
        {editing && (
          <UserDialog
            key={editing === 'new' ? 'new' : editing.id}
            user={editing === 'new' ? null : editing}
            me={me}
            libraries={libs.data ?? []}
            minLength={minLength}
            onClose={() => setEditing(null)}
          />
        )}
      </AnimatePresence>
    </>
  )
}

function UserDialog(props: {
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
  const done = () => {
    qc.invalidateQueries({ queryKey: ['users'] })
    qc.invalidateQueries({ queryKey: ['auth'] })
    onClose()
  }
  const save = useMutation({
    mutationFn: () => {
      const { password, ...rest } = d
      return user ? api('PUT', `/users/${user.id}`, rest) : api('POST', '/users', { ...rest, password })
    },
    onSuccess: done,
  })
  const reset = useMutation({
    mutationFn: () => api('POST', `/users/${user!.id}/password`, { password: newPassword }),
    onSuccess: () => setNewPassword(''),
  })
  const remove = useMutation({ mutationFn: () => api('DELETE', `/users/${user!.id}`), onSuccess: done })
  const resetMFA = useMutation({ mutationFn: () => api('DELETE', `/users/${user!.id}/mfa`), onSuccess: done })
  const self = user?.id === me.id

  const toggleLib = (id: number) =>
    setD({ ...d, library_ids: d.library_ids.includes(id) ? d.library_ids.filter((x) => x !== id) : [...d.library_ids, id] })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }

  return (
    <motion.div className="backdrop" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} onClick={onClose}>
      <motion.div
        className="card dialog"
        role="dialog"
        aria-modal
        initial={{ opacity: 0, y: 30, scale: 0.97 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={{ opacity: 0, y: 20, scale: 0.97 }}
        transition={{ type: 'spring', stiffness: 300, damping: 28 }}
        onClick={(e) => e.stopPropagation()}
      >
        <h2>{user ? user.username : t('users.add')}</h2>
        <form className="form" onSubmit={submit}>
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
          <label>
            {t('fields.role')}
            <select value={d.role} onChange={(e) => setD({ ...d, role: e.target.value as Role })}>
              {(['reader', 'librarian', 'admin'] as const).map((r) => (
                <option key={r} value={r}>
                  {t(`roles.${r}`)}
                </option>
              ))}
            </select>
            <small className="muted">{t(`roles.${d.role}Hint`)}</small>
          </label>
          {d.role !== 'admin' && (
            <fieldset>
              <legend>{t('users.libraries')}</legend>
              {libraries.length === 0 && <p className="muted small">{t('users.noLibraries')}</p>}
              {libraries.map((l) => (
                <label key={l.id} className="check">
                  <input type="checkbox" checked={d.library_ids.includes(l.id)} onChange={() => toggleLib(l.id)} />
                  {l.name}
                </label>
              ))}
            </fieldset>
          )}
          {d.role !== 'admin' && (
            <fieldset>
              <legend>{t('users.ageLimit')}</legend>
              <label className="check">
                <input
                  type="checkbox"
                  checked={d.max_age_rating !== null}
                  onChange={(e) => setD({ ...d, max_age_rating: e.target.checked ? 12 : null })}
                />
                {t('users.limitAge')}
              </label>
              {d.max_age_rating !== null && (
                <>
                  <label>
                    {t('users.maxAge')}
                    <input
                      type="number"
                      min={0}
                      max={21}
                      value={d.max_age_rating}
                      onChange={(e) => setD({ ...d, max_age_rating: Number(e.target.value) })}
                    />
                  </label>
                  <label className="check">
                    <input type="checkbox" checked={d.allow_unrated} onChange={(e) => setD({ ...d, allow_unrated: e.target.checked })} />
                    {t('users.allowUnrated')}
                  </label>
                </>
              )}
            </fieldset>
          )}
          <label className="check">
            <input
              type="checkbox"
              checked={d.auto_approve_requests}
              onChange={(e) => setD({ ...d, auto_approve_requests: e.target.checked })}
            />
            {t('users.autoApprove')}
          </label>
          {!self && (
            <label className="check">
              <input type="checkbox" checked={d.disabled} onChange={(e) => setD({ ...d, disabled: e.target.checked })} />
              {t('users.disable')}
            </label>
          )}
          {save.isError && <p className="error">{errorText(t, save.error)}</p>}
          <div className="buttons">
            <button type="button" onClick={onClose}>
              {t('actions.cancel')}
            </button>
            <button className="primary" disabled={save.isPending}>
              {t('actions.save')}
            </button>
          </div>
        </form>

        {user && (
          <form
            className="form row"
            onSubmit={(e) => {
              e.preventDefault()
              reset.mutate()
            }}
          >
            <label>
              {t('users.resetPassword')}
              <input type="password" autoComplete="new-password" minLength={minLength} required value={newPassword} onChange={(e) => setNewPassword(e.target.value)} />
            </label>
            <button disabled={reset.isPending}>{t('users.setPassword')}</button>
            {reset.isSuccess && <span className="ok">{t('users.passwordSet')}</span>}
            {reset.isError && <span className="error">{errorText(t, reset.error)}</span>}
          </form>
        )}
        {user?.mfa_enabled && !self && (
          <div className="danger">
            <button
              disabled={resetMFA.isPending}
              onClick={() => {
                if (window.confirm(t('users.resetMfaConfirm', { name: user.username }))) resetMFA.mutate()
              }}
            >
              {t('users.resetMfa')}
            </button>
            {resetMFA.isError && <span className="error">{errorText(t, resetMFA.error)}</span>}
          </div>
        )}
        {user && !self && (
          <div className="danger">
            <button
              className="danger"
              disabled={remove.isPending}
              onClick={() => {
                if (window.confirm(t('users.deleteConfirm', { name: user.username }))) remove.mutate()
              }}
            >
              {t('users.delete')}
            </button>
            {remove.isError && <span className="error">{errorText(t, remove.error)}</span>}
          </div>
        )}
      </motion.div>
    </motion.div>
  )
}
