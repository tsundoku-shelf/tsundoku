import { useMutation } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../api/client'
import type { LoginResult } from '../api/account'
import { useResetSession } from '../auth'
import { isAndroidApp } from '../pwa/install'
import { appActionUrl } from '../themes/appBar'
import { autofillSupported, isCancelled, passkeyLogin, passkeysAvailable, passkeySecondFactor } from '../api/passkeys'
import { AuthForm, AuthHead, AuthLayout, KeyIcon, PasswordInput } from './AuthLayout'
import { errorText } from '../lib/errors'

type Methods = Extract<LoginResult, { mfa_required: true }>['methods']

export default function Login({ sso, passwordLogin }: { sso: string | null; passwordLogin: boolean }) {
  const { t } = useTranslation()
  // The single sign-on callback reports failures as ?sso_error=<code>; show it once.
  const [ssoError] = useState(() => {
    const p = new URLSearchParams(window.location.search)
    const e = p.get('sso_error')
    if (e) window.history.replaceState(null, '', window.location.pathname)
    return e
  })
  const reset = useResetSession()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [remember, setRemember] = useState(true)
  const [methods, setMethods] = useState<Methods | null>(null)
  const [shown, setShown] = useState(false)
  const [take, setTake] = useState(0)
  const rememberId = useId()

  const done = (res: LoginResult) => {
    if (res.mfa_required) {
      setMethods(res.methods)
      setPassword('')
    } else {
      reset()
    }
  }

  const login = useMutation({
    mutationFn: () => api<LoginResult>('POST', '/auth/login', { username, password, remember }),
    onSuccess: done,
    onError: () => setPassword(''),
  })
  const withPasskey = useMutation({ mutationFn: () => passkeyLogin(remember), onSuccess: done })

  // Offer passkeys right in the username field (conditional mediation), where the browser can.
  useEffect(() => {
    if (methods || !passwordLogin) return
    let active = true
    autofillSupported().then((ok) => {
      if (!ok || !active) return
      passkeyLogin(remember, true).then(
        (res) => active && done(res),
        () => {}, // cancelled or replaced by another ceremony
      )
    })
    return () => {
      active = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [methods])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTake((n) => n + 1) // only a visual: the request is not delayed
    login.mutate()
  }
  const error = login.error ?? (withPasskey.error && !isCancelled(withPasskey.error) ? withPasskey.error : null)

  const ssoButton = sso && (
    <a className={passwordLogin ? 'au-btn au-secondary' : 'au-btn au-primary'} href={`/api/v1/auth/oidc/login?remember=${remember ? 1 : 0}`}>
      {t('login.withSso', { provider: sso })}
    </a>
  )

  return (
    <AuthLayout take={take}>
      {methods ? (
        <SecondFactor methods={methods} onDone={done} onRestart={() => setMethods(null)} />
      ) : (
        <AuthForm onSubmit={submit}>
          <AuthHead title={t('login.title')} subtitle={t('login.subtitle')} />
          {ssoError && (
            <p className="error" role="alert">
              {t(`sso.errors.${ssoError}`, { defaultValue: t('sso.errors.server'), provider: sso })}
            </p>
          )}
          {passwordLogin && (
            <>
              <label className="au-field">
                {t('fields.username')}
                <input
                  name="username"
                  className="au-input"
                  autoComplete="username webauthn"
                  autoCapitalize="none"
                  spellCheck={false}
                  required
                  autoFocus
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                />
              </label>
              <label className="au-field">
                {t('fields.password')}
                <PasswordInput
                  name="password"
                  shown={shown}
                  onToggle={() => setShown(!shown)}
                  autoComplete="current-password"
                  required
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                />
              </label>
            </>
          )}
          <div className="au-toggle">
            <span id={rememberId}>{t('login.remember')}</span>
            <button
              type="button"
              role="switch"
              aria-checked={remember}
              aria-labelledby={rememberId}
              className={remember ? 'au-switch on' : 'au-switch'}
              onClick={() => setRemember(!remember)}
            >
              <span className="au-knob" />
            </button>
          </div>
          <ErrorLine error={error} />
          {passwordLogin ? (
            <button className="au-btn au-primary" disabled={login.isPending}>
              {login.isPending ? t('login.signingIn') : t('login.signIn')}
            </button>
          ) : (
            ssoButton
          )}
          {(passkeysAvailable() || (sso && passwordLogin)) && <div className="au-or">{t('login.or')}</div>}
          {passwordLogin && ssoButton}
          {passkeysAvailable() && (
            <button type="button" className="au-btn au-secondary" onClick={() => withPasskey.mutate()} disabled={withPasskey.isPending}>
              <KeyIcon />
              {t('login.withPasskey')}
            </button>
          )}
          {isAndroidApp() && (
            <button type="button" className="link au-server" onClick={() => (window.location.href = appActionUrl('server'))}>
              {t('login.otherServer')}
            </button>
          )}
        </AuthForm>
      )}
    </AuthLayout>
  )
}

function ErrorLine({ error }: { error: unknown }) {
  const { t } = useTranslation()
  return (
    <AnimatePresence>
      {error != null && (
        <motion.p
          className="error"
          role="alert"
          initial={{ opacity: 0, x: -8 }}
          animate={{ opacity: 1, x: [0, -6, 6, -3, 3, 0] }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.35 }}
        >
          {error instanceof ApiError && error.code === 'invalid_code'
            ? t('errors.invalidCode')
            : error instanceof ApiError && error.code === 'invalid_passkey'
              ? t('errors.invalidPasskey')
              : errorText(t, error)}
        </motion.p>
      )}
    </AnimatePresence>
  )
}

