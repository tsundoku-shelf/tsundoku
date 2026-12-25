import type { TFunction } from 'i18next'
import { ApiError } from '../api/client'
import { providerText } from './providerErrors'

/** Turns an API error into a message for the user. */
export function errorText(t: TFunction, err: unknown): string {
  if (err instanceof ApiError) {
    if (err.status === 429) {
      const minutes = Math.max(1, Math.ceil((err.retryAfter ?? 60) / 60))
      return t('errors.throttled', { count: minutes, minutes })
    }
    if (err.status === 403 && err.code === 'author_in_other_library') return t('authors.sharedLocked')
    if (err.status === 401) return t('errors.invalidCredentials')
    const provider = providerText(t, err.code, String(err.data?.provider ?? ''), err.retryAfter)
    if (provider) return provider
    if (err.status >= 500) return t('errors.server')
    return err.message
  }
  return t('errors.network')
}
