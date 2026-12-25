// Texts for failed requests to metadata providers. The server names the reason with a code (see
// metadata.FailureCode); this file has no runtime imports, so the tests can load it.
import type { TFunction } from 'i18next'

const KINDS: Record<string, 'blocked' | 'busy' | 'unreachable' | 'failed'> = {
  provider_blocked: 'blocked',
  provider_busy: 'busy',
  provider_unreachable: 'unreachable',
  provider_failed: 'failed',
}

/** Whether asking again may help: not while a provider refuses us or asked us to wait. */
export const canRetry = (code: string | undefined) => code === 'provider_unreachable' || code === 'provider_failed'

/**
 * The message for one failed provider, or null if the code is not about a provider. retryAfter is the
 * pause in seconds, if known.
 */
export function providerText(t: TFunction, code: string | undefined, provider: string, retryAfter?: number): string | null {
  const kind = code ? KINDS[code] : undefined
  if (!kind) return null
  const parts = [t(`errors.provider.${kind}`, { count: 1, names: provider })]
  if (kind === 'blocked' || kind === 'busy') {
    if (retryAfter) {
      const minutes = Math.max(1, Math.ceil(retryAfter / 60))
      parts.push(t('errors.provider.retryIn', { count: minutes, minutes }))
    }
    parts.push(t('errors.provider.hint'))
  }
  return parts.join(' ')
}

/** One sentence per reason, naming the providers it applies to. */
export function failureSummary(t: TFunction, language: string, failures: { name: string; code?: string }[]): string {
  const groups = new Map<string, string[]>()
  for (const f of failures) {
    const kind = (f.code && KINDS[f.code]) || ''
    groups.set(kind, [...(groups.get(kind) ?? []), f.name])
  }
  // Providers without a reason come last.
  return [...groups]
    .sort(([a], [b]) => Number(!a) - Number(!b))
    .map(([kind, names]) => kind
      ? t(`errors.provider.${kind}`, { count: names.length, names: new Intl.ListFormat(language, { type: 'conjunction' }).format(names) })
      : t('metadata.identify.someFailed', { names: names.join(', ') }))
    .join(' ')
}