/** Step two of a password sign-in: authenticator app, passkey or recovery code. */
function SecondFactor({ methods, onDone, onRestart }: { methods: Methods; onDone: (r: LoginResult) => void; onRestart: () => void }) {
  const { t } = useTranslation()
  const canPasskey = methods.passkey && passkeysAvailable()
  type Mode = 'totp' | 'passkey' | 'recovery'
  const [mode, setMode] = useState<Mode>(methods.totp ? 'totp' : canPasskey ? 'passkey' : 'recovery')
  const [code, setCode] = useState('')

  const expired = (err: unknown) => err instanceof ApiError && err.code === 'mfa_expired'
  const verify = useMutation({
    mutationFn: () => api<LoginResult>('POST', '/auth/login/mfa', { method: mode, code }),
    onSuccess: onDone,
    onError: (err) => (expired(err) ? onRestart() : setCode('')),
  })
  const passkey = useMutation({
    mutationFn: passkeySecondFactor,
    onSuccess: onDone,
    onError: (err) => expired(err) && onRestart(),
  })

  // With a passkey as the only second factor, ask for it right away.
  useEffect(() => {
    if (mode === 'passkey') passkey.mutate()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const switchTo = (m: Mode) => {
    setMode(m)
    setCode('')
    verify.reset()
    passkey.reset()
    if (m === 'passkey') passkey.mutate()
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    verify.mutate()
  }
  const error = verify.error ?? (passkey.error && !isCancelled(passkey.error) ? passkey.error : null)
  const hint = { totp: t('mfa.totpHint'), passkey: t('mfa.passkeyHint'), recovery: t('mfa.recoveryHint') }[mode]
  const others = (['totp', 'passkey', 'recovery'] as const).filter(
    (m) => m !== mode && (m === 'totp' ? methods.totp : m === 'passkey' ? canPasskey : methods.recovery),
  )

  return (
    <AuthForm onSubmit={submit}>
      <AuthHead title={t('mfa.title')} subtitle={hint} />
      {mode !== 'passkey' && (
        <motion.label className="au-field" key={mode} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }}>
          {mode === 'totp' ? t('mfa.code') : t('mfa.recoveryCode')}
          <input
            name="code"
            className="au-input mono center"
            autoComplete="one-time-code"
            inputMode={mode === 'totp' ? 'numeric' : 'text'}
            maxLength={mode === 'totp' ? 7 : 24}
            autoCapitalize="characters"
            spellCheck={false}
            required
            autoFocus
            value={code}
            onChange={(e) => setCode(e.target.value)}
          />
        </motion.label>
      )}
      <ErrorLine error={error} />
      {mode === 'passkey' ? (
        <button type="button" className="au-btn au-primary" onClick={() => passkey.mutate()} disabled={passkey.isPending}>
          {t('mfa.usePasskey')}
        </button>
      ) : (
        <button className="au-btn au-primary" disabled={verify.isPending}>
          {t('mfa.verify')}
        </button>
      )}
      <div className="au-links">
        {others.map((m) => (
          <button key={m} type="button" className="link" onClick={() => switchTo(m)}>
            {t(`mfa.switch.${m}`)}
          </button>
        ))}
        <button type="button" className="link" onClick={onRestart}>
          {t('mfa.back')}
        </button>
      </div>
    </AuthForm>
  )
}
