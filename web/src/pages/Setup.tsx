import { useMutation } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../api'
import { useResetSession } from '../auth'
import { AuthCard } from './AuthCard'
import { errorText } from './errors'

/** First start: create the admin account with the setup token from the server log. */
export default function Setup({ minLength }: { minLength: number }) {
  const { t } = useTranslation()
  const reset = useResetSession()
  const [form, setForm] = useState({ token: '', username: '', display_name: '', password: '', confirm: '' })
  const [mismatch, setMismatch] = useState(false)
  const setup = useMutation({
    mutationFn: () =>
      api('POST', '/auth/setup', {
        token: form.token,
        username: form.username,
        display_name: form.display_name,
        password: form.password,
      }),
    onSuccess: reset,
  })
  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setForm({ ...form, [k]: e.target.value })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setMismatch(form.password !== form.confirm)
    if (form.password === form.confirm) setup.mutate()
  }

  return (
    <AuthCard title={t('setup.title')} subtitle={t('setup.subtitle')}>
      <form className="form" onSubmit={submit}>
        <label>
          {t('setup.token')}
          <input
            name="token"
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            required
            autoFocus
            placeholder="XXXXX-XXXXX-XXXXX-XXXXX"
            value={form.token}
            onChange={set('token')}
          />
          <small className="muted">{t('setup.tokenHint')}</small>
        </label>
        <label>
          {t('fields.username')}
          <input name="username" autoComplete="username" autoCapitalize="none" required value={form.username} onChange={set('username')} />
        </label>
        <label>
          {t('fields.displayName')}
          <input name="display_name" autoComplete="name" value={form.display_name} onChange={set('display_name')} />
        </label>
        <label>
          {t('fields.password')}
          <input
            name="password"
            type="password"
            autoComplete="new-password"
            required
            minLength={minLength}
            value={form.password}
            onChange={set('password')}
          />
          <small className="muted">{t('fields.passwordHint', { count: minLength })}</small>
        </label>
        <label>
          {t('fields.confirmPassword')}
          <input name="confirm" type="password" autoComplete="new-password" required value={form.confirm} onChange={set('confirm')} />
        </label>
        {mismatch && <p className="error" role="alert">{t('errors.passwordMismatch')}</p>}
        {setup.isError && (
          <p className="error" role="alert">
            {setup.error instanceof ApiError && setup.error.status === 403 ? t('errors.setupToken') : errorText(t, setup.error)}
          </p>
        )}
        <button className="primary" disabled={setup.isPending}>
          {t('setup.create')}
        </button>
      </form>
    </AuthCard>
  )
}
