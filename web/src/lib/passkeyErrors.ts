import type { TFunction } from 'i18next'

/** The browser side of a passkey ceremony failed, as opposed to a request to the server. */
export class PasskeyError extends Error {
  step: 'create' | 'get'

  constructor(step: 'create' | 'get', cause: unknown) {
    const { name, message } = cause instanceof Error ? cause : { name: 'Error', message: String(cause) }
    super(message, { cause })
    // The original name, e.g. SecurityError.
    this.name = name
    this.step = step
  }
}

/** A cancelled or timed-out browser dialog is not an error worth showing. */
export function isCancelled(err: unknown) {
  return err instanceof Error && (err.name === 'NotAllowedError' || err.name === 'AbortError')
}

/** Runs a ceremony of the browser and marks what it throws as a PasskeyError. */
export async function ceremony<T>(step: PasskeyError['step'], run: () => Promise<T>): Promise<T> {
  try {
    return await run()
  } catch (err) {
    const failure = new PasskeyError(step, err)
    // Logged here, so once per failure and not on every render.
    if (!isCancelled(failure)) console.warn('Passkey ceremony failed:', failure.name, failure.message)
    throw failure
  }
}

/** The message for a failed ceremony, with the technical name so users can report it. */
export function passkeyErrorText(t: TFunction, err: PasskeyError): string {
  if (err.name === 'InvalidStateError' && err.step === 'create') return t('errors.passkeyExists')
  const text =
    err.name === 'SecurityError'
      ? t('errors.passkeyAddress')
      : err.name === 'NotSupportedError' || err.name === 'ConstraintError'
        ? t('errors.passkeyUnsupported')
        : err.step === 'create'
          ? t('errors.passkeyRegister')
          : t('errors.passkeyLogin')
  return `${text} (${err.name})`
}
