import { useMutation } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { useResetSession } from '../auth'
import { AuthCard } from './AuthCard'
import { errorText } from './errors'

export default function Login() {
  const { t } = useTranslation()
  const reset = useResetSession()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [remember, setRemember] = useState(true)
  const login = useMutation({
    mutationFn: () => api('POST', '/auth/login', { username, password, remember }),
    onSuccess: reset,
    onError: () => setPassword(''),
  })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    login.mutate()
  }

  return (
    <AuthCard title="Tsundoku" subtitle={t('login.subtitle')}>
      <form className="form" onSubmit={submit}>
        <label>
          {t('fields.username')}
          <input
            name="username"
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            required
            autoFocus
            value={username}
            onChange={(e) => setUsername(e.target.value)}
          />
        </label>
        <label>
          {t('fields.password')}
          <input
            name="password"
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>
        <label className="check">
          <input type="checkbox" checked={remember} onChange={(e) => setRemember(e.target.checked)} />
          {t('login.remember')}
        </label>
        <AnimatePresence>
          {login.isError && (
            <motion.p
              className="error"
              role="alert"
              initial={{ opacity: 0, x: -8 }}
              animate={{ opacity: 1, x: [0, -6, 6, -3, 3, 0] }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.35 }}
            >
              {errorText(t, login.error)}
            </motion.p>
          )}
        </AnimatePresence>
        <button className="primary" disabled={login.isPending}>
          {login.isPending ? t('login.signingIn') : t('login.signIn')}
        </button>
      </form>
    </AuthCard>
  )
}
