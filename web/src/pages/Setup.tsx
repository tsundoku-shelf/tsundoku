import { useMutation } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../api/client'
import { useResetSession } from '../auth'
import { AuthForm, AuthHead, AuthLayout, CheckIcon, ChevronLeft, ChevronRight, PasswordInput, PasteIcon, StrengthMeter } from './AuthLayout'
import { errorText } from '../lib/errors'

const canPaste = () => typeof navigator !== 'undefined' && typeof navigator.clipboard?.readText === 'function'

/** First start: confirm the setup token from the server log, then create the admin account. */
export default function Setup({ minLength }: { minLength: number }) {
  const { t } = useTranslation()
  const reset = useResetSession()
  const [step, setStep] = useState<1 | 2>(1)
  const [form, setForm] = useState({ token: '', username: '', display_name: '', password: '', confirm: '' })
  const [mismatch, setMismatch] = useState(false)
  const [shown, setShown] = useState(false)
  const [take, setTake] = useState(0)
  const setup = useMutation({
    mutationFn: () =>
      api('POST', '/auth/setup', {
        token: form.token,
        username: form.username,
        display_name: form.display_name,
        password: form.password,
      }),
    onSuccess: reset,
    // A rejected token belongs to step 1.
    onError: (err) => err instanceof ApiError && err.status === 403 && setStep(1),
  })
  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setForm({ ...form, [k]: e.target.value })

  const tokenRejected = setup.error instanceof ApiError && setup.error.status === 403
  const paste = () => {
    navigator.clipboard.readText().then(
      (text) => setForm((f) => ({ ...f, token: text.trim() })),
      () => {}, // permission denied: the user can still type or paste by hand
    )
  }
  const next = (e: FormEvent) => {
    e.preventDefault()
    setup.reset()
    setStep(2)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setMismatch(form.password !== form.confirm)
    if (form.password !== form.confirm) return
    setTake((n) => n + 1) // only a visual: the request is not delayed
    setup.mutate()
  }

  return (
    <AuthLayout added={step === 2} take={take}>
      {step === 1 ? (
        <AuthForm key="token" onSubmit={next}>
          <AuthHead step={1} title={t('setup.title')} subtitle={t('setup.tokenSubtitle')} />
          <label className="au-field">
            {t('setup.token')}
            <span className="au-box">
              <input
                name="token"
                className={`au-input mono${canPaste() ? ' has-affix' : ''}`}
                autoComplete="off"
                autoCapitalize="characters"
                spellCheck={false}
                required
                autoFocus
                placeholder="XXXXX-XXXXX-XXXXX-XXXXX"
                value={form.token}
                onChange={set('token')}
              />
              {canPaste() && (
                <button type="button" className="au-affix" onClick={paste}>
                  <PasteIcon />
                  {t('setup.paste')}
                </button>
              )}
            </span>
            <span className="au-hint">
              {t('setup.tokenHint')} <code className="au-code">docker logs tsundoku</code>.
            </span>
          </label>
          {tokenRejected && (
            <p className="error" role="alert">
              {t('errors.setupToken')}
            </p>
          )}
          <button className="au-btn au-primary">
            {t('setup.next')}
            <ChevronRight />
          </button>
        </AuthForm>
      ) : (
        <AuthForm key="account" onSubmit={submit}>
          <AuthHead step={2} title={t('setup.adminTitle')} subtitle={t('setup.adminSubtitle')} />
          <label className="au-field">
            {t('fields.username')}
            <input name="username" className="au-input" autoComplete="username" autoCapitalize="none" required autoFocus value={form.username} onChange={set('username')} />
          </label>
          <label className="au-field">
            <span>
              {t('fields.displayName')} <span className="au-opt">{t('setup.optional')}</span>
            </span>
            <input name="display_name" className="au-input" autoComplete="name" value={form.display_name} onChange={set('display_name')} />
          </label>
          <label className="au-field">
            {t('fields.password')}
            <PasswordInput
              name="password"
              shown={shown}
              onToggle={() => setShown(!shown)}
              autoComplete="new-password"
              required
              minLength={minLength}
              value={form.password}
              onChange={set('password')}
            />
            <StrengthMeter password={form.password} minLength={minLength} />
            <span className="au-hint">{t('fields.passwordHint', { count: minLength })}</span>
          </label>
          <label className="au-field">
            {t('fields.confirmPassword')}
            <input
              name="confirm"
              className="au-input"
              type={shown ? 'text' : 'password'}
              autoComplete="new-password"
              required
              value={form.confirm}
              onChange={set('confirm')}
            />
            {form.confirm !== '' && form.confirm === form.password && (
              <span className="au-match">
                <CheckIcon />
                {t('setup.matches')}
              </span>
            )}
          </label>
          {mismatch && <p className="error" role="alert">{t('errors.passwordMismatch')}</p>}
          {setup.isError && !tokenRejected && (
            <p className="error" role="alert">
              {errorText(t, setup.error)}
            </p>
          )}
          <button className="au-btn au-primary" disabled={setup.isPending}>
            {t('setup.create')}
          </button>
          <button type="button" className="au-back" onClick={() => setStep(1)}>
            <ChevronLeft />
            {t('setup.backToToken')}
          </button>
        </AuthForm>
      )}
    </AuthLayout>
  )
}
