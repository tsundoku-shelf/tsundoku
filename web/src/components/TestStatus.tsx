import { useTranslation } from 'react-i18next'
import type { TestResult } from '../api/requests'
import { errorText } from '../lib/errors'

/** The outcome of a connection test, shown next to the button that ran it. */
export function TestStatus({ pending, result, error }: { pending: boolean; result?: TestResult; error?: unknown }) {
  const { t } = useTranslation()
  if (pending) {
    return (
      <p className="muted small" role="status">
        {t('requests.testing')}
      </p>
    )
  }
  if (error) {
    return (
      <p className="error" role="alert">
        {errorText(t, error)}
      </p>
    )
  }
  if (!result) return null
  if (result.ok) {
    return (
      <p className="ok" role="status">
        {result.version ? t('requests.testOkVersion', { version: result.version }) : t('requests.testOk')}
      </p>
    )
  }
  return (
    <div className="test-fail" role="alert">
      <p className="error">{t(`requests.testError.${result.code}`, { defaultValue: t('requests.testError.failed') })}</p>
      {result.error && <p className="small muted">{result.error}</p>}
    </div>
  )
}
